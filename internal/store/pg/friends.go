package pg

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Alexander-D-Karpov/calendar/internal/db/sqlc"
	"github.com/Alexander-D-Karpov/calendar/internal/domain"
)

const personName = `coalesce(nullif(u.display_name, ''), split_part(u.email::text, '@', 1))`

const (
	friendsSQL = `SELECT u.id, ` + personName + `, u.email, m.detail, t.detail, m.created_at,
		array(SELECT c.calendar_id FROM friendship_calendars c
			WHERE c.user_id = m.user_id AND c.friend_id = m.friend_id ORDER BY c.calendar_id)
		FROM friendships m
		JOIN friendships t ON t.user_id = m.friend_id AND t.friend_id = m.user_id
		JOIN users u ON u.id = m.friend_id
		WHERE m.user_id = $1 AND u.disabled_at IS NULL`
	friendsOrder = ` ORDER BY m.created_at, u.id`

	saveFriendshipSQL = `INSERT INTO friendships (user_id, friend_id, detail) VALUES ($1, $2, $3)
		ON CONFLICT (user_id, friend_id) DO UPDATE SET detail = EXCLUDED.detail, updated_at = now()`
	updateFriendshipSQL = `UPDATE friendships SET detail = $3, updated_at = now() WHERE user_id = $1 AND friend_id = $2`
	clearFriendCalsSQL  = `DELETE FROM friendship_calendars WHERE user_id = $1 AND friend_id = $2`
	insertFriendCalsSQL = `INSERT INTO friendship_calendars (user_id, friend_id, calendar_id)
		SELECT $1, $2, unnest($3::uuid[])`
	deleteFriendshipSQL = `DELETE FROM friendships
		WHERE (user_id = $1 AND friend_id = $2) OR (user_id = $2 AND friend_id = $1)`

	inviteColumns = `i.id, i.owner_id, ` + personName + `, u.email, coalesce(i.email::text, ''), i.to_user_id, i.label,
		i.token_hash, i.token_enc, i.detail, i.created_at, i.expires_at,
		array(SELECT c.calendar_id FROM friend_invite_calendars c WHERE c.invite_id = i.id ORDER BY c.calendar_id)`
	inviteFrom      = ` FROM friend_invites i JOIN users u ON u.id = i.owner_id AND u.disabled_at IS NULL`
	sentInvitesSQL  = `SELECT ` + inviteColumns + inviteFrom + ` WHERE i.owner_id = $1 AND i.expires_at > $2 ORDER BY i.created_at DESC, i.id`
	inviteByHashSQL = `SELECT ` + inviteColumns + inviteFrom + ` WHERE i.token_hash = $1 AND i.expires_at > $2`
	inviteByIDSQL   = `SELECT ` + inviteColumns + inviteFrom + ` WHERE i.id = $1 AND i.expires_at > $2`
	// An address only counts once its owner has proved it, or anyone could register
	// somebody else's email and collect the invites sent to it.
	incomingInvitesSQL = `SELECT ` + inviteColumns + inviteFrom + `
		JOIN users me ON me.id = $1
		WHERE i.expires_at > $2 AND i.owner_id <> me.id
			AND (i.to_user_id = me.id OR (i.email = me.email AND me.email_verified_at IS NOT NULL))
		ORDER BY i.created_at DESC, i.id`
	replaceInviteSQL = `DELETE FROM friend_invites
		WHERE owner_id = $1 AND (email = $2::citext OR to_user_id = $3 OR expires_at <= now())`
	insertInviteSQL = `INSERT INTO friend_invites (id, owner_id, email, to_user_id, label, token_hash, token_enc, detail, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`
	insertInviteCalsSQL = `INSERT INTO friend_invite_calendars (invite_id, calendar_id, owner_id) SELECT $1, unnest($2::uuid[]), $3`
	deleteInviteSQL     = `DELETE FROM friend_invites WHERE id = $1`
	cancelInviteSQL     = `DELETE FROM friend_invites WHERE id = $1 AND owner_id = $2`
)

func scanFriend(row pgx.Row) (domain.Friend, error) {
	var f domain.Friend
	err := row.Scan(&f.ID, &f.Name, &f.Email, &f.Sees, &f.Shows, &f.Since, &f.Calendars)
	return f, err
}

func (s *Store) Friends(ctx context.Context, user domain.ID) ([]domain.Friend, error) {
	rows, err := s.pool.Query(ctx, friendsSQL+friendsOrder, user)
	if err != nil {
		return nil, mapErr(err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (domain.Friend, error) { return scanFriend(r) })
	return out, mapErr(err)
}

func (s *Store) Friend(ctx context.Context, user, friend domain.ID) (domain.Friend, error) {
	f, err := scanFriend(s.pool.QueryRow(ctx, friendsSQL+` AND m.friend_id = $2`, user, friend))
	return f, mapErr(err)
}

func (s *Store) SetFriendAccess(ctx context.Context, user, friend domain.ID, detail string, cals []domain.ID) error {
	return mapErr(s.rawTx(ctx, func(tx pgx.Tx, q *sqlc.Queries) error {
		tag, err := tx.Exec(ctx, updateFriendshipSQL, user, friend, detail)
		if err := affected(tag.RowsAffected(), err); err != nil {
			return err
		}
		if err := setFriendCalendars(ctx, tx, user, friend, cals); err != nil {
			return err
		}
		return friendChange(ctx, q, friend, user, domain.OpUpdate)
	}))
}

func (s *Store) RemoveFriend(ctx context.Context, user, friend domain.ID) error {
	return mapErr(s.rawTx(ctx, func(tx pgx.Tx, q *sqlc.Queries) error {
		tag, err := tx.Exec(ctx, deleteFriendshipSQL, user, friend)
		if err := affected(tag.RowsAffected(), err); err != nil {
			return err
		}
		return friendChange(ctx, q, friend, user, domain.OpDelete)
	}))
}

func setFriendCalendars(ctx context.Context, tx pgx.Tx, user, friend domain.ID, cals []domain.ID) error {
	if _, err := tx.Exec(ctx, clearFriendCalsSQL, user, friend); err != nil || len(cals) == 0 {
		return err
	}
	_, err := tx.Exec(ctx, insertFriendCalsSQL, user, friend, cals)
	return err
}

func friendChange(ctx context.Context, q *sqlc.Queries, owner, id domain.ID, op string) error {
	return recordChange(ctx, q, domain.Change{OwnerID: owner, Entity: domain.EntityFriend, EntityID: id, Op: op})
}

func scanInvite(row pgx.Row) (domain.FriendInvite, error) {
	var i domain.FriendInvite
	err := row.Scan(&i.ID, &i.OwnerID, &i.OwnerName, &i.OwnerEmail, &i.Email, &i.ToUser, &i.Label,
		&i.TokenHash, &i.TokenEnc, &i.Detail, &i.CreatedAt, &i.ExpiresAt, &i.Calendars)
	return i, err
}

func (s *Store) invites(ctx context.Context, sql string, args ...any) ([]domain.FriendInvite, error) {
	rows, err := s.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, mapErr(err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (domain.FriendInvite, error) { return scanInvite(r) })
	return out, mapErr(err)
}

func (s *Store) SentInvites(ctx context.Context, owner domain.ID, now time.Time) ([]domain.FriendInvite, error) {
	return s.invites(ctx, sentInvitesSQL, owner, now)
}

func (s *Store) IncomingInvites(ctx context.Context, user domain.ID, now time.Time) ([]domain.FriendInvite, error) {
	return s.invites(ctx, incomingInvitesSQL, user, now)
}

func (s *Store) InviteByTokenHash(ctx context.Context, hash []byte, now time.Time) (domain.FriendInvite, error) {
	i, err := scanInvite(s.pool.QueryRow(ctx, inviteByHashSQL, hash, now))
	return i, mapErr(err)
}

// CreateInvite replaces an earlier invite to the same person, so asking twice
// changes what was offered instead of piling up links.
func (s *Store) CreateInvite(ctx context.Context, i domain.FriendInvite) (domain.FriendInvite, error) {
	err := s.rawTx(ctx, func(tx pgx.Tx, q *sqlc.Queries) error {
		if _, err := tx.Exec(ctx, replaceInviteSQL, i.OwnerID, textPtr(i.Email), i.ToUser); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, insertInviteSQL, i.ID, i.OwnerID, textPtr(i.Email), i.ToUser, i.Label,
			i.TokenHash, i.TokenEnc, i.Detail, i.ExpiresAt)
		if err != nil {
			return err
		}
		if len(i.Calendars) > 0 {
			if _, err := tx.Exec(ctx, insertInviteCalsSQL, i.ID, i.Calendars, i.OwnerID); err != nil {
				return err
			}
		}
		if i.ToUser != nil {
			return friendChange(ctx, q, *i.ToUser, i.ID, domain.OpCreate)
		}
		return nil
	})
	return i, mapErr(err)
}

// AcceptInvite turns the invite into both halves of a friendship. The row lock
// makes a second click, or a second person with the same link, find nothing.
func (s *Store) AcceptInvite(ctx context.Context, id, user domain.ID, detail string, cals []domain.ID, now time.Time) (domain.FriendInvite, error) {
	var out domain.FriendInvite
	err := s.rawTx(ctx, func(tx pgx.Tx, q *sqlc.Queries) error {
		i, err := scanInvite(tx.QueryRow(ctx, inviteByIDSQL+` FOR UPDATE OF i`, id, now))
		if err != nil {
			return err
		}
		for _, half := range []struct {
			from, to domain.ID
			detail   string
			cals     []domain.ID
		}{{i.OwnerID, user, i.Detail, i.Calendars}, {user, i.OwnerID, detail, cals}} {
			if _, err := tx.Exec(ctx, saveFriendshipSQL, half.from, half.to, half.detail); err != nil {
				return err
			}
			if err := setFriendCalendars(ctx, tx, half.from, half.to, half.cals); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, deleteInviteSQL, id); err != nil {
			return err
		}
		out = i
		return friendChange(ctx, q, i.OwnerID, user, domain.OpCreate)
	})
	return out, mapErr(err)
}

func (s *Store) DeleteInvite(ctx context.Context, id domain.ID) error {
	tag, err := s.pool.Exec(ctx, deleteInviteSQL, id)
	return affected(tag.RowsAffected(), err)
}

func (s *Store) CancelInvite(ctx context.Context, owner, id domain.ID) error {
	tag, err := s.pool.Exec(ctx, cancelInviteSQL, id, owner)
	return affected(tag.RowsAffected(), err)
}
