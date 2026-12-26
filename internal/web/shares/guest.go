package shares

import (
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/Alexander-D-Karpov/calendar/internal/domain"
	"github.com/Alexander-D-Karpov/calendar/internal/service"
	"github.com/Alexander-D-Karpov/calendar/internal/view"
	"github.com/Alexander-D-Karpov/calendar/internal/web"
)

const (
	leftCookie  = "left"
	leftTTL     = 180 * 24 * time.Hour
	maxLeft     = 20
	localLayout = "2006-01-02T15:04"
)

// ownEvent is something the visitor added here earlier.
type ownEvent struct {
	Event  domain.Event
	Status string
	When   string
	Href   string
}

func (o ownEvent) Label() string {
	switch o.Status {
	case domain.AnswerYes:
		return "Accepted"
	case domain.AnswerNo:
		return "Declined"
	}
	return "Waiting for an answer"
}

// own finds what a visitor without an account added from this browser and takes
// those events out of the shared ones, so they are not drawn twice.
func (m *Module) own(r *http.Request, pg page, items []view.Item) ([]ownEvent, []view.Item, error) {
	ids := m.left(r)
	if len(ids) == 0 || !pg.guest() {
		return nil, items, nil
	}
	events, reqs, err := m.guests.Left(r.Context(), pg.share, ids)
	if err != nil {
		return nil, nil, err
	}
	mine := map[string]bool{}
	var out []ownEvent
	for _, e := range events {
		status := reqs[e.ID].Status
		if e.DeletedAt != nil && status != domain.AnswerNo {
			continue // withdrawn, or removed later by the owner
		}
		mine[e.ID.String()] = true
		out = append(out, ownEvent{Event: e, Status: status, When: when(e, pg), Href: pg.path() + "/events/" + e.ID.String()})
	}
	slices.SortFunc(out, func(a, b ownEvent) int { return a.Event.Start.Compare(b.Event.Start) })
	rest := slices.DeleteFunc(slices.Clone(items), func(it view.Item) bool { return mine[it.ID] })
	return out, rest, nil
}

func ownItems(own []ownEvent) []view.Item {
	var out []view.Item
	for _, o := range own {
		if o.Status == domain.AnswerNo {
			continue
		}
		e := o.Event
		out = append(out, view.Item{
			ID: e.ID.String(), Title: e.Title, Color: ownColor, Start: e.Start, End: e.End, Link: o.Href,
			ReadOnly: true, Pending: o.Status == domain.AnswerWait,
		})
	}
	return out
}

var ownColor = view.PeopleColors[0]

func (m *Module) left(r *http.Request) []domain.ID {
	var raw []string
	m.site.ReadSealed(r, leftCookie, &raw)
	var out []domain.ID
	for _, s := range raw {
		if id, err := domain.ParseID(s); err == nil {
			out = append(out, id)
		}
	}
	return out
}

func (m *Module) remember(w http.ResponseWriter, r *http.Request, id domain.ID) error {
	raw := []string{id.String()}
	for _, x := range m.left(r) {
		if len(raw) < maxLeft {
			raw = append(raw, x.String())
		}
	}
	return m.site.SetSealed(w, leftCookie, raw, leftTTL)
}

func when(e domain.Event, pg page) string {
	s, en := e.Start.In(pg.loc), e.End.In(pg.loc)
	return s.Format("Mon 2 Jan") + ", " + view.Clock(s, pg.clock24()) + "–" + view.Clock(en, pg.clock24())
}

// newLinks offers only the time a visitor can still ask for.
func newLinks(pg page, now time.Time) func(time.Time, int, bool) string {
	from, until := pg.period.Range(pg.loc)
	return func(d time.Time, minute int, allDay bool) string {
		at := time.Date(d.Year(), d.Month(), d.Day(), 0, minute, 0, 0, pg.loc)
		if allDay {
			at = time.Date(d.Year(), d.Month(), d.Day(), 12, 0, 0, 0, pg.loc)
		}
		if at.Before(from) || !at.Before(until) || !at.Add(time.Hour).After(now) {
			return ""
		}
		if at.Before(now) {
			at = now.In(pg.loc).Truncate(15 * time.Minute).Add(15 * time.Minute)
		}
		q := url.Values{"date": {at.Format(domain.DateLayout)}, "time": {at.Format("15:04")}}
		if pg.asked {
			q.Set("tz", pg.loc.String())
		}
		return pg.path() + "/new?" + q.Encode()
	}
}

func firstFree(pg page, shown view.Period, now time.Time) (time.Time, int, bool) {
	n := now.In(pg.loc)
	if today := view.Date(n); shown.Contains(today) && n.Hour() < 23 {
		return today, (n.Hour() + 1) * 60, false
	}
	if from, _ := shown.Range(pg.loc); from.After(now) {
		return shown.Start, 12 * 60, false
	}
	return view.Date(n.AddDate(0, 0, 1)), 12 * 60, false
}

type requestView struct {
	Action   string
	Cancel   string
	Back     string
	TZ       string
	SignedIn bool
	Name     string
}

func (m *Module) newEvent(w http.ResponseWriter, r *http.Request) {
	pg, ok := m.open(w, r, false)
	if !ok {
		return
	}
	if !pg.takesEvents(m.site.Clock().Now()) {
		m.site.Fail(w, r, domain.ErrNotFound)
		return
	}
	q := r.URL.Query()
	day, ok := view.ParseDate(q.Get("date"))
	if !ok || !pg.period.Contains(day) {
		day = pg.period.Start
	}
	start, err := time.Parse("15:04", q.Get("time"))
	if err != nil {
		start = time.Date(0, 1, 1, 12, 0, 0, 0, time.UTC)
	}
	end := start.Add(time.Hour)
	if t, err := time.Parse("15:04", q.Get("end")); err == nil && t.After(start) {
		end = t
	}
	vals := url.Values{
		"date": {day.Format(domain.DateLayout)}, "start_time": {start.Format("15:04")}, "end_time": {end.Format("15:04")},
	}
	back := pg.path()
	if pg.asked {
		back += "?" + url.Values{"tz": {pg.loc.String()}}.Encode()
	}
	m.renderRequest(w, r, pg, http.StatusOK, web.NewForm(vals), back)
}

func (m *Module) renderRequest(w http.ResponseWriter, r *http.Request, pg page, status int, f *web.Form, back string) {
	rv := requestView{Action: pg.path() + "/events", Cancel: back, Back: back, TZ: pg.loc.String(), SignedIn: pg.viewer != nil, Name: pg.share.Name}
	p := &web.Page{Title: "New event", Data: rv, Form: f}
	if pg.viewer != nil {
		p.User = &pg.viewer.User
	}
	m.site.RenderBlock(w, r, status, "share_event_new", web.Block(r, "request_form"), p)
}

func (m *Module) addEvent(w http.ResponseWriter, r *http.Request) {
	f, ok := m.site.ParseForm(w, r)
	if !ok {
		return
	}
	pg, ok := m.open(w, r, false)
	if !ok {
		return
	}
	back := web.SafeNext(f.Get("back"))
	if back == "/" {
		back = pg.path()
	}
	req, err := request(f, pg)
	if err == nil {
		if pg.viewer != nil {
			_, err = m.guests.Join(r.Context(), pg.viewer.User.ID, req)
		} else {
			var e domain.Event
			if e, err = m.guests.Leave(r.Context(), req); err == nil {
				err = m.remember(w, r, e.ID)
			}
		}
	}
	if err != nil {
		m.site.Retry(w, r, err, f, func(status int) { m.renderRequest(w, r, pg, status, f, back) })
		return
	}
	text := "Added. The answer will show up here."
	if pg.viewer != nil {
		text = "Added to both calendars. You will be told about the answer."
	} else if req.Email != "" && m.site.Config().SMTP.Enabled() {
		text = "Added. The answer will show up here and in your email."
	}
	m.site.Flash(w, r, "ok", text)
	m.site.Finish(w, r, back)
}

func request(f *web.Form, pg page) (service.Request, error) {
	var v domain.ValidationError
	at := func(clock, field string) time.Time {
		t, err := time.ParseInLocation(localLayout, f.Get("date")+"T"+f.Get(clock), pg.loc)
		if err != nil {
			v.Add(field, "must be a date and a time")
		}
		return t
	}
	from, until := pg.period.Range(pg.loc)
	req := service.Request{
		Share: pg.share, Title: f.Get("title"), Start: at("start_time", "start"), End: at("end_time", "end"), TZ: pg.loc.String(),
		Name: f.Get("name"), Email: f.Get("email"), Note: f.Get("note"), From: from, Until: until,
	}
	if req.End.Before(req.Start) {
		req.End = req.End.AddDate(0, 0, 1)
	}
	return req, v.Err()
}

type ownView struct {
	ownEvent
	Note     string
	Withdraw string
	Back     string
}

func (m *Module) loadOwn(w http.ResponseWriter, r *http.Request) (page, ownEvent, domain.EventRequest, bool) {
	pg, ok := m.open(w, r, false)
	if !ok {
		return pg, ownEvent{}, domain.EventRequest{}, false
	}
	id, err := domain.ParseID(r.PathValue("id"))
	if err != nil || !slices.Contains(m.left(r), id) {
		m.site.Fail(w, r, domain.ErrNotFound)
		return pg, ownEvent{}, domain.EventRequest{}, false
	}
	events, reqs, err := m.guests.Left(r.Context(), pg.share, []domain.ID{id})
	if err == nil && len(events) == 0 {
		err = domain.ErrNotFound
	}
	if err != nil {
		m.site.Fail(w, r, err)
		return pg, ownEvent{}, domain.EventRequest{}, false
	}
	req := reqs[id]
	return pg, ownEvent{Event: events[0], Status: req.Status, When: when(events[0], pg)}, req, true
}

func (m *Module) showOwn(w http.ResponseWriter, r *http.Request) {
	pg, own, req, ok := m.loadOwn(w, r)
	if !ok {
		return
	}
	ov := ownView{ownEvent: own, Note: req.Note, Back: pg.path()}
	if own.Event.DeletedAt == nil {
		ov.Withdraw = pg.path() + "/events/" + own.Event.ID.String() + "/withdraw"
	}
	p := &web.Page{Title: own.Event.Title, Data: ov}
	m.site.RenderBlock(w, r, http.StatusOK, "share_event", web.Block(r, "own_card"), p)
}

func (m *Module) withdraw(w http.ResponseWriter, r *http.Request) {
	pg, own, _, ok := m.loadOwn(w, r)
	if !ok {
		return
	}
	if err := m.guests.Withdraw(r.Context(), pg.share, own.Event.ID); err != nil {
		m.site.Fail(w, r, err)
		return
	}
	m.site.Flash(w, r, "ok", "Event removed.")
	m.site.Finish(w, r, pg.path())
}

func (m *Module) addFriend(w http.ResponseWriter, r *http.Request) {
	pg, ok := m.open(w, r, false)
	if !ok {
		return
	}
	if err := m.friends.InviteOwner(r.Context(), pg.viewer.User.ID, pg.share); err != nil {
		msg := web.ErrorText(err)
		if msg == "" {
			m.site.Fail(w, r, err)
			return
		}
		m.site.Flash(w, r, "error", msg)
	} else {
		m.site.Flash(w, r, "ok", "Invite sent. You will see each other's calendars once it is accepted.")
	}
	m.site.Finish(w, r, pg.path())
}
