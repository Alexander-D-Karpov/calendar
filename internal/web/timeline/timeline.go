package timeline

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/Alexander-D-Karpov/calendar/internal/domain"
	"github.com/Alexander-D-Karpov/calendar/internal/recurrence"
	"github.com/Alexander-D-Karpov/calendar/internal/service"
	"github.com/Alexander-D-Karpov/calendar/internal/view"
)

const tooMany = "This period has too many events to show. Pick a shorter view."

type SleepRepo interface {
	SleepSchedule(ctx context.Context, user domain.ID) ([]domain.SleepWindow, error)
}

type ChangeRepo interface {
	LatestSeq(ctx context.Context, owner domain.ID) (int64, error)
	ChangesSince(ctx context.Context, owner domain.ID, since int64, limit int) ([]domain.Change, error)
}

type Source struct {
	Events  *service.Events
	Lists   *service.TodoLists
	Todos   *service.Todos
	Sleep   SleepRepo
	Changes ChangeRepo
	Guests  *service.Guests
	Friends *service.Friends
}

type Query struct {
	Owner     domain.User
	Loc       *time.Location
	Period    view.Period
	Calendars []domain.Calendar
	Selected  []domain.ID
	Todos     bool
	Sleep     bool
	Shared    bool // events other people put the owner on, and who is on the owner's
	Public    bool // the page is not the owner's own, see public
	Viewer    domain.ID
}

type Result struct {
	Items  []view.Item
	Sleep  []domain.SleepWindow
	Seq    int64
	Notice string
}

func (s Source) Load(ctx context.Context, q Query) (Result, error) {
	var res Result
	seq, err := s.Changes.LatestSeq(ctx, q.Owner.ID)
	if err != nil {
		return res, err
	}
	res.Seq = seq
	if len(q.Selected) > 0 {
		from, to := q.Period.Range(q.Loc)
		ids := make([]string, len(q.Selected))
		for i, id := range q.Selected {
			ids[i] = id.String()
		}
		occs, err := s.Events.List(ctx, q.Owner.ID, service.EventQuery{
			From:      from.Format(time.RFC3339),
			To:        to.Format(time.RFC3339),
			Calendars: ids,
			Expand:    true,
		})
		switch {
		case errors.Is(err, recurrence.ErrTooMany):
			res.Notice = tooMany
		case err != nil:
			return res, err
		default:
			res.Items = view.FromOccurrences(occs, q.Calendars)
			if q.Shared {
				if err := s.parties(ctx, occs, res.Items); err != nil {
					return res, err
				}
			}
			if q.Public {
				if res.Items, err = s.public(ctx, q, occs, res.Items); err != nil {
					return res, err
				}
			}
		}
	}
	if q.Shared && res.Notice == "" {
		items, err := s.invited(ctx, q)
		if err != nil {
			return res, err
		}
		res.Items = append(res.Items, items...)
	}
	if q.Todos {
		lists, err := s.Lists.List(ctx, q.Owner.ID)
		if err != nil {
			return res, err
		}
		todos, err := s.Todos.Scheduled(ctx, q.Owner.ID, q.Period.Start, q.Period.End)
		if err != nil {
			return res, err
		}
		res.Items = append(res.Items, view.FromTodos(todos, lists)...)
	}
	if q.Sleep && q.Owner.SleepEnabled && q.Period.Kind.Timed() {
		if res.Sleep, err = s.Sleep.SleepSchedule(ctx, q.Owner.ID); err != nil {
			return res, err
		}
	}
	return res, nil
}

// public fits the events for a page strangers can open. What another visitor
// added is that visitor's business and shows only as taken time, and so does an
// event of somebody else the owner takes part in, unless the reader is in it.
func (s Source) public(ctx context.Context, q Query, occs []domain.Occurrence, items []view.Item) ([]view.Item, error) {
	if err := s.parties(ctx, occs, items); err != nil {
		return nil, err
	}
	for i := range items {
		if items[i].From != "" {
			items[i].Title, items[i].Location, items[i].Excerpt = "Busy", "", ""
		}
		items[i].From, items[i].People, items[i].Pending = "", "", false
	}
	if !slices.Contains(q.Selected, home(q.Calendars).ID) {
		return items, nil
	}
	from, to := q.Period.Range(q.Loc)
	occs, err := s.Guests.Occurrences(ctx, q.Owner.ID, from, to, q.Loc)
	if err != nil {
		return nil, err
	}
	events := make([]domain.Event, len(occs))
	for i, o := range occs {
		events[i] = o.Event
	}
	m, err := s.Guests.Parties(ctx, events)
	if err != nil {
		return nil, err
	}
	for i, it := range view.FromOccurrences(occs, nil) {
		p, mine := m[events[i].Root()], events[i].OwnerID == q.Viewer
		it.Color = view.Hex(home(q.Calendars).Color)
		it.Pending = mine && p.Answer(q.Owner.ID) == domain.AnswerWait
		if !mine && p.Answer(q.Viewer) == "" {
			it.Title, it.Location, it.Excerpt, it.Private = "Busy", "", "", false
		}
		items = append(items, it)
	}
	return items, nil
}

// parties fills in who else is in the owner's own events.
func (s Source) parties(ctx context.Context, occs []domain.Occurrence, items []view.Item) error {
	events := make([]domain.Event, len(occs))
	for i, o := range occs {
		events[i] = o.Event
	}
	m, err := s.Guests.Parties(ctx, events)
	if err != nil {
		return err
	}
	for i := range items {
		p, ok := m[events[i].Root()]
		if !ok {
			continue
		}
		names := make([]string, len(p.Guests))
		for j, g := range p.Guests {
			names[j] = g.Name
		}
		items[i].People = strings.Join(names, ", ")
		if p.Request != nil {
			items[i].From = p.Request.Name
			items[i].Pending = p.Request.Status == domain.AnswerWait
		}
	}
	return nil
}

// invited is what other people put into the owner's calendar.
func (s Source) invited(ctx context.Context, q Query) ([]view.Item, error) {
	from, to := q.Period.Range(q.Loc)
	occs, err := s.Guests.Occurrences(ctx, q.Owner.ID, from, to, q.Loc)
	if err != nil || len(occs) == 0 {
		return nil, err
	}
	events := make([]domain.Event, len(occs))
	for i, o := range occs {
		events[i] = o.Event
	}
	m, err := s.Guests.Parties(ctx, events)
	if err != nil {
		return nil, err
	}
	items := view.FromOccurrences(occs, nil)
	for i := range items {
		p := m[events[i].Root()]
		items[i].Color = view.Hex(home(q.Calendars).Color)
		items[i].ReadOnly = true
		items[i].From = p.Owner
		items[i].Pending = p.Answer(q.Owner.ID) == domain.AnswerWait
	}
	return items, nil
}

// home is the calendar where events of other people belong.
func home(cals []domain.Calendar) domain.Calendar {
	for _, c := range cals {
		if c.IsDefault {
			return c
		}
	}
	return domain.Calendar{Color: domain.DefaultCalendarColor}
}

// Friend is somebody else's calendar as far as they let the viewer see it.
func (s Source) Friend(ctx context.Context, viewer domain.ID, f domain.Friend, p view.Period, loc *time.Location) ([]view.Item, error) {
	if f.Shows == domain.DetailNone {
		return nil, nil
	}
	back, err := s.Friends.Get(ctx, f.ID, viewer)
	if err != nil || len(back.Calendars) == 0 {
		return nil, err
	}
	from, to := p.Range(loc)
	items, err := s.occurrences(ctx, f.ID, back.Calendars, from, to)
	if err != nil {
		return nil, err
	}
	occs, err := s.Guests.Occurrences(ctx, f.ID, from, to, loc)
	if err != nil {
		return nil, err
	}
	events := make([]domain.Event, len(occs))
	for i, o := range occs {
		events[i] = o.Event
	}
	parties, err := s.Guests.Parties(ctx, events)
	if err != nil {
		return nil, err
	}
	shared := view.FromOccurrences(occs, nil)
	for i := range shared {
		// Somebody else's event is not this friend's to show, unless the viewer
		// is in it too.
		e := events[i]
		if e.OwnerID != viewer && parties[e.Root()].Answer(viewer) == "" {
			shared[i].Private = true
		}
	}
	return view.ForFriend(append(items, shared...), f.Shows), nil
}

// Link is the calendar behind a share link, as the link shows it.
func (s Source) Link(ctx context.Context, viewer domain.ID, sh domain.Share, p view.Period, loc *time.Location) ([]view.Item, error) {
	if len(sh.Calendars) == 0 {
		return nil, nil
	}
	cals, err := s.Friends.Calendars(ctx, sh.OwnerID)
	if err != nil {
		return nil, err
	}
	res, err := s.Load(ctx, Query{
		Owner: domain.User{ID: sh.OwnerID}, Loc: loc, Period: p, Calendars: cals, Selected: sh.Calendars, Public: true, Viewer: viewer,
	})
	return view.Redact(res.Items, sh.Detail), err
}

func (s Source) occurrences(ctx context.Context, owner domain.ID, cals []domain.ID, from, to time.Time) ([]view.Item, error) {
	ids := make([]string, len(cals))
	for i, id := range cals {
		ids[i] = id.String()
	}
	occs, err := s.Events.List(ctx, owner, service.EventQuery{
		From: from.Format(time.RFC3339), To: to.Format(time.RFC3339), Calendars: ids, Expand: true,
	})
	if errors.Is(err, recurrence.ErrTooMany) {
		return nil, nil
	}
	return view.FromOccurrences(occs, nil), err
}

func LiveURL(base string, p view.Period, loc *time.Location) string {
	from, to := p.Range(loc)
	q := url.Values{"from": {from.UTC().Format(time.RFC3339)}, "to": {to.UTC().Format(time.RFC3339)}}
	return base + "?" + q.Encode()
}
