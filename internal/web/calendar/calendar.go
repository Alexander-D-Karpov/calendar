package calendar

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Alexander-D-Karpov/calendar/internal/auth"
	"github.com/Alexander-D-Karpov/calendar/internal/domain"
	"github.com/Alexander-D-Karpov/calendar/internal/realtime"
	"github.com/Alexander-D-Karpov/calendar/internal/service"
	"github.com/Alexander-D-Karpov/calendar/internal/undo"
	"github.com/Alexander-D-Karpov/calendar/internal/view"
	"github.com/Alexander-D-Karpov/calendar/internal/web"
	"github.com/Alexander-D-Karpov/calendar/internal/web/timeline"
)

const (
	minYear             = 1900
	maxYear             = 2200
	maxLiveMs           = 400 * 24 * time.Hour
	defaultEventMinutes = 60
)

type Store interface {
	Restore(ctx context.Context, owner, id domain.ID, entity string) error
}

type Deps struct {
	Site      *web.Server
	Calendars *service.Calendars
	Events    *service.Events
	Source    timeline.Source
	Hub       *realtime.Hub
	Store     Store
	Undo      *undo.Service
	Friends   *service.Friends
	Guests    *service.Guests
	Shares    *service.Shares
	Accounts  Accounts
}

type Module struct {
	site   *web.Server
	cals   *service.Calendars
	events *service.Events
	src    timeline.Source
	hub    *realtime.Hub
	store  Store
	undo   *undo.Service

	friends  *service.Friends
	guests   *service.Guests
	shares   *service.Shares
	accounts Accounts
}

func New(d Deps) *Module {
	return &Module{site: d.Site, cals: d.Calendars, events: d.Events, src: d.Source, hub: d.Hub, store: d.Store, undo: d.Undo,
		friends: d.Friends, guests: d.Guests, shares: d.Shares, accounts: d.Accounts}
}

func (m *Module) Routes(mux *http.ServeMux) {
	h, user := m.site.Handle, m.site.RequireUser
	mux.Handle("GET /{$}", h(m.home, user))
	mux.Handle("GET /ws", h(m.live, user))
	mux.Handle("GET /cal/{view}", h(m.periodToday, user))
	mux.Handle("GET /cal/{view}/{date}", h(m.showPeriod, user))
	mux.Handle("GET /people/{id}/{view}/{date}", h(m.showFriend, user))
	mux.Handle("GET /people/{id}", h(m.friendToday, user))
	mux.Handle("POST /cal/link", h(m.addLink, user))
	mux.Handle("GET /events/clash", h(m.clash, user))
	mux.Handle("POST /events/{id}/answer", h(m.answerEvent, user))
	mux.Handle("GET /events/new", h(m.newEvent, user))
	mux.Handle("POST /events", h(m.createEvent, user))
	mux.Handle("GET /events/{id}", h(m.showEvent, user))
	mux.Handle("GET /events/{id}/edit", h(m.editEvent, user))
	mux.Handle("POST /events/{id}/edit", h(m.updateEvent, user))
	mux.Handle("POST /events/{id}/move", h(m.moveEvent, user))
	mux.Handle("POST /events/{id}/delete", h(m.deleteEvent, user))
	mux.Handle("GET "+calendarsPath, h(m.calendarsPage, user))
	mux.Handle("GET "+calendarsPath+"/new", h(m.newCalendar, user))
	mux.Handle("POST "+calendarsPath, h(m.createCalendar, user))
	mux.Handle("GET "+calendarsPath+"/{id}/edit", h(m.editCalendar, user))
	mux.Handle("POST "+calendarsPath+"/{id}/edit", h(m.updateCalendar, user))
	mux.Handle("POST "+calendarsPath+"/{id}/delete", h(m.deleteCalendar, user))
}

func defaultKind(v web.Viewer) view.Kind {
	if k, ok := view.ParseKind(v.User.DefaultView); ok {
		return k
	}
	return view.Week
}

type filter struct {
	ids    []domain.ID
	set    map[domain.ID]bool
	todos  bool
	query  string
	values url.Values
}

func parseFilter(q url.Values, cals []domain.Calendar) filter {
	f := filter{set: map[domain.ID]bool{}, todos: true, values: url.Values{}}
	if q.Get("f") != "1" && len(q["cal"]) == 0 {
		for _, c := range cals {
			if !c.Hidden {
				f.set[c.ID] = true
				f.ids = append(f.ids, c.ID)
			}
		}
		return f
	}
	known := map[domain.ID]bool{}
	for _, c := range cals {
		known[c.ID] = true
	}
	vals := url.Values{"f": {"1"}}
	for _, raw := range q["cal"] {
		id, err := domain.ParseID(raw)
		if err != nil || !known[id] || f.set[id] {
			continue
		}
		f.set[id] = true
		f.ids = append(f.ids, id)
		vals.Add("cal", id.String())
	}
	f.todos = q.Get("todos") == "1"
	if f.todos {
		vals.Set("todos", "1")
	}
	f.values, f.query = vals, "?"+vals.Encode()
	return f
}

type viewLink struct {
	Label   string
	Short   string
	Href    string
	Key     string
	Current bool
}

type calendarOption struct {
	domain.Calendar
	Selected bool
	Hex      string
	OnlyHref string
	Alone    bool
}

// calendarSource groups calendars by where they come from.
type calendarSource struct {
	Name      string
	Detail    string
	Calendars []calendarOption
	Todos     bool
}

type stripDay struct {
	Weekday string
	Num     int
	Href    string
	Current bool
	Today   bool
}

// banner is the line over somebody else's calendar.
type banner struct {
	Name    string
	Letter  string
	Hex     string
	Text    string
	Compare string
	Back    string
}

type pageView struct {
	view.Rendered
	Title      string
	Short      string
	YearLabel  string
	Kind       view.Kind
	Path       string
	PeriodDate string
	From       string
	To         string
	Viewport   string
	Phone      bool
	Views      []viewLink
	Strip      []stripDay
	PrevHref   string
	NextHref   string
	TodayHref  string
	NewHref    string
	Sources    []calendarSource
	Dots       []string
	ShareHref  string
	ShowTodos  bool
	Colors     []string
	Notice     string
	Live       string
	Seq        int64

	Keep        []param // the rest of the address, for forms that change one part of it
	KeepOverlay []param
	Overlay     bool
	OverlayHref string
	CloseHref   string
	Friends     []personOption
	With        int
	Banner      *banner
}

type param struct{ Name, Value string }

func calPath(k view.Kind, d time.Time, query string) string {
	return "/cal/" + string(k) + "/" + d.Format(domain.DateLayout) + query
}

// newEventLinks makes links to the form for a new event that already has the
// people whose calendars are on screen.
func newEventLinks(with []string) func(time.Time, int, bool) string {
	return func(d time.Time, minute int, allDay bool) string {
		q := url.Values{"date": {d.Format(domain.DateLayout)}}
		if allDay {
			q.Set("all_day", "1")
		} else {
			q.Set("time", fmt.Sprintf("%02d:%02d", minute/60, minute%60))
		}
		if len(with) > 0 {
			q["with"] = with
		}
		return "/events/new?" + q.Encode()
	}
}

func (m *Module) home(w http.ResponseWriter, r *http.Request) {
	v, err := m.site.Viewer(r)
	if err != nil {
		m.site.Fail(w, r, err)
		return
	}
	m.site.Redirect(w, r, calPath(defaultKind(v), v.Today(), ""))
}

func (m *Module) periodToday(w http.ResponseWriter, r *http.Request) {
	k, ok := view.ParseKind(r.PathValue("view"))
	if !ok {
		m.site.Fail(w, r, domain.ErrNotFound)
		return
	}
	v, err := m.site.Viewer(r)
	if err != nil {
		m.site.Fail(w, r, err)
		return
	}
	m.site.Redirect(w, r, calPath(k, v.Today(), ""))
}

func (m *Module) showPeriod(w http.ResponseWriter, r *http.Request) {
	k, ok := view.ParseKind(r.PathValue("view"))
	day, dok := view.ParseDate(r.PathValue("date"))
	if !ok || !dok || day.Year() < minYear || day.Year() > maxYear {
		m.site.Fail(w, r, domain.ErrNotFound)
		return
	}
	v, err := m.site.Viewer(r)
	if err != nil {
		m.site.Fail(w, r, err)
		return
	}
	ctx := r.Context()
	cals, err := m.cals.List(ctx, v.User.ID)
	if err != nil {
		m.site.Fail(w, r, err)
		return
	}
	q := r.URL.Query()
	flt := parseFilter(q, cals)
	ws := time.Weekday(v.User.WeekStart)
	p := view.NewPeriod(k, day, ws)
	vp := web.ViewportOf(r)
	load := reach(p)
	res, err := m.src.Load(ctx, timeline.Query{
		Owner:     v.User,
		Loc:       v.Loc,
		Period:    load,
		Calendars: cals,
		Selected:  flt.ids,
		Todos:     flt.todos,
		Sleep:     true,
		Shared:    true,
	})
	if err != nil {
		m.site.Fail(w, r, err)
		return
	}
	over, err := m.overlay(ctx, r, v, load)
	if err != nil {
		m.site.Fail(w, r, err)
		return
	}
	query := joinQuery(flt.values, over.values)
	opts := m.options(v, p, vp, res.Sleep, query)
	opts.People = over.people
	if over.on {
		opts.Chrome += overlayBarPx
	}
	opts.NewLink = newEventLinks(over.with)
	opts.Night = q.Get("night") == "1"
	opts.NightHref = nightLink(r, opts.Night)
	items := view.Merge(res.Items)
	share := url.Values{"view": {string(k)}, "period": {p.Origin().Format(domain.DateLayout)}}
	for _, id := range flt.ids {
		share.Add("cal", id.String())
	}
	if flt.todos {
		share.Set("todos", "1")
	}
	pv := pageView{
		Rendered:    view.Render(p, items, opts),
		Title:       p.Title(),
		Kind:        k,
		Path:        r.URL.Path,
		PeriodDate:  p.Origin().Format(domain.DateLayout),
		From:        p.Start.Format(domain.DateLayout),
		To:          p.End.AddDate(0, 0, -1).Format(domain.DateLayout),
		Viewport:    vp.String(),
		Phone:       vp.Phone(),
		ShareHref:   "/settings/shares/new?" + share.Encode(),
		ShowTodos:   flt.todos,
		Colors:      view.Colors(append(items, over.items...), cals),
		Notice:      res.Notice,
		Live:        timeline.LiveURL("/ws", load, v.Loc),
		Seq:         res.Seq,
		Keep:        params(flt.values),
		KeepOverlay: params(over.values),
		Overlay:     over.on,
		Friends:     over.friends,
		With:        len(over.people),
		CloseHref:   r.URL.Path + flt.query,
	}
	if len(over.people) > 0 {
		pv.Colors = append(pv.Colors, view.MutedColor)
	}
	for _, f := range over.friends {
		pv.Colors = append(pv.Colors, f.Hex)
	}
	pv.Colors = slices.Compact(slices.Sorted(slices.Values(pv.Colors)))
	kind := k
	if vp.Phone() && k != view.Day {
		kind = view.Day // people side by side need a grid
	}
	pv.OverlayHref = calPath(kind, focusOf(p, v.Today()), joinQuery(flt.values, url.Values{"o": {"1"}}))
	if err := m.sources(ctx, &pv, v.User.ID, cals, flt); err != nil {
		m.site.Fail(w, r, err)
		return
	}
	pv.navigation(p, v.Today(), ws, func(k view.Kind, d time.Time) string { return calPath(k, d, query) })
	pv.NewHref = opts.NewLink(focusOf(p, v.Today()), nextHour(v), false)
	m.site.RenderBlock(w, r, http.StatusOK, "calendar", web.Block(r, "calendar_view"), v.Page("calendar", p.Title(), pv))
}

func (m *Module) live(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	from, ferr := time.Parse(time.RFC3339, q.Get("from"))
	to, terr := time.Parse(time.RFC3339, q.Get("to"))
	if ferr != nil || terr != nil || !to.After(from) || to.Sub(from) > maxLiveMs {
		m.site.Fail(w, r, fmt.Errorf("%w: invalid range", domain.ErrInvalid))
		return
	}
	since, _ := strconv.ParseInt(q.Get("since"), 10, 64)
	m.hub.Serve(w, r, realtime.Stream{
		Kind:   "user",
		Owner:  auth.PrincipalFrom(r.Context()).UserID,
		Since:  since,
		Filter: realtime.RangeFilter(from, to),
		Replay: m.src.Changes.ChangesSince,
	})
}

func (pv *pageView) navigation(p view.Period, today time.Time, ws time.Weekday, link func(view.Kind, time.Time) string) {
	focus := focusOf(p, today)
	pv.Short, pv.YearLabel = p.Short()
	for _, kind := range view.Kinds {
		pv.Views = append(pv.Views, viewLink{
			Label: kind.Label(), Short: strings.ToUpper(kind.Key()), Key: kind.Key(), Href: link(kind, focus), Current: kind == p.Kind,
		})
	}
	pv.PrevHref = link(p.Kind, p.Shift(-1))
	pv.NextHref = link(p.Kind, p.Shift(1))
	pv.TodayHref = link(p.Kind, today)
	if p.Kind == view.Day {
		for _, d := range view.NewPeriod(view.Week, p.Anchor, ws).Days() {
			pv.Strip = append(pv.Strip, stripDay{
				Weekday: d.Format("Mon"), Num: d.Day(), Href: link(view.Day, d), Current: d.Equal(p.Anchor), Today: d.Equal(today),
			})
		}
	}
}

func focusOf(p view.Period, today time.Time) time.Time {
	if p.Contains(today) {
		return today
	}
	return p.Anchor
}

// nextHour is where a new event starts when nobody pointed at a time.
func nextHour(v web.Viewer) int {
	return min(23, v.Now.In(v.Loc).Hour()+1) * 60
}
