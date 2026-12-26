package view

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
)

const (
	allDayLanes = 3

	// TrackPx is the step a day column grows by; MaxTrack is the widest class
	// the stylesheet has.
	TrackPx  = 20
	MaxTrack = 48
	MaxCols  = 14
	// MaxPeople is how many calendars can lie over the viewer's own.
	MaxPeople = 8

	gutterPx    = 48.0
	scrollbarPx = 12.0
	railPx      = 10.0
	headPx      = 37.0
	nightPx     = 21.0
	allDayRowPx = 22.0
	defaultWake = 7
	latestWake  = 12
)

type Grid struct {
	Columns    []Column
	Bars       []Bar
	More       []More
	Hours      []Hour
	ScrollHour int
	Today      string
	TZ         string

	Placed     bool
	Tracks     []int
	From       int // first hour on screen
	Night      bool
	NightHref  string
	NightLabel string
	Rows       int // all-day rows
	Rails      int
	Tall       bool
	Wide       bool // wider than the window
	Clock12    bool
	Now        string // the current time as a label
}

func (g *Grid) Class() string {
	if !g.Placed {
		return fmt.Sprintf("cols-%d", len(g.Columns))
	}
	var b strings.Builder
	fmt.Fprintf(&b, "cols-%d from-%d ad-%d rails-%d", len(g.Columns), g.From, g.Rows, g.Rails)
	for i, t := range g.Tracks {
		fmt.Fprintf(&b, " t%d-%d", i+1, t)
	}
	if g.Tall {
		b.WriteString(" tall")
	}
	if g.NightLabel != "" {
		b.WriteString(" foldable")
	}
	if len(g.Columns) == 1 {
		b.WriteString(" single")
	}
	return b.String()
}

type Hour struct {
	Label  string
	Row    int
	Hidden bool // too close to the label of the current time
}

type Slot struct {
	Row   int
	Label string
	Href  string
}

type Column struct {
	Date    time.Time
	Weekday string
	Num     int
	Name    string // the person, when a day is split between people
	Today   bool
	Past    bool
	Weekend bool
	Href    string
	Slots   []Slot
	Blocks  []Block
	Points  []Point
	Rails   []Rail
	Busy    []Band
	Sleep   []Band
	NowRow  int
}

// Point is a moment: everything that happens at one minute shares a line.
type Point struct {
	Row   int
	X, W  int
	Color string
	Items []PointItem
}

type PointItem struct {
	Item
	TimeLabel string
}

func (p Point) Class() string {
	return fmt.Sprintf("gr-%d x-%d w-%d hex-%s", p.Row, p.X, p.W, p.Color)
}

// Rail is somebody else's busy time as a thin bar beside the day.
type Rail struct {
	Band
	Lane  int
	Color string
	Label string
}

func (r Rail) Class() string {
	return fmt.Sprintf("%s rail-%d hex-%s", r.Band.Class(), r.Lane, r.Color)
}

func BuildGrid(p Period, items []Item, o Options) *Grid {
	if o.Width > 0 {
		return placedGrid(p, items, o)
	}
	loc := o.loc()
	days := p.Days()
	today := o.today()
	g := &Grid{TZ: loc.String(), Today: today.Format(dateLayout)}
	g.bars(days, items, o)
	g.hours(0, o)
	focus := days[0]
	for _, d := range days {
		c := g.column(d, o)
		c.Blocks = dayBlocks(d, items, o)
		if c.Today {
			focus = d
		}
		g.Columns = append(g.Columns, c)
	}
	g.ScrollHour = scrollHour(focus, o.Sleep)
	return g
}

func (g *Grid) bars(days []time.Time, items []Item, o Options) {
	var bars []Bar
	for _, it := range items {
		if !it.Long() {
			continue
		}
		if b, ok := toBar(it, days, o.loc()); ok {
			bars = append(bars, b)
		}
	}
	var hidden []int
	g.Bars, hidden = layoutBars(bars, len(days), allDayLanes, 1)
	g.More = moreCells(hidden, allDayLanes+1, days, o)
	for _, b := range g.Bars {
		g.Rows = max(g.Rows, b.Row)
	}
	if len(g.More) > 0 {
		g.Rows = allDayLanes + 1
	}
}

func (g *Grid) hours(from int, o Options) {
	g.Hours = nil
	for h := from; h < 24; h++ {
		g.Hours = append(g.Hours, Hour{Label: hourLabel(h, o.Clock24), Row: h*SlotsPerHour + 1})
	}
}

func (g *Grid) column(d time.Time, o Options) Column {
	today := o.today()
	c := Column{
		Date:    d,
		Weekday: d.Format("Mon"),
		Num:     d.Day(),
		Today:   d.Equal(today),
		Past:    d.Before(today),
		Weekend: d.Weekday() == time.Saturday || d.Weekday() == time.Sunday,
		Href:    o.link(Day, d),
		Sleep:   sleepBands(d, o.Sleep),
	}
	for _, h := range g.Hours {
		c.Slots = append(c.Slots, Slot{Row: h.Row, Label: h.Label, Href: o.newLink(d, (h.Row-1)*SlotMinutes, false)})
	}
	if c.Today {
		n := o.Now.In(o.loc())
		c.NowRow = (n.Hour()*60+n.Minute())/SlotMinutes + 1
	}
	return c
}

// lane is one column before it is laid out: a day, or one person's day.
type gridLane struct {
	day    time.Time
	items  []Item
	person *Person
}

func placedGrid(p Period, items []Item, o Options) *Grid {
	loc := o.loc()
	g := &Grid{Placed: true, TZ: loc.String(), Today: o.today().Format(dateLayout), Clock12: !o.Clock24, Now: o.clock(o.Now)}
	own := items
	if len(o.People) > 0 && o.Host == "" {
		own = Mute(items)
	}
	split := p.Kind == Day && len(o.People) > 0

	days := p.Days()
	lanes := lanesFor(days, own, split, o)
	inner := o.Width - gutterPx
	if !o.Phone {
		inner -= scrollbarPx
	}
	if !split {
		g.Rails = len(o.People)
	}
	rail := 0.0
	if g.Rails > 0 {
		rail = float64(g.Rails)*railPx + 4
	}

	g.measure(days, lanes, split, own, o)
	hourPx := g.hourPx(lanes, o)
	tracks := func() {
		g.Tracks = g.Tracks[:0]
		for _, l := range lanes {
			g.Tracks = append(g.Tracks, wantWidth(l.day, l.items, trackFloor(l, p.Kind, split, o), hourPx, o)+railTracks(rail))
		}
	}
	tracks()
	// One day on a phone is never wider than the phone.
	switch share := int(inner/TrackPx) / len(lanes); {
	case o.Phone && split:
		// The edge of the next person has to stay in sight, however busy this one is.
		for i, t := range g.Tracks {
			g.Tracks[i] = max(share, min(t, int(inner/TrackPx)-1))
		}
	case o.Phone && len(lanes) == 1:
		g.Tracks[0] = min(g.Tracks[0], share)
	}
	g.Wide = float64(total(g.Tracks)*TrackPx) > inner
	if g.Wide && o.Extend && p.Kind == Week {
		for i := range 7 {
			days = append(days, p.End.AddDate(0, 0, i))
		}
		lanes = lanesFor(days, own, split, o)
		g.measure(days, lanes, split, own, o)
		hourPx = g.hourPx(lanes, o)
		tracks()
	}
	g.hours(g.From, o)

	if split && !g.Wide {
		even(g.Tracks, int(inner/TrackPx))
	}
	scale := 1.0
	if !g.Wide {
		scale = inner / float64(total(g.Tracks)*TrackPx)
	}
	for i, l := range lanes {
		c := g.column(l.day, o)
		if l.person != nil {
			c.Name, c.Href = l.person.Name, l.person.Href
		}
		width := float64(g.Tracks[i]*TrackPx)*scale - 1 - rail
		c.lay(l, width, hourPx, o)
		if !split {
			c.rails(l.day, o)
		}
		if len(o.People) > 0 {
			c.Busy = busyBands(l.day, items, o)
		}
		if c.NowRow > 0 && i < len(lanes) {
			g.hideNear(c.NowRow, hourPx)
		}
		g.Columns = append(g.Columns, c)
	}
	return g
}

func lanesFor(days []time.Time, own []Item, split bool, o Options) []gridLane {
	var out []gridLane
	if split {
		out = append(out, gridLane{day: days[0], items: own, person: &Person{Name: cmp.Or(o.Host, "You")}})
		for i := range o.People {
			out = append(out, gridLane{day: days[0], items: o.People[i].Items, person: &o.People[i]})
		}
		return out
	}
	for _, d := range days {
		out = append(out, gridLane{day: d, items: own})
	}
	return out
}

// measure decides which hours are on screen and how many all-day rows there are.
func (g *Grid) measure(days []time.Time, lanes []gridLane, split bool, own []Item, o Options) {
	if split {
		g.Bars, g.More = nil, nil
		for i, l := range lanes {
			for _, it := range l.items {
				if b, ok := toBar(it, days, o.loc()); ok && it.Long() {
					b.Col, b.Span = i, 1
					g.Bars = append(g.Bars, b)
				}
			}
		}
		g.Bars, _ = layoutBars(g.Bars, len(lanes), MaxRows, 1)
		g.Rows = 0
		for _, b := range g.Bars {
			g.Rows = max(g.Rows, b.Row)
		}
	} else {
		g.Rows = 0
		g.bars(days, own, o)
	}

	wake := wakeHour(days, o)
	first := wake
	for _, l := range lanes {
		from := inLoc(l.day, o.loc())
		until := inLoc(l.day.AddDate(0, 0, 1), o.loc())
		for _, it := range l.items {
			if it.Long() || !it.Start.Before(until) || it.Start.Before(from) {
				continue
			}
			first = min(first, it.Start.In(o.loc()).Hour())
		}
	}
	g.Night = o.Night
	g.From = first
	if o.Night {
		g.From = 0
	}
	if first > 0 {
		g.NightHref = o.NightHref
		g.NightLabel = hourLabel(0, o.Clock24) + "–" + hourLabel(first, o.Clock24)
	}
}

// wakeHour is when the day starts for the reader: the earliest end of sleep in
// the period, so nobody's morning is folded away.
func wakeHour(days []time.Time, o Options) int {
	if len(o.Sleep) == 0 {
		return defaultWake
	}
	wake := latestWake + 1
	for _, d := range days {
		prev := d.AddDate(0, 0, -1).Weekday()
		for _, w := range o.Sleep {
			if (w.Weekday == prev && w.Start > w.End) || (w.Weekday == d.Weekday() && w.Start < w.End && w.End <= latestWake*60) {
				wake = min(wake, w.End/60)
			}
		}
	}
	if wake > latestWake {
		return defaultWake
	}
	return wake
}

func (g *Grid) hourPx(lanes []gridLane, o Options) float64 {
	least := 50.0
	if o.Phone {
		least = 46
	}
	for _, l := range lanes {
		for _, it := range l.items {
			if d := it.End.Sub(it.Start); !it.Moment && d > 0 && d < 20*time.Minute {
				g.Tall = true
				least = 60
			}
		}
	}
	room := o.Height - o.Chrome - headPx - 10 - float64(g.Rows)*allDayRowPx - scrollbarPx
	if g.NightLabel != "" {
		room -= nightPx
	}
	return max(least, room/float64(24-g.From))
}

func trackFloor(l gridLane, k Kind, split bool, o Options) float64 {
	switch {
	case split && o.Phone:
		return 90
	case len(o.People) > 0:
		return 100
	case k == Week && len(l.items) <= 2:
		return 120
	}
	return 140
}

// even shares the room between people equally, except for whoever needs more.
func even(tracks []int, room int) {
	rest, n := room, len(tracks)
	done := make([]bool, len(tracks))
	for again := true; again && n > 0; {
		again = false
		for i, t := range tracks {
			if !done[i] && t > rest/n {
				done[i], again = true, true
				rest -= t
				n--
			}
		}
	}
	for i := range tracks {
		if !done[i] {
			tracks[i] = min(rest/n, MaxTrack)
		}
	}
}

func railTracks(rail float64) int {
	return int(math.Ceil(rail / TrackPx))
}

func total(ks []int) int {
	n := 0
	for _, k := range ks {
		n += k
	}
	return n
}

func (c *Column) lay(l gridLane, width, hourPx float64, o Options) {
	boxes, _ := place(l.day, l.items, width, hourPx, o)
	for _, b := range boxes {
		x := min(max(int(math.Round(b.x*100*xSteps/width)), 0), 96*xSteps)
		w := min(max(int(math.Floor((b.x+b.w)*100*xSteps/width))-x, 4*xSteps), 100*xSteps-x)
		row := min(b.from/SlotMinutes, SlotsPerDay-1) + 1
		if b.kind == boxPoint {
			pt := Point{Row: row, X: x, W: w, Color: b.items[0].Color}
			for _, it := range b.items {
				pt.Items = append(pt.Items, PointItem{Item: it, TimeLabel: o.clock(it.Start)})
			}
			c.Points = append(c.Points, pt)
			continue
		}
		it := b.items[0]
		span := min(max((b.to+SlotMinutes-1)/SlotMinutes-(row-1), 1), SlotsPerDay-row+1)
		bl := Block{Item: it, Row: row, Span: span, Before: b.before, After: b.after, Placed: true, X: x, W: w, Over: b.over}
		at, full := o.clock(it.Start), o.span(it)
		room := b.w - o.pad()
		text := linesIn(it.DisplayTitle(), room)
		bl.TimeLabel = at
		bl.Tip = full + " " + it.DisplayTitle()
		if it.CalendarName != "" {
			bl.Tip += ", " + it.CalendarName
		}
		for _, s := range it.Also {
			bl.Tip += ", " + s.Name
		}
		switch {
		case b.kind == boxShort:
			bl.Short, bl.Inline = true, true
			bl.NoTime = timeWidth(at)+titleWidth(it.DisplayTitle())+6 > b.w-10
		case b.lines == 1:
			bl.Inline = true
			bl.NoTime = timeWidth(at)+6+titleWidth(it.DisplayTitle()) > room-10*float64(len(it.Also))
		default:
			bl.NoTime = text+1 > b.lines
			if timeWidth(full)+6 <= room {
				bl.TimeLabel = full
			}
			bl.Names = text+2 <= b.lines
		}
		c.Blocks = append(c.Blocks, bl)
	}
}

func (c *Column) rails(day time.Time, o Options) {
	for i, p := range o.People {
		for _, it := range p.Items {
			if it.Long() || it.Moment || it.Free {
				continue
			}
			from, to, ok := minutesOn(day, it, o)
			if !ok {
				continue
			}
			c.Rails = append(c.Rails, Rail{
				Band: bandOf(from, to), Lane: i + 1, Color: p.Color,
				Label: p.Name + ", " + o.span(it) + " " + it.DisplayTitle(),
			})
		}
	}
}

// busyBands is when at least one of the people cannot make it, or the time has
// already gone.
func busyBands(day time.Time, own []Item, o Options) []Band {
	var spans [][2]int
	add := func(items []Item) {
		for _, it := range items {
			if it.Long() || it.Moment || it.Free {
				continue
			}
			if from, to, ok := minutesOn(day, it, o); ok {
				spans = append(spans, [2]int{from, to})
			}
		}
	}
	add(own)
	for _, p := range o.People {
		add(p.Items)
	}
	switch today := o.today(); {
	case day.Before(today):
		spans = append(spans, [2]int{0, 24 * 60})
	case day.Equal(today):
		spans = append(spans, [2]int{0, minuteOf(o.Now, o.loc())})
	}
	slices.SortFunc(spans, func(a, b [2]int) int { return a[0] - b[0] })
	var out []Band
	for i := 0; i < len(spans); {
		from, to := spans[i][0], spans[i][1]
		for i++; i < len(spans) && spans[i][0] <= to; i++ {
			to = max(to, spans[i][1])
		}
		if to > from {
			out = append(out, bandOf(from, to))
		}
	}
	return out
}

func minutesOn(day time.Time, it Item, o Options) (int, int, bool) {
	start, end := inLoc(day, o.loc()), inLoc(day.AddDate(0, 0, 1), o.loc())
	if !it.Start.Before(end) || !it.End.After(start) {
		return 0, 0, false
	}
	from, to := minuteOf(later(it.Start, start), o.loc()), 24*60
	if it.End.Before(end) {
		to = minuteOf(it.End, o.loc())
	}
	return from, to, to > from
}

func bandOf(from, to int) Band {
	r := from / SlotMinutes
	return Band{Row: r + 1, Span: min((to+SlotMinutes-1)/SlotMinutes, SlotsPerDay) - r}
}

func (g *Grid) hideNear(row int, hourPx float64) {
	for i := range g.Hours {
		if d := math.Abs(float64(g.Hours[i].Row-row)) / SlotsPerHour * hourPx; d < 15 {
			g.Hours[i].Hidden = true
		}
	}
}

// NowRow is where the hour column shows the current time, when it is in view.
func (g *Grid) NowRow() int {
	for _, c := range g.Columns {
		if c.NowRow > g.From*SlotsPerHour {
			return c.NowRow
		}
	}
	return 0
}
