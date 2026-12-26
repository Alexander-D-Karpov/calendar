package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/mail"
	"slices"
	"strings"
	"time"

	"github.com/Alexander-D-Karpov/calendar/internal/clock"
	"github.com/Alexander-D-Karpov/calendar/internal/domain"
)

type GuestRepo interface {
	GuestEvents(ctx context.Context, user domain.ID, from, to time.Time) ([]domain.Event, error)
	GuestEvent(ctx context.Context, user, id domain.ID) (domain.Event, error)
	GuestsOf(ctx context.Context, events []domain.ID) (map[domain.ID][]domain.Guest, error)
	SetGuests(ctx context.Context, e domain.Event, users []domain.ID) (added, removed []domain.ID, err error)
	CopyGuests(ctx context.Context, from, to domain.ID) error
	AnswerGuest(ctx context.Context, e domain.Event, user domain.ID, status string, at time.Time) error
	RequestsOf(ctx context.Context, events []domain.ID) (map[domain.ID]domain.EventRequest, error)
	CreateRequest(ctx context.Context, r domain.EventRequest) error
	AnswerRequest(ctx context.Context, event domain.ID, status string, at time.Time) error
	PendingFor(ctx context.Context, share, owner, from domain.ID) (int, error)
	EventsByID(ctx context.Context, owner domain.ID, ids []domain.ID) ([]domain.Event, error)
}

// Notify tells one person something about a shared event. It must not block.
type Notify func(ctx context.Context, n domain.Notice)

// Mailer sends a plain letter to somebody who may have no account.
type Mailer func(ctx context.Context, kind, to, subject, body string)

type GuestsOptions struct {
	Repo    GuestRepo
	Events  *Events
	Friends *Friends
	Users   UserRepo
	Clock   clock.Clock
	Logger  *slog.Logger
	Notify  Notify
	Mail    Mailer
	BaseURL string
}

// Guests runs events that several people share. The event stays with whoever
// made it; everybody else is on its guest list, sees it at once and answers.
type Guests struct {
	repo    GuestRepo
	events  *Events
	friends *Friends
	users   UserRepo
	clock   clock.Clock
	logger  *slog.Logger
	notify  Notify
	mail    Mailer
	base    string
}

func NewGuests(o GuestsOptions) *Guests {
	if o.Clock == nil {
		o.Clock = clock.New()
	}
	if o.Logger == nil {
		o.Logger = slog.Default()
	}
	if o.Notify == nil {
		o.Notify = func(context.Context, domain.Notice) {}
	}
	if o.Mail == nil {
		o.Mail = func(context.Context, string, string, string, string) {}
	}
	return &Guests{
		repo: o.Repo, events: o.Events, friends: o.Friends, users: o.Users, clock: o.Clock,
		logger: o.Logger, notify: o.Notify, mail: o.Mail, base: o.BaseURL,
	}
}

// Occurrences are the events of other people the user has not declined.
func (s *Guests) Occurrences(ctx context.Context, user domain.ID, from, to time.Time, loc *time.Location) ([]domain.Occurrence, error) {
	rows, err := s.repo.GuestEvents(ctx, user, from, to)
	if err != nil {
		return nil, err
	}
	byOwner := map[domain.ID][]domain.Event{}
	var owners []domain.ID
	for _, e := range rows {
		if _, ok := byOwner[e.OwnerID]; !ok {
			owners = append(owners, e.OwnerID)
		}
		byOwner[e.OwnerID] = append(byOwner[e.OwnerID], e)
	}
	out := []domain.Occurrence{}
	for _, owner := range owners {
		occs, err := s.events.occurrences(ctx, owner, byOwner[owner], newWindow(from, to, loc))
		if err != nil {
			return nil, err
		}
		out = append(out, occs...)
	}
	sortOccurrences(out)
	return out, nil
}

// Party is everyone around one event.
type Party struct {
	Owner   string
	Guests  []domain.Guest
	Request *domain.EventRequest
}

func (p Party) Answer(user domain.ID) string {
	for _, g := range p.Guests {
		if g.UserID == user {
			return g.Status
		}
	}
	return ""
}

func (s *Guests) Parties(ctx context.Context, events []domain.Event) (map[domain.ID]Party, error) {
	roots := []domain.ID{}
	owners := map[domain.ID]domain.ID{}
	for _, e := range events {
		if id := e.Root(); owners[id] == domain.NilID {
			owners[id] = e.OwnerID
			roots = append(roots, id)
		}
	}
	guests, err := s.repo.GuestsOf(ctx, roots)
	if err != nil {
		return nil, err
	}
	requests, err := s.repo.RequestsOf(ctx, roots)
	if err != nil {
		return nil, err
	}
	names := map[domain.ID]string{}
	out := map[domain.ID]Party{}
	for _, id := range roots {
		p := Party{Guests: guests[id]}
		if r, ok := requests[id]; ok {
			p.Request = &r
		}
		if len(p.Guests) == 0 && p.Request == nil {
			continue
		}
		owner := owners[id]
		if _, ok := names[owner]; !ok {
			u, err := s.users.UserByID(ctx, owner)
			if err != nil {
				return nil, err
			}
			names[owner] = u.Name()
		}
		p.Owner = names[owner]
		out[id] = p
	}
	return out, nil
}

func (s *Guests) Party(ctx context.Context, e domain.Event) (Party, error) {
	m, err := s.Parties(ctx, []domain.Event{e})
	return m[e.Root()], err
}

func (s *Guests) Get(ctx context.Context, user, id domain.ID) (domain.Event, error) {
	return s.repo.GuestEvent(ctx, user, id)
}

// Set makes friends the whole guest list. Somebody already on it stays even if
// the friendship is over, so an old event can still be edited.
func (s *Guests) Set(ctx context.Context, e domain.Event, raw []string) error {
	e.ID, e.SeriesID = e.Root(), nil
	cur, err := s.repo.GuestsOf(ctx, []domain.ID{e.ID})
	if err != nil {
		return err
	}
	if len(raw) == 0 && len(cur[e.ID]) == 0 {
		return nil
	}
	list, err := s.friends.List(ctx, e.OwnerID)
	if err != nil {
		return err
	}
	known := map[domain.ID]bool{}
	for _, f := range list {
		known[f.ID] = true
	}
	for _, g := range cur[e.ID] {
		known[g.UserID] = true
	}
	var v domain.ValidationError
	ids := []domain.ID{}
	for _, r := range raw {
		id, err := domain.ParseID(strings.TrimSpace(r))
		if err != nil || !known[id] {
			v.Add("with", "contains someone who is not a friend")
			return v.Err()
		}
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	if len(ids) > domain.MaxGuests {
		v.Addf("with", "must have at most %d people", domain.MaxGuests)
		return v.Err()
	}
	return s.set(ctx, e, ids)
}

func (s *Guests) set(ctx context.Context, e domain.Event, ids []domain.ID) error {
	added, _, err := s.repo.SetGuests(ctx, e, ids)
	if err != nil {
		return err
	}
	if len(added) > 0 {
		s.tell(ctx, e, added, "invites you: ")
	}
	return nil
}

// Moved follows an edit: a series that was split keeps its people on both
// halves, and guests hear about a new time. The answers themselves are reset by
// the database, which sees every writer and not only this one.
func (s *Guests) Moved(ctx context.Context, before, after domain.Event) error {
	if before.Root() != after.Root() {
		if err := s.repo.CopyGuests(ctx, before.Root(), after.Root()); err != nil {
			return err
		}
	}
	if before.Start.Equal(after.Start) && before.End.Equal(after.End) {
		return nil
	}
	guests, err := s.repo.GuestsOf(ctx, []domain.ID{after.Root()})
	if err != nil {
		return err
	}
	ids := []domain.ID{}
	for _, g := range guests[after.Root()] {
		ids = append(ids, g.UserID)
	}
	if len(ids) > 0 {
		s.tell(ctx, after, ids, "moved: ")
	}
	return nil
}

func (s *Guests) tell(ctx context.Context, e domain.Event, to []domain.ID, what string) {
	owner, err := s.users.UserByID(ctx, e.OwnerID)
	if err != nil {
		s.logger.LogAttrs(ctx, slog.LevelWarn, "guest notice failed", slog.Any("err", err))
		return
	}
	for _, id := range to {
		u, err := s.users.UserByID(ctx, id)
		if err != nil {
			continue
		}
		s.notify(ctx, domain.Notice{
			OwnerID: id, Title: owner.Name() + " " + what + titled(e.Title), Body: whenFor(e, u),
			URL: s.base + "/events/" + e.Root().String(), Tag: "event-" + e.Root().String(),
		})
	}
}

// Answer records what a guest, or the owner of a share link, said.
func (s *Guests) Answer(ctx context.Context, user, id domain.ID, status string) error {
	if status != domain.AnswerYes && status != domain.AnswerNo {
		var v domain.ValidationError
		v.Add("answer", "must be yes or no")
		return v.Err()
	}
	now := s.clock.Now().UTC()
	e, err := s.repo.GuestEvent(ctx, user, id)
	if errors.Is(err, domain.ErrNotFound) {
		return s.answerRequest(ctx, user, id, status, now)
	}
	if err != nil {
		return err
	}
	if err := s.repo.AnswerGuest(ctx, e, user, status, now); err != nil {
		return err
	}
	u, err := s.users.UserByID(ctx, user)
	if err != nil {
		return err
	}
	owner, err := s.users.UserByID(ctx, e.OwnerID)
	if err != nil {
		return err
	}
	s.notify(ctx, domain.Notice{
		OwnerID: e.OwnerID, Title: u.Name() + " " + said(status) + ": " + titled(e.Title), Body: whenFor(e, owner),
		URL: s.base + "/events/" + e.Root().String(), Tag: "event-" + e.Root().String(),
	})
	return nil
}

func (s *Guests) answerRequest(ctx context.Context, owner, id domain.ID, status string, now time.Time) error {
	e, err := s.events.Get(ctx, owner, id)
	if err != nil {
		return err
	}
	m, err := s.repo.RequestsOf(ctx, []domain.ID{id})
	if err != nil {
		return err
	}
	r, ok := m[id]
	if !ok {
		return domain.ErrNotFound
	}
	if status == domain.AnswerYes {
		_, err = s.events.Update(ctx, owner, id, domain.EventPatch{Status: domain.Some(domain.StatusConfirmed)}, Edit{Scope: domain.ScopeAll})
	} else {
		err = s.events.Delete(ctx, owner, id, Edit{Scope: domain.ScopeAll})
	}
	if err != nil {
		return err
	}
	if err := s.repo.AnswerRequest(ctx, id, status, now); err != nil {
		return err
	}
	if r.Email != "" {
		u, err := s.users.UserByID(ctx, owner)
		if err != nil {
			return err
		}
		s.mail(ctx, "event_answer", r.Email, u.Name()+" "+said(status)+": "+titled(e.Title),
			"Hi "+r.Name+",\n\n"+u.Name()+" "+said(status)+" the event you added.\n\n"+
				titled(e.Title)+"\n"+whenIn(e, e.Zone(), u.TimeFormat != domain.TimeFormat12)+" ("+e.Zone().String()+")\n")
	}
	return nil
}

// Request is an event added from a share page.
type Request struct {
	Share domain.Share
	Title string
	Start time.Time
	End   time.Time
	TZ    string
	Name  string
	Email string
	Note  string
	From  time.Time // the period of the link
	Until time.Time
}

func (s *Guests) checkRequest(ctx context.Context, r *Request, from domain.ID) error {
	if !r.Share.AllowEvents {
		return fmt.Errorf("%w: this link does not take events", domain.ErrForbidden)
	}
	var v domain.ValidationError
	r.Title = strings.TrimSpace(r.Title)
	v.Length("title", r.Title, 1, 200)
	switch {
	case !r.End.After(r.Start):
		v.Add("end", "must be after start")
	case r.End.Sub(r.Start) > domain.MaxRequestDuration:
		v.Add("end", "must be within a day of start")
	case r.Start.Before(s.clock.Now()):
		v.Add("start", "must not be in the past")
	case r.Start.Before(r.From) || !r.Start.Before(r.Until):
		v.Add("start", "must be within the period of the link")
	}
	if err := v.Err(); err != nil {
		return err
	}
	n, err := s.repo.PendingFor(ctx, r.Share.ID, r.Share.OwnerID, from)
	if err != nil {
		return err
	}
	if n >= domain.MaxPendingRequests {
		return fmt.Errorf("%w: too many events already wait for an answer here", domain.ErrConflict)
	}
	return nil
}

func (r Request) patch() domain.EventPatch {
	return domain.EventPatch{
		Title:    domain.Some(r.Title),
		Start:    domain.Some(r.Start.UTC().Format(time.RFC3339)),
		End:      domain.Some(r.End.UTC().Format(time.RFC3339)),
		Timezone: domain.Some(r.TZ),
	}
}

// Leave puts a visitor's event into the calendar of whoever shares the link. It
// is tentative until they answer.
func (s *Guests) Leave(ctx context.Context, r Request) (domain.Event, error) {
	r.Name, r.Email, r.Note = strings.TrimSpace(r.Name), strings.TrimSpace(r.Email), strings.TrimSpace(r.Note)
	var v domain.ValidationError
	v.Length("name", r.Name, 1, 100)
	v.Length("note", r.Note, 0, 2000)
	if r.Email != "" {
		if a, err := mail.ParseAddress(r.Email); err != nil || a.Address != r.Email || len(r.Email) > 254 {
			v.Add("email", "must be an email address")
		}
	}
	if err := v.Err(); err != nil {
		return domain.Event{}, err
	}
	if err := s.checkRequest(ctx, &r, domain.NilID); err != nil {
		return domain.Event{}, err
	}
	owner := r.Share.OwnerID
	p := r.patch()
	p.Status = domain.Some(domain.StatusTentative)
	e, err := s.events.Create(ctx, owner, p)
	if err != nil {
		return domain.Event{}, err
	}
	share := r.Share.ID
	if err := s.repo.CreateRequest(ctx, domain.EventRequest{EventID: e.ID, ShareID: &share, Name: r.Name, Email: r.Email, Note: r.Note}); err != nil {
		return domain.Event{}, errors.Join(err, s.events.Delete(ctx, owner, e.ID, Edit{Scope: domain.ScopeAll}))
	}
	if u, err := s.users.UserByID(ctx, owner); err == nil {
		s.notify(ctx, domain.Notice{
			OwnerID: owner, Title: r.Name + " adds: " + titled(e.Title), Body: whenFor(e, u),
			URL: s.base + "/events/" + e.ID.String(), Tag: "event-" + e.ID.String(),
		})
	}
	return e, nil
}

// Join is Leave for a visitor who is signed in: the event is theirs, and the
// person behind the link is its guest.
func (s *Guests) Join(ctx context.Context, user domain.ID, r Request) (domain.Event, error) {
	if user == r.Share.OwnerID {
		return domain.Event{}, fmt.Errorf("%w: this is your own link", domain.ErrConflict)
	}
	if err := s.checkRequest(ctx, &r, user); err != nil {
		return domain.Event{}, err
	}
	p := r.patch()
	if note := strings.TrimSpace(r.Note); note != "" {
		p.Body = domain.Some(note)
	}
	e, err := s.events.Create(ctx, user, p)
	if err != nil {
		return domain.Event{}, err
	}
	return e, s.set(ctx, e, []domain.ID{r.Share.OwnerID})
}

// Left finds events a visitor added earlier, for the page they come back to.
func (s *Guests) Left(ctx context.Context, sh domain.Share, ids []domain.ID) ([]domain.Event, map[domain.ID]domain.EventRequest, error) {
	reqs, err := s.repo.RequestsOf(ctx, ids)
	if err != nil {
		return nil, nil, err
	}
	keep := []domain.ID{}
	for id, r := range reqs {
		if r.ShareID != nil && *r.ShareID == sh.ID {
			keep = append(keep, id)
		}
	}
	events, err := s.repo.EventsByID(ctx, sh.OwnerID, keep)
	return events, reqs, err
}

func (s *Guests) Withdraw(ctx context.Context, sh domain.Share, id domain.ID) error {
	events, _, err := s.Left(ctx, sh, []domain.ID{id})
	if err != nil {
		return err
	}
	if len(events) == 0 || events[0].DeletedAt != nil {
		return domain.ErrNotFound
	}
	return s.events.Delete(ctx, sh.OwnerID, id, Edit{Scope: domain.ScopeAll})
}

func said(status string) string {
	if status == domain.AnswerYes {
		return "accepted"
	}
	return "declined"
}

func titled(s string) string {
	if s == "" {
		return "(no title)"
	}
	return s
}

func whenFor(e domain.Event, u domain.User) string {
	return whenIn(e, u.Location(), u.TimeFormat != domain.TimeFormat12)
}

func whenIn(e domain.Event, loc *time.Location, clock24 bool) string {
	if e.AllDay {
		return e.Start.Format("Mon 2 Jan")
	}
	layout := "15:04"
	if !clock24 {
		layout = "3:04 PM"
	}
	return e.Start.In(loc).Format("Mon 2 Jan "+layout) + " – " + e.End.In(loc).Format(layout)
}
