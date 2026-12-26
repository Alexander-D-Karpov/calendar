package pg

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Alexander-D-Karpov/calendar/internal/db/sqlc"
	"github.com/Alexander-D-Karpov/calendar/internal/domain"
	"github.com/Alexander-D-Karpov/calendar/internal/recurrence"
)

const (
	guestRoots = ` coalesce(series_id, id) IN (SELECT g.event_id FROM event_guests g WHERE g.user_id = $1`

	guestEventsSQL = `SELECT ` + eventColumns + ` FROM events
		WHERE deleted_at IS NULL AND status <> 'cancelled' AND span && tstzrange($2, $3) AND` + guestRoots + ` AND g.status <> 'no')`
	guestEventSQL = `SELECT ` + eventColumns + ` FROM events
		WHERE deleted_at IS NULL AND id = $2 AND` + guestRoots + `)`

	guestsOfSQL = `SELECT g.event_id, g.user_id, ` + personName + `, g.status
		FROM event_guests g JOIN users u ON u.id = g.user_id
		WHERE g.event_id = ANY($1) ORDER BY g.invited_at, u.id`
	insertGuestsSQL = `INSERT INTO event_guests (event_id, user_id)
		SELECT e.id, unnest($3::uuid[]) FROM events e
		WHERE e.id = $1 AND e.owner_id = $2 AND e.series_id IS NULL AND e.deleted_at IS NULL
		ON CONFLICT DO NOTHING RETURNING user_id`
	removeGuestsSQL = `DELETE FROM event_guests g USING events e
		WHERE e.id = g.event_id AND e.id = $1 AND e.owner_id = $2 AND NOT (g.user_id = ANY($3)) RETURNING g.user_id`
	copyGuestsSQL = `INSERT INTO event_guests (event_id, user_id, status, invited_at, answered_at)
		SELECT $2, user_id, status, invited_at, answered_at FROM event_guests WHERE event_id = $1 ON CONFLICT DO NOTHING`
	answerGuestSQL = `UPDATE event_guests SET status = $3, answered_at = $4 WHERE event_id = $1 AND user_id = $2`

	requestColumns   = `event_id, share_id, name, email, note, status, created_at`
	requestsOfSQL    = `SELECT ` + requestColumns + ` FROM event_requests WHERE event_id = ANY($1)`
	insertRequestSQL = `INSERT INTO event_requests (event_id, share_id, name, email, note) VALUES ($1, $2, $3, $4, $5)`
	answerRequestSQL = `UPDATE event_requests SET status = $2, answered_at = $3 WHERE event_id = $1`
	pendingSQL       = `SELECT
		(SELECT count(*) FROM event_requests r JOIN events e ON e.id = r.event_id
			WHERE r.share_id = $1 AND r.status = 'wait' AND e.deleted_at IS NULL) +
		(SELECT count(*) FROM event_guests g JOIN events e ON e.id = g.event_id
			WHERE g.user_id = $2 AND g.status = 'wait' AND e.deleted_at IS NULL AND e.owner_id = $3)`
	requestEventsSQL = `SELECT ` + eventColumns + ` FROM events WHERE owner_id = $1 AND id = ANY($2)`

	guestRemindersSQL = `SELECT ` + eventColumns + `, guest_id, guest_reminders FROM (
		SELECT e.*, g.user_id AS guest_id, c.default_reminders AS guest_reminders
		FROM events e
		JOIN event_guests g ON g.event_id = coalesce(e.series_id, e.id) AND g.status <> 'no'
		JOIN calendars c ON c.owner_id = g.user_id AND c.is_default AND cardinality(c.default_reminders) > 0
		WHERE e.deleted_at IS NULL AND e.status <> 'cancelled' AND e.span && tstzrange($1, $2)
		ORDER BY e.id, g.user_id LIMIT $3) x`
)

func (s *Store) GuestEvents(ctx context.Context, user domain.ID, from, to time.Time) ([]domain.Event, error) {
	return listEvents(ctx, s.pool, guestEventsSQL, user, from, to)
}

func (s *Store) GuestEvent(ctx context.Context, user, id domain.ID) (domain.Event, error) {
	list, err := listEvents(ctx, s.pool, guestEventSQL, user, id)
	if err != nil {
		return domain.Event{}, err
	}
	if len(list) == 0 {
		return domain.Event{}, domain.ErrNotFound
	}
	return list[0], nil
}

func (s *Store) GuestsOf(ctx context.Context, events []domain.ID) (map[domain.ID][]domain.Guest, error) {
	out := map[domain.ID][]domain.Guest{}
	if len(events) == 0 {
		return out, nil
	}
	rows, err := s.pool.Query(ctx, guestsOfSQL, events)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	for rows.Next() {
		var g domain.Guest
		if err := rows.Scan(&g.EventID, &g.UserID, &g.Name, &g.Status); err != nil {
			return nil, mapErr(err)
		}
		out[g.EventID] = append(out[g.EventID], g)
	}
	return out, mapErr(rows.Err())
}

// SetGuests makes users the whole guest list of an event the owner holds and
// says who is new and who is gone.
func (s *Store) SetGuests(ctx context.Context, e domain.Event, users []domain.ID) (added, removed []domain.ID, err error) {
	if users == nil {
		users = []domain.ID{}
	}
	err = s.rawTx(ctx, func(tx pgx.Tx, q *sqlc.Queries) error {
		collect := func(sql string) ([]domain.ID, error) {
			rows, err := tx.Query(ctx, sql, e.ID, e.OwnerID, users)
			if err != nil {
				return nil, err
			}
			return pgx.CollectRows(rows, pgx.RowTo[domain.ID])
		}
		if removed, err = collect(removeGuestsSQL); err != nil {
			return err
		}
		if added, err = collect(insertGuestsSQL); err != nil {
			return err
		}
		for _, id := range removed {
			if err := guestChange(ctx, q, e, id, domain.OpDelete); err != nil {
				return err
			}
		}
		for _, id := range added {
			if err := guestChange(ctx, q, e, id, domain.OpCreate); err != nil {
				return err
			}
		}
		if len(added)+len(removed) == 0 {
			return nil
		}
		return guestChange(ctx, q, e, e.OwnerID, domain.OpUpdate)
	})
	return added, removed, mapErr(err)
}

// CopyGuests carries the guest list over when a series is split in two.
func (s *Store) CopyGuests(ctx context.Context, from, to domain.ID) error {
	_, err := s.pool.Exec(ctx, copyGuestsSQL, from, to)
	return mapErr(err)
}

func (s *Store) AnswerGuest(ctx context.Context, e domain.Event, user domain.ID, status string, at time.Time) error {
	return mapErr(s.rawTx(ctx, func(tx pgx.Tx, q *sqlc.Queries) error {
		tag, err := tx.Exec(ctx, answerGuestSQL, e.Root(), user, status, at)
		if err := affected(tag.RowsAffected(), err); err != nil {
			return err
		}
		for _, id := range []domain.ID{e.OwnerID, user} {
			if err := guestChange(ctx, q, e, id, domain.OpUpdate); err != nil {
				return err
			}
		}
		return nil
	}))
}

func guestChange(ctx context.Context, q *sqlc.Queries, e domain.Event, owner domain.ID, op string) error {
	from, to := recurrence.Span(e)
	return recordChange(ctx, q, domain.Change{
		OwnerID: owner, Entity: domain.EntityFriend, EntityID: e.Root(), Op: op, From: &from, To: to,
	})
}

func (s *Store) RequestsOf(ctx context.Context, events []domain.ID) (map[domain.ID]domain.EventRequest, error) {
	out := map[domain.ID]domain.EventRequest{}
	if len(events) == 0 {
		return out, nil
	}
	rows, err := s.pool.Query(ctx, requestsOfSQL, events)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	for rows.Next() {
		var r domain.EventRequest
		if err := rows.Scan(&r.EventID, &r.ShareID, &r.Name, &r.Email, &r.Note, &r.Status, &r.CreatedAt); err != nil {
			return nil, mapErr(err)
		}
		out[r.EventID] = r
	}
	return out, mapErr(rows.Err())
}

func (s *Store) CreateRequest(ctx context.Context, r domain.EventRequest) error {
	_, err := s.pool.Exec(ctx, insertRequestSQL, r.EventID, r.ShareID, r.Name, r.Email, r.Note)
	return mapErr(err)
}

func (s *Store) AnswerRequest(ctx context.Context, event domain.ID, status string, at time.Time) error {
	tag, err := s.pool.Exec(ctx, answerRequestSQL, event, status, at)
	return affected(tag.RowsAffected(), err)
}

// PendingFor counts what still waits for the owner's answer: everything left
// through the link, or everything one signed-in person asked for.
func (s *Store) PendingFor(ctx context.Context, share, owner, from domain.ID) (int, error) {
	var n int64
	err := s.pool.QueryRow(ctx, pendingSQL, share, owner, from).Scan(&n)
	return int(n), mapErr(err)
}

// EventsByID includes deleted events: a declined one still has to be shown as
// declined to whoever added it.
func (s *Store) EventsByID(ctx context.Context, owner domain.ID, ids []domain.ID) ([]domain.Event, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	return listEvents(ctx, s.pool, requestEventsSQL, owner, ids)
}

// RemindableGuestEvents is what guests are to be reminded of. Each row comes
// back as if the guest owned it, with the reminders of their default calendar.
func (s *Store) RemindableGuestEvents(ctx context.Context, from, to time.Time, limit int) ([]domain.Event, error) {
	rows, err := s.pool.Query(ctx, guestRemindersSQL, from, to, limit)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	var out []domain.Event
	for rows.Next() {
		var guest domain.ID
		var mins []int32
		e, err := scanEvent(rows, &guest, &mins)
		if err != nil {
			return nil, mapErr(err)
		}
		e.OwnerID, e.Reminders = guest, ints(mins)
		out = append(out, e)
	}
	return out, mapErr(rows.Err())
}
