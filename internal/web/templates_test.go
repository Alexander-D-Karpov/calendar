package web

import (
	"bytes"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Alexander-D-Karpov/calendar/internal/domain"
	"github.com/Alexander-D-Karpov/calendar/internal/view"
	webfs "github.com/Alexander-D-Karpov/calendar/web"
)

func renderPage(t *testing.T, name, block string, p *Page) string {
	t.Helper()
	var buf bytes.Buffer
	r := testRenderer(t)
	var err error
	if block == "" {
		err = r.Execute(&buf, name, p)
	} else {
		err = r.ExecuteBlock(&buf, name, block, p)
	}
	if err != nil {
		t.Fatalf("%s %s: %v", name, block, err)
	}
	if out := buf.String(); strings.Contains(out, "style=") {
		t.Errorf("%s %s: inline style", name, block)
	}
	return buf.String()
}

func want(t *testing.T, name, out string, parts ...string) {
	t.Helper()
	for _, s := range parts {
		if !strings.Contains(out, s) {
			t.Errorf("%s: missing %q", name, s)
		}
	}
}

func TestOverlayRenders(t *testing.T) {
	start := time.Date(2026, 9, 10, 9, 0, 0, 0, time.UTC)
	items := []view.Item{
		{ID: "a", Title: "Standup", Color: "3b6ea5", Start: start, End: start.Add(time.Hour), People: "Anya"},
		{ID: "m", Title: "Pill", Color: "3b6ea5", Moment: true, Start: start, End: start},
		{ID: "q", Title: "Call", Color: "3b6ea5", Pending: true, From: "Igor", Start: start.Add(3 * time.Hour), End: start.Add(5 * time.Hour)},
	}
	friend := view.Person{Name: "Anya", Color: "8f7bea", Href: "/people/x", Items: []view.Item{{Title: "Busy", Color: "8f7bea", Static: true, Start: start, End: start.Add(time.Hour)}}}
	for _, phone := range []bool{false, true} {
		o := view.Options{Loc: time.UTC, Now: start, Clock24: true, Width: 1440, Height: 900, Phone: phone, People: []view.Person{friend}, NightHref: "?night=1"}
		if phone {
			o.Width = 390
		}
		for _, k := range view.Kinds {
			p := samplePage(true)
			p.Data = map[string]any{"Phone": phone, "Overlay": true, "Friends": []map[string]any{{"ID": "x", "Name": "Anya", "Hex": "8f7bea", "Selected": true}}}
			data := p.Data.(map[string]any)
			r := view.Render(view.NewPeriod(k, start, time.Monday), items, o)
			data["Grid"], data["List"], data["Month"], data["Year"], data["Agenda"] = r.Grid, r.List, r.Month, r.Year, r.Agenda
			out := renderPage(t, "calendar", "", p)
			want(t, string(k), out, `name="with" value="x"`, "Anya")
			if k == view.Day {
				want(t, "day", out, "<b>You</b>", `class="point`, "ev-ask", "00:00–07:00")
			}
			if k == view.Week && !phone {
				want(t, "week", out, `class="rail`, `class="busy`)
			}
		}
	}
}

func TestEventCardRenders(t *testing.T) {
	e := domain.Event{ID: domain.NewID(), Title: "Lunch"}
	p := samplePage(true)
	p.Data = map[string]any{"Event": e, "From": "Sasha", "Answer": domain.AnswerWait, "Hex": "3b6ea5",
		"Guests": []map[string]string{{"Name": "Dima", "Status": domain.AnswerYes, "Label": "Accepted"}}}
	want(t, "invited", renderPage(t, "event", "event_card", p), "From Sasha", `value="yes"`, `value="no"`, "Dima", "Accepted")

	p.Data = map[string]any{"Event": e, "Calendar": domain.Calendar{Name: "Work"}, "Answer": domain.AnswerWait, "Editable": true,
		"Request": &domain.EventRequest{Name: "Igor", Email: "igor@example.com", Note: "<b>hi</b>"}}
	out := renderPage(t, "event", "event_card", p)
	want(t, "request", out, "Igor", "mailto:igor@example.com", "&lt;b&gt;hi")

	p.Data = map[string]any{"Lines": []string{"Anya is busy 10:00–16:00"}}
	want(t, "clash", renderPage(t, "event_edit", "event_clash", p), "Anya is busy")
}

func TestPeoplePagesRender(t *testing.T) {
	levels := []Option{{Value: "none", Label: "Nothing"}, {Value: "busy", Label: "Busy only"}, {Value: "titles", Label: "Titles"}, {Value: "full", Label: "Everything"}}
	row := map[string]any{"ID": "x", "Name": "Anya", "Email": "anya@example.com", "Hex": "8f7bea", "Letter": "A", "Sees": "busy", "Gives": "Titles", "Who": "Dima", "Level": "Titles", "URL": "https://calendar.test/invite/tok"}
	p := samplePage(true)
	p.Nav = "settings/people"
	p.Data = map[string]any{"Friends": []map[string]any{row}, "Incoming": []map[string]any{row}, "Sent": []map[string]any{row}, "Levels": levels, "Colors": []string{"8f7bea"}, "Compare": "/cal/week"}
	want(t, "people", renderPage(t, "settings/people", "", p), "Dima invites you", `data-copy="https://calendar.test/invite/tok"`, `<option value="busy" selected>`, `href="/settings/people" aria-current="page"`)

	p.Form = NewForm(url.Values{"level": {"busy"}})
	p.Data = map[string]any{"Action": "/settings/people/invite", "Levels": levels, "Calendars": []map[string]any{{"ID": "c", "Name": "Work", "Checked": true}}}
	want(t, "invite form", renderPage(t, "settings/person_edit", "person_form", p), `name="email"`, `name="cal" value="c" checked`, `value="busy" checked`)

	guest := samplePage(false)
	guest.Path = "/invite/tok"
	guest.Data = map[string]any{"Who": "Sasha", "Level": "titles", "Gives": true, "Levels": levels}
	out := renderPage(t, "invite", "", guest)
	want(t, "invite guest", out, "Sasha shares a calendar", "/login?next=%2finvite%2ftok")
	if strings.Contains(out, `name="answer"`) {
		t.Error("a visitor without an account cannot answer an invite")
	}
	member := samplePage(true)
	member.Data = guest.Data
	want(t, "invite user", renderPage(t, "invite", "", member), `name="answer" value="yes"`)
}

func TestSharePartsRender(t *testing.T) {
	for _, signed := range []bool{false, true} {
		p := samplePage(signed)
		p.Form = NewForm(url.Values{"date": {"2026-09-10"}})
		p.Data = map[string]any{"Action": "/s/tok/events", "Back": "/s/tok", "TZ": "Europe/Moscow", "SignedIn": signed}
		out := renderPage(t, "share_event_new", "request_form", p)
		if got := strings.Contains(out, `name="email"`); got == signed {
			t.Errorf("signed in %v: email field %v", signed, got)
		}
	}
	p := samplePage(false)
	p.Data = map[string]any{"Event": domain.Event{Title: "Call"}, "Status": "wait", "Label": "Waiting for an answer", "Withdraw": "/s/tok/events/x/withdraw"}
	want(t, "own", renderPage(t, "share_event", "own_card", p), "Waiting for an answer", `action="/s/tok/events/x/withdraw"`)
}

func TestSuggestionsRender(t *testing.T) {
	p := samplePage(true)
	p.Data = map[string]any{"Raw": "a&b", "Rows": []map[string]any{{"Title": "Standup", "Href": "/events/x", "When": "today", "Kind": "event"}}}
	want(t, "suggest", renderPage(t, "search", "search_suggest", p), "Standup", "data-dialog", "/search?q=a%26b")
}

// Every page has to parse, whether or not a test above fills it in.
func TestSettingsMenuPagesExist(t *testing.T) {
	r := testRenderer(t)
	p := samplePage(true)
	p.GoogleSync = true
	for _, group := range p.SettingsNav() {
		for _, n := range group {
			if name := strings.TrimPrefix(n.Href, "/"); r.pages[name] == nil {
				t.Errorf("menu points at %s, which has no template", n.Href)
			}
		}
	}
}

func TestViewport(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	if v := ViewportOf(r); v.W != 1440 || v.Phone() {
		t.Fatalf("default = %v", v)
	}
	r.Header.Set("User-Agent", "Mozilla/5.0 (iPhone) Mobile/15E148")
	if v := ViewportOf(r); !v.Phone() {
		t.Fatalf("phone = %v", v)
	}
	r.AddCookie(&http.Cookie{Name: "vp", Value: "99999x10"})
	if v := ViewportOf(r); v.W != 5120 || v.H != 400 {
		t.Fatalf("clamped = %v", v)
	}
	if _, ok := ZoneOf(r); ok {
		t.Fatal("no zone was sent")
	}
	r.AddCookie(&http.Cookie{Name: "tz", Value: "Asia%2FYekaterinburg"})
	if loc, ok := ZoneOf(r); !ok || loc.String() != "Asia/Yekaterinburg" {
		t.Fatalf("zone = %v", loc)
	}
	bad := httptest.NewRequest(http.MethodGet, "/", nil)
	bad.AddCookie(&http.Cookie{Name: "tz", Value: "../../etc/passwd"})
	if _, ok := ZoneOf(bad); ok {
		t.Fatal("a zone that does not exist must be ignored")
	}
}

// The stylesheet is built, so a rename in a template can leave a class behind
// without any error. The ones the layout depends on have to be there.
func TestBundleHasLayoutClasses(t *testing.T) {
	css, err := fs.ReadFile(webfs.FS, "static/css/app.css")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []string{".grid-scroll", ".grid-sheet", ".ev-solid", ".ev-tint", ".ev-ask", ".point", ".rail", ".busy", ".month-week", ".week-day", ".anchored"} {
		if !bytes.Contains(css, []byte(c)) {
			t.Errorf("app.css has no %s, run make web", c)
		}
	}
}
