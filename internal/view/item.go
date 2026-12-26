package view

import (
	"net/url"
	"strconv"
	"time"

	"github.com/Alexander-D-Karpov/calendar/internal/domain"
)

type Item struct {
	ID           string
	Instance     string
	Title        string
	Location     string
	Excerpt      string
	Color        string
	CalendarName string
	AllDay       bool
	Tentative    bool
	Private      bool
	Todo         bool
	Done         bool
	Static       bool
	ReadOnly     bool
	Recurring    bool
	Moment       bool // no duration: a point in time, not a span
	Free         bool // does not take the person's time
	Muted        bool
	Pending      bool   // waits for the viewer's answer
	From         string // who made it, when that is not the viewer
	People       string // who else is in it
	Link         string // where it opens, when not on the owner's own page
	Also         []Swatch
	ChecksDone   int
	ChecksTotal  int
	Start        time.Time
	End          time.Time
}

// Swatch is one more calendar the same event is in.
type Swatch struct {
	Color string
	Name  string
}

// Folk is the line under the title that says who the event is shared with.
func (i Item) Folk() string {
	if i.From != "" {
		return "from " + i.From
	}
	return i.People
}

// Tone is the class that picks the colours: repeating events are tinted, a
// one-off is solid, and an event without an answer is only an outline.
func (i Item) Tone() string {
	switch {
	case i.Pending:
		return "ev-ask"
	case i.Muted:
		return "ev-mute"
	case i.Moment:
		return "ev-moment"
	case i.Recurring || i.Long() || i.Todo:
		return "ev-tint"
	}
	return "ev-solid"
}

func (i Item) Href() string {
	switch {
	case i.Link != "":
		return i.Link
	case i.Static:
		return ""
	case i.Todo:
		return "/todos/" + i.ID
	}
	h := "/events/" + i.ID
	if i.Instance != "" {
		h += "?instance=" + url.QueryEscape(i.Instance)
	}
	return h
}

func (i Item) ToggleHref() string {
	if i.Static {
		return ""
	}
	return "/todos/" + i.ID + "/toggle"
}

// MoveHref is the endpoint that drops the item at a new time. Empty when the
// item cannot be dragged: read-only share views and todos, which carry their
// due time rather than a span.
func (i Item) MoveHref() string {
	if i.Static || i.ReadOnly {
		return ""
	}
	if i.Todo {
		return "/todos/" + i.ID + "/move-time"
	}
	return "/events/" + i.ID + "/move"
}

func (i Item) Progress() string {
	if i.ChecksTotal == 0 {
		return ""
	}
	return strconv.Itoa(i.ChecksDone) + "/" + strconv.Itoa(i.ChecksTotal)
}

func (i Item) DisplayTitle() string {
	if i.Title == "" {
		return "(no title)"
	}
	return i.Title
}

func (i Item) Long() bool {
	return i.AllDay || i.End.Sub(i.Start) >= 24*time.Hour
}

func (i Item) dates(loc *time.Location) (time.Time, time.Time) {
	var first, last time.Time
	if i.AllDay {
		first, last = Date(i.Start), Date(i.End).AddDate(0, 0, -1)
	} else {
		s, e := i.Start.In(loc), i.End.In(loc)
		if e.After(s) {
			e = e.Add(-time.Nanosecond)
		}
		first, last = Date(s), Date(e)
	}
	if last.Before(first) {
		last = first
	}
	return first, last
}

type Options struct {
	Loc       *time.Location
	Now       time.Time
	Clock24   bool
	WeekStart time.Weekday
	Sleep     []domain.SleepWindow
	Link      func(Kind, time.Time) string
	NewLink   func(day time.Time, minute int, allDay bool) string

	// Width and Height are the browser window in CSS pixels, as far as the
	// server knows. Zero keeps the fixed lanes the preview image is drawn with.
	Width, Height float64
	Phone         bool
	Night         bool // show the hours before waking up as well
	NightHref     string
	Extend        bool     // a week that does not fit runs on into the next one
	Chrome        float64  // height the page takes around the grid
	People        []Person // whose time is shown beside the viewer's
	// Host is the calendar's own name when it is not the viewer's, as on a share
	// link. Its events then keep their colours and the people step back.
	Host string
}

// Person is somebody whose calendar is laid over the viewer's.
type Person struct {
	Name  string
	Color string
	Href  string
	Items []Item
}

func (o Options) loc() *time.Location {
	if o.Loc == nil {
		return time.UTC
	}
	return o.Loc
}

func (o Options) today() time.Time {
	return Date(o.Now.In(o.loc()))
}

func (o Options) link(k Kind, d time.Time) string {
	if o.Link == nil {
		return ""
	}
	return o.Link(k, d)
}

func (o Options) newLink(d time.Time, minute int, allDay bool) string {
	if o.NewLink == nil {
		return ""
	}
	return o.NewLink(d, minute, allDay)
}

func (o Options) clock(t time.Time) string {
	return Clock(t.In(o.loc()), o.Clock24)
}

func Clock(t time.Time, clock24 bool) string {
	if clock24 {
		return t.Format("15:04")
	}
	return t.Format("3:04 PM")
}

func TimeRange(a, b time.Time, o Options) string {
	if a.Equal(b) {
		return o.clock(a)
	}
	return o.clock(a) + " – " + o.clock(b)
}

// span is TimeRange without the spaces, for narrow blocks.
func (o Options) span(it Item) string {
	if it.Moment || it.Start.Equal(it.End) {
		return o.clock(it.Start)
	}
	return o.clock(it.Start) + "–" + o.clock(it.End)
}

func hourLabel(h int, clock24 bool) string {
	t := time.Date(2000, 1, 1, h, 0, 0, 0, time.UTC)
	if clock24 {
		return t.Format("15:04")
	}
	return t.Format("3 PM")
}

func countLabel(n int) string {
	if n == 1 {
		return "1 event"
	}
	return strconv.Itoa(n) + " events"
}
