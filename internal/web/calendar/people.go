package calendar

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/Alexander-D-Karpov/calendar/internal/domain"
	"github.com/Alexander-D-Karpov/calendar/internal/service"
	"github.com/Alexander-D-Karpov/calendar/internal/view"
	"github.com/Alexander-D-Karpov/calendar/internal/web"
)

// Heights around the grid, matching css/shell.css.
const (
	toolbarPx     = 49
	footerPx      = 25
	phoneTopPx    = 57
	phoneStripPx  = 57
	phoneTabsPx   = 53
	overlayBarPx  = 45
	friendBarPx   = 53
	weekReachDays = 7
)

// Accounts tells which calendars are synced with Google and under what address.
type Accounts interface {
	GoogleAccount(ctx context.Context, user domain.ID) (domain.GoogleAccount, error)
	Bindings(ctx context.Context, owner domain.ID) ([]domain.SyncBinding, error)
}

func personColor(i int) string {
	return view.PeopleColors[i%len(view.PeopleColors)]
}

// reach is the period to load. A week that does not fit the window runs on into
// the next one, and the window is only compared once the events are known.
func reach(p view.Period) view.Period {
	if p.Kind == view.Week {
		p.End = p.End.AddDate(0, 0, weekReachDays)
	}
	return p
}

func (m *Module) options(v web.Viewer, p view.Period, vp web.Viewport, sleep []domain.SleepWindow, query string) view.Options {
	o := view.Options{
		Loc:       v.Loc,
		Now:       v.Now,
		Clock24:   v.Clock24(),
		WeekStart: time.Weekday(v.User.WeekStart),
		Sleep:     sleep,
		Link:      func(kind view.Kind, d time.Time) string { return calPath(kind, d, query) },
		Width:     float64(vp.W),
		Height:    float64(vp.H),
		Phone:     vp.Phone(),
		Extend:    p.Kind == view.Week,
		Chrome:    toolbarPx + footerPx,
	}
	if o.Phone {
		o.Chrome = phoneTopPx + phoneStripPx + phoneTabsPx
	}
	return o
}

func nightLink(r *http.Request, shown bool) string {
	q := r.URL.Query()
	q.Del("night")
	if !shown {
		q.Set("night", "1")
	}
	if len(q) == 0 {
		return r.URL.Path
	}
	return r.URL.Path + "?" + q.Encode()
}

func joinQuery(parts ...url.Values) string {
	all := url.Values{}
	for _, p := range parts {
		for k, v := range p {
			all[k] = append(all[k], v...)
		}
	}
	if len(all) == 0 {
		return ""
	}
	return "?" + all.Encode()
}

func params(v url.Values) []param {
	var out []param
	for k, vals := range v {
		for _, x := range vals {
			out = append(out, param{k, x})
		}
	}
	slices.SortFunc(out, func(a, b param) int { return strings.Compare(a.Name+a.Value, b.Name+b.Value) })
	return out
}

// overlaid is whose calendars lie over the viewer's own.
type overlaid struct {
	on      bool
	values  url.Values
	friends []personOption
	people  []view.Person
	items   []view.Item
	with    []string // friends that can be put on an event
}

func (m *Module) overlay(ctx context.Context, r *http.Request, v web.Viewer, p view.Period) (overlaid, error) {
	q := r.URL.Query()
	o := overlaid{values: url.Values{}, on: q.Get("o") == "1"}
	if !o.on {
		return o, nil
	}
	o.values.Set("o", "1")
	list, err := m.friends.List(ctx, v.User.ID)
	if err != nil {
		return o, err
	}
	for i, f := range list {
		opt := personOption{ID: f.ID.String(), Name: f.Name, Hex: personColor(i)}
		opt.Selected = slices.Contains(q["with"], opt.ID) && len(o.people) < view.MaxPeople
		o.friends = append(o.friends, opt)
		if !opt.Selected {
			continue
		}
		o.values.Add("with", opt.ID)
		o.with = append(o.with, opt.ID)
		if !p.Kind.Timed() {
			continue
		}
		items, err := m.src.Friend(ctx, v.User.ID, f, p, v.Loc)
		if err != nil {
			return o, err
		}
		o.add(f.Name, opt.Hex, "/people/"+opt.ID+"/day/"+p.Anchor.Format(domain.DateLayout), items)
	}
	for _, ref := range q["link"] {
		id, ok := m.site.OpenRef(web.OverlayRef, v.User.ID, ref)
		if !ok || len(o.people) >= view.MaxPeople {
			continue
		}
		sh, err := m.shares.ByID(ctx, id)
		if errors.Is(err, domain.ErrNotFound) {
			continue
		}
		if err != nil {
			return o, err
		}
		opt := personOption{ID: ref, Name: sh.Name, Hex: personColor(len(list) + len(o.people)), Selected: true, Link: true}
		o.friends = append(o.friends, opt)
		o.values.Add("link", ref)
		if !p.Kind.Timed() {
			continue
		}
		items, err := m.linkItems(ctx, v.User.ID, sh, p, v.Loc)
		if err != nil {
			return o, err
		}
		o.add(sh.Name, opt.Hex, "", items)
	}
	return o, nil
}

func (o *overlaid) add(name, hex, href string, items []view.Item) {
	items = view.Repaint(items, hex)
	o.people = append(o.people, view.Person{Name: name, Color: hex, Href: href, Items: items})
	o.items = append(o.items, items...)
}

// linkItems cuts a share link down to the period it was made for.
func (m *Module) linkItems(ctx context.Context, viewer domain.ID, sh domain.Share, p view.Period, loc *time.Location) ([]view.Item, error) {
	owner, err := m.site.Auth().User(ctx, sh.OwnerID)
	if err != nil {
		return nil, err
	}
	k, ok := view.ParseKind(sh.View)
	if !ok {
		k = view.Week
	}
	own := view.NewPeriod(k, sh.Period, time.Weekday(owner.WeekStart))
	if own.Start.After(p.Start) {
		p.Start = own.Start
	}
	if own.End.Before(p.End) {
		p.End = own.End
	}
	if !p.End.After(p.Start) {
		return nil, nil
	}
	return m.src.Link(ctx, viewer, sh, p, loc)
}

// addLink lays the calendar behind a pasted share link over the viewer's own.
func (m *Module) addLink(w http.ResponseWriter, r *http.Request) {
	v, err := m.site.Viewer(r)
	if err != nil {
		m.site.Fail(w, r, err)
		return
	}
	f, ok := m.site.ParseForm(w, r)
	if !ok {
		return
	}
	back := m.site.BackTo(r, f.Get("back"))
	token := strings.TrimSpace(f.Get("link"))
	if i := strings.LastIndex(token, "/s/"); i >= 0 {
		token = token[i+len("/s/"):]
	}
	token, _, _ = strings.Cut(token, "?")
	sh, err := m.shares.Open(r.Context(), strings.TrimSuffix(strings.Trim(token, "/"), ".ics"), true)
	if err != nil {
		if !errors.Is(err, domain.ErrNotFound) {
			m.site.Fail(w, r, err)
			return
		}
		m.site.Flash(w, r, "error", "This is not a working share link.")
		m.site.Redirect(w, r, back)
		return
	}
	u, err := url.Parse(back)
	if err != nil {
		u = &url.URL{Path: "/"}
	}
	q := u.Query()
	q.Set("o", "1")
	ref := m.site.Ref(web.OverlayRef, v.User.ID, sh.ID)
	if !slices.Contains(q["link"], ref) {
		q.Add("link", ref)
	}
	u.RawQuery = q.Encode()
	m.site.Redirect(w, r, u.String())
}

func (m *Module) friendToday(w http.ResponseWriter, r *http.Request) {
	v, err := m.site.Viewer(r)
	if err != nil {
		m.site.Fail(w, r, err)
		return
	}
	k := view.Week
	if d := defaultKind(v); d.Timed() {
		k = d
	}
	m.site.Redirect(w, r, "/people/"+url.PathEscape(r.PathValue("id"))+"/"+string(k)+"/"+v.Today().Format(domain.DateLayout))
}

// showFriend is one friend's calendar on its own.
func (m *Module) showFriend(w http.ResponseWriter, r *http.Request) {
	k, ok := view.ParseKind(r.PathValue("view"))
	day, dok := view.ParseDate(r.PathValue("date"))
	id, err := domain.ParseID(r.PathValue("id"))
	if !ok || !dok || err != nil || day.Year() < minYear || day.Year() > maxYear {
		m.site.Fail(w, r, domain.ErrNotFound)
		return
	}
	v, err := m.site.Viewer(r)
	if err != nil {
		m.site.Fail(w, r, err)
		return
	}
	ctx := r.Context()
	list, err := m.friends.List(ctx, v.User.ID)
	if err != nil {
		m.site.Fail(w, r, err)
		return
	}
	at := slices.IndexFunc(list, func(f domain.Friend) bool { return f.ID == id })
	if at < 0 {
		m.site.Fail(w, r, domain.ErrNotFound)
		return
	}
	f, hex := list[at], personColor(at)
	ws := time.Weekday(v.User.WeekStart)
	p := view.NewPeriod(k, day, ws)
	load := reach(p)
	items, err := m.src.Friend(ctx, v.User.ID, f, load, v.Loc)
	if err != nil {
		m.site.Fail(w, r, err)
		return
	}
	items = view.Repaint(items, hex)
	seq, err := m.src.Changes.LatestSeq(ctx, v.User.ID)
	if err != nil {
		m.site.Fail(w, r, err)
		return
	}
	vp := web.ViewportOf(r)
	link := func(k view.Kind, d time.Time) string {
		return "/people/" + id.String() + "/" + string(k) + "/" + d.Format(domain.DateLayout)
	}
	opts := m.options(v, p, vp, nil, "")
	opts.Chrome += friendBarPx
	opts.Link = link
	opts.NewLink = newEventLinks([]string{id.String()})
	opts.Night = r.URL.Query().Get("night") == "1"
	opts.NightHref = nightLink(r, opts.Night)
	focus := focusOf(p, v.Today())
	compare := view.Week
	if k == view.Day || vp.Phone() {
		compare = view.Day
	}
	pv := pageView{
		Rendered:   view.Render(p, items, opts),
		Title:      p.Title(),
		Kind:       k,
		Path:       r.URL.Path,
		PeriodDate: p.Origin().Format(domain.DateLayout),
		Viewport:   vp.String(),
		Phone:      vp.Phone(),
		Colors:     []string{hex},
		Seq:        seq,
		Banner: &banner{
			Name: f.Name, Letter: firstLetter(f.Name), Hex: hex, Text: seesText(f.Shows),
			Compare: calPath(compare, focus, "?"+url.Values{"o": {"1"}, "with": {id.String()}}.Encode()),
			Back:    calPath(k, focus, ""),
		},
	}
	pv.navigation(p, v.Today(), ws, link)
	pv.NewHref = opts.NewLink(focus, nextHour(v), false)
	m.site.RenderBlock(w, r, http.StatusOK, "calendar", web.Block(r, "calendar_view"), v.Page("calendar", f.Name, pv))
}

func seesText(detail string) string {
	switch detail {
	case domain.DetailNone:
		return "Shows you nothing for now."
	case domain.DetailBusy:
		return "You see only when this person is busy."
	case domain.DetailTitles:
		return "You see event titles."
	}
	return "You see full details."
}

func firstLetter(s string) string {
	for _, r := range s {
		return strings.ToUpper(string(r))
	}
	return "?"
}

// source is where a group of calendars comes from.
type source struct {
	name, detail, href string
	cals               []domain.Calendar
}

func (m *Module) bySource(ctx context.Context, user domain.ID, cals []domain.Calendar) ([]source, error) {
	own := source{name: m.site.Config().App.Name, detail: "Kept here"}
	google := source{name: "Google", href: "/settings/google"}
	subs := source{name: "Subscriptions", detail: "Read-only", href: "/settings/subscriptions"}
	synced := map[domain.ID]bool{}
	a, err := m.accounts.GoogleAccount(ctx, user)
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return nil, err
	}
	if err == nil {
		google.detail = a.Email
		list, err := m.accounts.Bindings(ctx, user)
		if err != nil {
			return nil, err
		}
		for _, b := range list {
			if b.CalendarID != nil {
				synced[*b.CalendarID] = true
			}
		}
	}
	for _, c := range cals {
		switch {
		case synced[c.ID]:
			google.cals = append(google.cals, c)
		case c.Kind == domain.CalendarSubscription:
			subs.cals = append(subs.cals, c)
		default:
			own.cals = append(own.cals, c)
		}
	}
	out := []source{own}
	for _, s := range []source{google, subs} {
		if len(s.cals) > 0 {
			out = append(out, s)
		}
	}
	return out, nil
}

// sources fills the calendar menu.
func (m *Module) sources(ctx context.Context, pv *pageView, user domain.ID, cals []domain.Calendar, flt filter) error {
	groups, err := m.bySource(ctx, user, cals)
	if err != nil {
		return err
	}
	over := overlayOnly(pv.KeepOverlay)
	for i, g := range groups {
		cs := calendarSource{Name: g.name, Detail: g.detail, Todos: i == 0}
		for _, c := range g.cals {
			o := calendarOption{Calendar: c, Selected: flt.set[c.ID], Hex: view.Hex(c.Color)}
			o.Alone = o.Selected && len(flt.ids) == 1 && !flt.todos
			o.OnlyHref = pv.Path + joinQuery(over)
			if !o.Alone {
				o.OnlyHref = pv.Path + joinQuery(url.Values{"f": {"1"}, "cal": {c.ID.String()}}, over)
			}
			if o.Selected && !slices.Contains(pv.Dots, o.Hex) && len(pv.Dots) < 7 {
				pv.Dots = append(pv.Dots, o.Hex)
			}
			cs.Calendars = append(cs.Calendars, o)
		}
		pv.Sources = append(pv.Sources, cs)
	}
	return nil
}

func overlayOnly(ps []param) url.Values {
	v := url.Values{}
	for _, p := range ps {
		v.Add(p.Name, p.Value)
	}
	return v
}

func (ev *eventView) addParty(p service.Party) {
	for _, g := range p.Guests {
		ev.Guests = append(ev.Guests, guestRow{Name: g.Name, Status: g.Status})
	}
	ev.Shared = len(p.Guests) > 0
	if p.Request != nil {
		ev.Request = p.Request
		if p.Request.Status == domain.AnswerWait {
			ev.Answer = domain.AnswerWait
		}
	}
}

// showInvite is the card of an event somebody else made.
func (m *Module) showInvite(w http.ResponseWriter, r *http.Request, v web.Viewer, e domain.Event, inst string) {
	ctx := r.Context()
	party, err := m.guests.Party(ctx, e)
	if err != nil {
		m.site.Fail(w, r, err)
		return
	}
	cals, err := m.cals.List(ctx, v.User.ID)
	if err != nil {
		m.site.Fail(w, r, err)
		return
	}
	ev := eventView{
		Event: e, When: whenLabel(e, v), RuleText: e.RRule, Instance: inst,
		From: party.Owner, Back: m.backLink(r, v, e), Answer: party.Answer(v.User.ID),
	}
	if c := defaultCalendar(cals); c != nil {
		ev.Hex = view.Hex(c.Color)
		ev.Colors = []string{ev.Hex}
	}
	for _, g := range party.Guests {
		if g.UserID != v.User.ID {
			ev.Guests = append(ev.Guests, guestRow{Name: g.Name, Status: g.Status})
		}
	}
	title := e.Title
	if title == "" {
		title = "(no title)"
	}
	m.site.RenderBlock(w, r, http.StatusOK, "event", web.Block(r, "event_card"), v.Page("calendar", title, ev))
}

func (m *Module) answerEvent(w http.ResponseWriter, r *http.Request) {
	id, err := domain.ParseID(r.PathValue("id"))
	if err != nil {
		m.site.Fail(w, r, domain.ErrNotFound)
		return
	}
	v, err := m.site.Viewer(r)
	if err != nil {
		m.site.Fail(w, r, err)
		return
	}
	f, ok := m.site.ParseForm(w, r)
	if !ok {
		return
	}
	answer := f.Get("answer")
	if err := m.guests.Answer(r.Context(), v.User.ID, id, answer); err != nil {
		m.site.Fail(w, r, err)
		return
	}
	text := "Accepted."
	if answer == domain.AnswerNo {
		text = "Declined. The event is off your calendar."
	}
	m.site.Flash(w, r, "ok", text)
	m.site.Finish(w, r, m.site.BackTo(r, f.Get("back")))
}

// twins finds the same event in other calendars of the viewer, which the grid
// draws as one.
func (m *Module) twins(r *http.Request, v web.Viewer, e domain.Event, cal domain.Calendar) []string {
	if e.AllDay || e.Title == "" || !e.End.After(e.Start) {
		return nil
	}
	occs, err := m.events.List(r.Context(), v.User.ID, service.EventQuery{
		From: e.Start.Format(time.RFC3339), To: e.End.Format(time.RFC3339), Expand: true,
	})
	if err != nil {
		return nil
	}
	cals, err := m.cals.List(r.Context(), v.User.ID)
	if err != nil {
		return nil
	}
	names := map[domain.ID]string{}
	for _, c := range cals {
		names[c.ID] = c.Name
	}
	var out []string
	for _, o := range occs {
		x := o.Event
		if x.CalendarID != cal.ID && x.Title == e.Title && x.Start.Equal(e.Start) && x.End.Equal(e.End) && !slices.Contains(out, names[x.CalendarID]) {
			out = append(out, names[x.CalendarID])
		}
	}
	return out
}

type clashView struct {
	Lines []string
}

// clash tells who of the people on a form is busy at the time it has.
func (m *Module) clash(w http.ResponseWriter, r *http.Request) {
	v, err := m.site.Viewer(r)
	if err != nil {
		m.site.Fail(w, r, err)
		return
	}
	q := r.URL.Query()
	cv := clashView{}
	defer func() {
		m.site.RenderBlock(w, r, http.StatusOK, "event_edit", "event_clash", v.Page("calendar", "", cv))
	}()
	loc := v.Loc
	if tz := q.Get("timezone"); domain.ValidTimezone(tz) {
		if l, err := time.LoadLocation(tz); err == nil {
			loc = l
		}
	}
	endDate := q.Get("end_date")
	if endDate < q.Get("start_date") {
		endDate = q.Get("start_date")
	}
	start, serr := time.ParseInLocation("2006-01-02T15:04", q.Get("start_date")+"T"+q.Get("start_time"), loc)
	end, eerr := time.ParseInLocation("2006-01-02T15:04", endDate+"T"+q.Get("end_time"), loc)
	if serr != nil || eerr != nil || q.Get("all_day") == "1" || len(q["with"]) == 0 {
		return
	}
	if end.Before(start) {
		end = end.AddDate(0, 0, 1)
	}
	if end.Sub(start) > maxLiveMs {
		return
	}
	list, err := m.friends.List(r.Context(), v.User.ID)
	if err != nil {
		return
	}
	p := view.Period{Kind: view.Day, Start: view.Date(start.In(v.Loc)), End: view.Date(end.In(v.Loc)).AddDate(0, 0, 1)}
	p.Anchor = p.Start
	own := q.Get("event")
	for _, f := range list {
		if !slices.Contains(q["with"], f.ID.String()) {
			continue
		}
		items, err := m.src.Friend(r.Context(), v.User.ID, f, p, v.Loc)
		if err != nil {
			continue
		}
		var spans []string
		for _, it := range items {
			if it.AllDay || it.Moment || it.Free || it.ID == own || !it.Start.Before(end) || !it.End.After(start) {
				continue
			}
			spans = append(spans, view.Clock(it.Start.In(v.Loc), v.Clock24())+"–"+view.Clock(it.End.In(v.Loc), v.Clock24()))
		}
		if len(spans) > 0 {
			cv.Lines = append(cv.Lines, f.Name+" is busy "+strings.Join(spans, ", "))
		}
	}
}
