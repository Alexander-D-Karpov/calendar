package shares

import (
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Alexander-D-Karpov/calendar/internal/domain"
	"github.com/Alexander-D-Karpov/calendar/internal/httpx"
	"github.com/Alexander-D-Karpov/calendar/internal/ical"
	"github.com/Alexander-D-Karpov/calendar/internal/realtime"
	"github.com/Alexander-D-Karpov/calendar/internal/transfer"
	"github.com/Alexander-D-Karpov/calendar/internal/view"
	"github.com/Alexander-D-Karpov/calendar/internal/web"
	"github.com/Alexander-D-Karpov/calendar/internal/web/timeline"
)

const viewerSlack = 14 * time.Hour

// page is an opened share link and whoever is looking at it.
type page struct {
	token  string
	share  domain.Share
	owner  domain.User
	period view.Period
	loc    *time.Location
	asked  bool // the visitor chose the timezone
	viewer *web.Viewer
	vp     web.Viewport
}

func (p page) path() string { return "/s/" + p.token }

// guest is a visitor who is not the person behind the link.
func (p page) guest() bool { return p.viewer == nil || p.viewer.User.ID != p.owner.ID }

func (p page) viewerID() domain.ID {
	if p.viewer == nil {
		return domain.NilID
	}
	return p.viewer.User.ID
}

func (p page) clock24() bool {
	if p.viewer != nil {
		return p.viewer.Clock24()
	}
	return p.owner.TimeFormat != domain.TimeFormat12
}

func (p page) takesEvents(now time.Time) bool {
	_, until := p.period.Range(p.loc)
	return p.share.AllowEvents && p.guest() && now.Before(until)
}

type viewTab struct {
	Label   string
	Short   string
	Href    string
	Current bool
}

type param struct{ Name, Value string }

type publicView struct {
	view.Rendered
	Name     string
	Title    string
	Kind     string
	Path     string
	TZ       string
	PickTZ   bool // times are not in the timezone of whoever shares the link
	ViewerTZ bool
	Zone     string
	Keep     []param
	Viewport string
	Phone    bool
	Views    []viewTab
	Strip    []stripDay
	Colors   []string
	Notice   string
	Live     string
	Seq      int64
	OGImage  string
	OGDesc   string

	Guest    bool
	SignedIn bool
	NewHref  string
	Friend   bool
	Compare  bool
	Mine     string // the same period in the visitor's own calendar
	Feed     string // address for a calendar app
	FeedURL  string
	EditHref string
	Own      []ownEvent
}

type stripDay struct {
	Weekday string
	Num     int
	Href    string
	Current bool
	Today   bool
}

func (m *Module) open(w http.ResponseWriter, r *http.Request, count bool) (page, bool) {
	ctx := r.Context()
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	httpx.SetReferrerPolicy(w, "no-referrer")
	p := page{token: r.PathValue("token"), vp: web.ViewportOf(r)}
	var err error
	if p.share, err = m.shares.Open(ctx, p.token, count); err != nil {
		m.site.Fail(w, r, err)
		return p, false
	}
	if p.owner, err = m.site.Auth().User(ctx, p.share.OwnerID); err != nil {
		m.site.Fail(w, r, err)
		return p, false
	}
	if v, err := m.site.Viewer(r); err == nil {
		p.viewer = &v
	}
	p.loc = p.owner.Location()
	if p.share.TZMode == domain.ShareTZViewer {
		if p.viewer != nil {
			p.loc = p.viewer.Loc
		} else if l, ok := web.ZoneOf(r); ok {
			p.loc = l
		}
	}
	if tz := r.FormValue("tz"); domain.ValidTimezone(tz) {
		if l, err := time.LoadLocation(tz); err == nil {
			p.loc, p.asked = l, true
		}
	}
	p.period = sharePeriod(p.share, p.owner)
	return p, true
}

func (m *Module) public(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	// ServeMux cannot tell "/s/{token}.ics" from "/s/{token}": the wildcard
	// swallows the suffix, so the split happens here.
	if name, ok := strings.CutSuffix(token, ".ics"); ok {
		m.feed(w, r, name)
		return
	}
	pg, ok := m.open(w, r, !web.IsFragment(r))
	if !ok {
		return
	}
	ctx, sh, now := r.Context(), pg.share, m.site.Clock().Now()
	cals, err := m.cals.List(ctx, sh.OwnerID)
	if err != nil {
		m.site.Fail(w, r, err)
		return
	}
	res, err := m.src.Load(ctx, timeline.Query{
		Owner:     pg.owner,
		Loc:       pg.loc,
		Period:    pg.period,
		Calendars: cals,
		Selected:  sh.Calendars,
		Todos:     sh.IncludeTodos,
		Sleep:     sh.ShowSleep,
		Public:    true,
		Viewer:    pg.viewerID(),
	})
	if err != nil {
		m.site.Fail(w, r, err)
		return
	}
	own, items, err := m.own(r, pg, res.Items)
	if err != nil {
		m.site.Fail(w, r, err)
		return
	}
	counts := view.Redact(res.Items, sh.Detail)
	items = append(view.Redact(items, sh.Detail), ownItems(own)...)

	q := r.URL.Query()
	keep := url.Values{}
	if pg.asked {
		keep.Set("tz", pg.loc.String())
	}
	shown := pg.period
	if d, ok := view.ParseDate(q.Get("date")); ok && q.Get("view") == string(view.Day) && pg.period.Contains(d) && dayTab(pg.period.Kind) {
		shown = view.NewPeriod(view.Day, d, time.Weekday(pg.owner.WeekStart))
		keep.Set("view", "day")
		keep.Set("date", d.Format(domain.DateLayout))
	}
	opts := view.Options{
		Loc:       pg.loc,
		Now:       now,
		Clock24:   pg.clock24(),
		WeekStart: time.Weekday(pg.owner.WeekStart),
		Sleep:     res.Sleep,
		Width:     float64(pg.vp.W),
		Height:    float64(pg.vp.H),
		Phone:     pg.vp.Phone(),
		Night:     q.Get("night") == "1",
		Chrome:    chromePx,
		Host:      host(sh, pg.period),
	}
	if opts.Phone {
		opts.Chrome = phoneChromePx
	}
	pv := publicView{
		Name:     sh.Name,
		Title:    shown.Title(),
		Kind:     pg.period.Kind.Label(),
		Path:     pg.path(),
		TZ:       pg.loc.String(),
		PickTZ:   pg.asked || pg.loc.String() != pg.owner.Location().String(),
		ViewerTZ: sh.TZMode == domain.ShareTZViewer && pg.viewer == nil && !pg.asked,
		Viewport: pg.vp.String(),
		Phone:    opts.Phone,
		Notice:   res.Notice,
		Live:     pg.path() + "/ws",
		Seq:      res.Seq,
		Guest:    pg.guest(),
		SignedIn: pg.viewer != nil,
		Own:      own,
	}
	if pg.viewer != nil && pg.guest() {
		if err := m.compare(r, pg, &pv, &opts, keep); err != nil {
			m.site.Fail(w, r, err)
			return
		}
	}
	if !pg.guest() {
		pv.EditHref = listPath + "/" + sh.ID.String() + "/edit"
	}
	link := func(change url.Values) string {
		v := url.Values{}
		for k, x := range keep {
			v[k] = x
		}
		for k, x := range change {
			if v.Del(k); x[0] != "" {
				v[k] = x
			}
		}
		if len(v) == 0 {
			return pg.path()
		}
		return pg.path() + "?" + v.Encode()
	}
	day := func(d time.Time) string {
		return link(url.Values{"view": {"day"}, "date": {d.Format(domain.DateLayout)}})
	}
	if dayTab(pg.period.Kind) {
		opts.Link = func(k view.Kind, d time.Time) string {
			if k != view.Day || !pg.period.Contains(d) {
				return ""
			}
			return day(d)
		}
		pv.tabs(pg.period, shown, view.Date(now.In(pg.loc)), link(url.Values{"view": {""}, "date": {""}}), day)
	}
	night := "1"
	if opts.Night {
		night = ""
	}
	opts.NightHref = link(url.Values{"night": {night}})
	if pg.takesEvents(now) {
		opts.NewLink = newLinks(pg, now)
		pv.NewHref = opts.NewLink(firstFree(pg, shown, now))
	}
	pv.Rendered = view.Render(shown, items, opts)
	pv.Colors = view.Colors(items, nil)
	for _, p := range opts.People {
		pv.Colors = append(pv.Colors, p.Color)
	}
	pv.Colors = slices.Compact(slices.Sorted(slices.Values(pv.Colors)))
	for k, vals := range keep {
		if k != "tz" {
			pv.Keep = append(pv.Keep, param{k, vals[0]})
		}
	}
	slices.SortFunc(pv.Keep, func(a, b param) int { return strings.Compare(a.Name, b.Name) })
	if m.og_ != nil {
		pv.OGImage = m.ogURL(token, m.ogVersion(ctx, sh))
		pv.OGDesc = pg.period.Kind.Label() + ", " + pg.period.Title() + ", " + countsOf(counts)
	}
	pv.FeedURL = m.site.Config().App.URL(pg.path() + ".ics")
	if u, err := url.Parse(pv.FeedURL); err == nil {
		u.Scheme = "webcal"
		pv.Feed = u.String()
	}
	wp := &web.Page{Title: sh.Name, Data: pv}
	if pg.viewer != nil {
		wp.User = &pg.viewer.User
	}
	m.site.RenderBlock(w, r, http.StatusOK, "share", web.Block(r, "share_view"), wp)
}

// Heights around the grid of a share page, matching css/pages/share.css.
const (
	chromePx      = 130
	phoneChromePx = 220
)

// host names the shared column. Links are called after their period unless their
// owner thought of something better, and the period is on the page already.
func host(sh domain.Share, p view.Period) string {
	if strings.HasSuffix(sh.Name, p.Title()) {
		return "Shared"
	}
	return sh.Name
}

// dayTab tells which links can be opened one day at a time.
func dayTab(k view.Kind) bool {
	return k == view.Week || k == view.ThreeDay || k == view.Month
}

func (pv *publicView) tabs(whole, shown view.Period, today time.Time, back string, day func(time.Time) string) {
	one := shown.Kind == view.Day
	focus := shown.Anchor
	if !one {
		focus = whole.Start
		if whole.Contains(today) {
			focus = today
		}
	}
	pv.Views = []viewTab{
		{Label: view.Day.Label(), Short: strings.ToUpper(view.Day.Key()), Href: day(focus), Current: one},
		{Label: whole.Kind.Label(), Short: strings.ToUpper(whole.Kind.Key()), Href: back, Current: !one},
	}
	if !one {
		return
	}
	for _, d := range whole.Days() {
		if whole.Kind == view.Month && (d.Before(shown.Anchor.AddDate(0, 0, -3)) || d.After(shown.Anchor.AddDate(0, 0, 3))) {
			continue
		}
		pv.Strip = append(pv.Strip, stripDay{
			Weekday: d.Format("Mon"), Num: d.Day(), Href: day(d), Current: d.Equal(shown.Anchor), Today: d.Equal(today),
		})
	}
}

// compare lays the visitor's own calendar beside the shared one.
func (m *Module) compare(r *http.Request, pg page, pv *publicView, opts *view.Options, keep url.Values) error {
	ctx, me := r.Context(), pg.viewer.User
	if _, err := m.friends.Get(ctx, me.ID, pg.owner.ID); err == nil {
		pv.Friend = true
	} else if !errors.Is(err, domain.ErrNotFound) {
		return err
	}
	pv.Mine = "/cal/week/" + pg.period.Origin().Format(domain.DateLayout) + "?" +
		url.Values{"o": {"1"}, "link": {m.site.Ref(web.OverlayRef, me.ID, pg.share.ID)}}.Encode()
	if !pg.period.Kind.Timed() {
		return nil
	}
	if pv.Compare = r.URL.Query().Get("compare") != "0"; !pv.Compare {
		keep.Set("compare", "0")
		return nil
	}
	cals, err := m.cals.List(ctx, me.ID)
	if err != nil {
		return err
	}
	q := timeline.Query{Owner: me, Loc: pg.loc, Period: pg.period, Calendars: cals, Shared: true}
	for _, c := range cals {
		if !c.Hidden {
			q.Selected = append(q.Selected, c.ID)
		}
	}
	res, err := m.src.Load(ctx, q)
	if err != nil {
		return err
	}
	opts.People = []view.Person{{Name: "You", Color: view.MutedColor, Items: view.Repaint(view.Merge(res.Items), view.MutedColor)}}
	return nil
}

func (m *Module) publicLive(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	sh, err := m.shares.Open(ctx, r.PathValue("token"), false)
	if err != nil {
		m.site.Fail(w, r, err)
		return
	}
	owner, err := m.site.Auth().User(ctx, sh.OwnerID)
	if err != nil {
		m.site.Fail(w, r, err)
		return
	}
	from, to := sharePeriod(sh, owner).Range(owner.Location())
	since, _ := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64)
	m.hub.Serve(w, r, realtime.Stream{
		Kind:   "share",
		Owner:  sh.OwnerID,
		Since:  since,
		Filter: realtime.ShareFilter(sh.ID, sh.Calendars, sh.IncludeTodos, from.Add(-viewerSlack), to.Add(viewerSlack)),
		Replay: m.src.Changes.ChangesSince,
	})
}

func sharePeriod(sh domain.Share, owner domain.User) view.Period {
	k, ok := view.ParseKind(sh.View)
	if !ok {
		k = view.Week
	}
	return view.NewPeriod(k, sh.Period, time.Weekday(owner.WeekStart))
}

// feed serves the share as a subscribable calendar. A busy-detail share must
// not leak titles, so the redaction happens before encoding rather than in the
// view layer that the HTML page uses.
func (m *Module) feed(w http.ResponseWriter, r *http.Request, token string) {
	ctx := r.Context()
	sh, err := m.shares.Open(ctx, token, true)
	if err != nil {
		m.site.Fail(w, r, err)
		return
	}
	owner, err := m.site.Auth().User(ctx, sh.OwnerID)
	if err != nil {
		m.site.Fail(w, r, err)
		return
	}
	p := sharePeriod(sh, owner)
	from, to := p.Range(owner.Location())
	set, err := m.export.Range(ctx, sh.OwnerID, sh.Calendars, from, to, sh.IncludeTodos)
	if err != nil {
		m.site.Fail(w, r, err)
		return
	}
	if sh.Detail == domain.DetailBusy {
		redactSet(&set)
	}
	body, err := ical.Encode(set, sh.Name)
	if err != nil {
		m.site.Fail(w, r, err)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/calendar; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Robots-Tag", "noindex")
	h.Set("Content-Disposition", "inline")
	httpx.SetReferrerPolicy(w, "no-referrer")
	_, _ = w.Write(body)
}

func redactSet(set *transfer.Set) {
	for i := range set.Calendars {
		for j := range set.Calendars[i].Series {
			s := &set.Calendars[i].Series[j]
			blank(&s.Master)
			for k := range s.Overrides {
				blank(&s.Overrides[k])
			}
		}
	}
	set.Lists = nil
}

func blank(e *domain.Event) {
	e.Title, e.Body, e.Location, e.URL = "Busy", "", "", ""
}
