package view

import (
	"cmp"
	"math"
	"slices"
	"time"

	"github.com/Alexander-D-Karpov/calendar/internal/recurrence"
)

type boxKind int

const (
	boxBlock boxKind = iota
	boxShort         // one line, time and title together
	boxPoint         // a moment: a line across the day with a label under it
)

const (
	gapX    = 2.0
	insetX  = 12.0
	slackX  = 4.0 // the gap to the next lane, and what rounding to a class may take
	minBox  = 14.0
	shortH  = 20.0
	maxWant = 900.0
)

type box struct {
	kind       boxKind
	from, to   int // minutes of the day
	items      []Item
	before     bool
	after      bool
	h, y       float64
	lines      int // text lines the box has room for
	need, nice float64
	x, w       float64
	head       float64 // height the text takes
	bottom     float64
	lane, span int
	inset      float64
	over       bool // lies on top of a longer event
}

// place lays one day out. Every hour is hourPx tall. Two events sit side by
// side only while one would cover the other's text; an event that starts below
// the text is laid over the longer one, inset. It returns the boxes and the
// width the day would like to have.
func place(day time.Time, items []Item, width, hourPx float64, o Options) ([]*box, float64) {
	boxes := boxesOf(day, items, hourPx, o)
	for _, b := range boxes {
		measure(b, o)
		b.w = width
	}
	want := 0.0
	// The width of a box decides how many lines its text takes, and that decides
	// what may lie on it. Heights only grow between passes, so this settles.
	for range 5 {
		for _, b := range boxes {
			b.head = max(b.head, b.textHeight(o))
			b.bottom = b.y + b.head
			if b.kind == boxBlock {
				b.bottom = max(b.bottom, b.y+b.h)
			}
		}
		reserveMoments(boxes)
		want = arrange(boxes, width)
	}
	return boxes, want
}

func boxesOf(day time.Time, items []Item, hourPx float64, o Options) []*box {
	loc := o.loc()
	start, end := inLoc(day, loc), inLoc(day.AddDate(0, 0, 1), loc)
	var out []*box
	for _, it := range items {
		if it.Long() || !recurrence.Overlaps(it.Start, it.End, start, end) {
			continue
		}
		from := minuteOf(later(it.Start, start), loc)
		if it.Moment {
			if i := slices.IndexFunc(out, func(b *box) bool { return b.kind == boxPoint && b.from == from }); i >= 0 {
				out[i].items = append(out[i].items, it)
				continue
			}
			out = append(out, &box{kind: boxPoint, from: from, to: from, items: []Item{it}, y: float64(from) / 60 * hourPx})
			continue
		}
		to := 24 * 60
		if it.End.Before(end) {
			to = max(from, minuteOf(it.End, loc))
		}
		b := &box{from: from, to: to, items: []Item{it}, before: it.Start.Before(start), after: it.End.After(end)}
		b.y = float64(from) / 60 * hourPx
		b.h = max(minBox, float64(to-from)/60*hourPx-2)
		b.lines = max(1, int((b.h-5)/lineH))
		if b.h < shortH {
			b.kind = boxShort
		}
		out = append(out, b)
	}
	slices.SortStableFunc(out, func(a, b *box) int {
		point := func(x *box) int {
			if x.kind == boxPoint {
				return 1
			}
			return 0
		}
		return cmp.Or(a.from-b.from, point(a)-point(b), b.to-a.to)
	})
	return out
}

func measure(b *box, o Options) {
	it := b.items[0]
	at := o.clock(it.Start)
	dots := 10 * float64(len(it.Also))
	switch b.kind {
	case boxPoint:
		for _, p := range b.items {
			label := o.clock(p.Start) + " " + p.DisplayTitle()
			n, extra := 1, 4.0
			if o.Phone || len([]rune(p.DisplayTitle())) > 16 {
				n = 2
			}
			if p.Todo {
				extra = 22
			}
			b.need = max(b.need, widthFor(label, n)+extra+padX)
		}
		b.nice = b.need
	case boxShort:
		b.need = timeWidth(at) + min(titleWidth(it.DisplayTitle()), 220) + 22 + dots
		b.nice = b.need
	default:
		rows := b.lines
		if rows > 1 {
			rows-- // the first line is the time
		}
		b.need = widthFor(it.DisplayTitle(), rows) + o.pad() + slackX
		b.nice = b.need
		if o.Phone {
			// A phone cannot grow, so the time gives its line to the title.
			b.need = widthFor(it.DisplayTitle(), b.lines) + o.pad() + slackX
		}
		if b.lines == 1 {
			b.need += dots
			b.nice = timeWidth(at) + 7 + min(titleWidth(it.DisplayTitle()), 220) + o.pad() + dots
		}
	}
}

func (b *box) textHeight(o Options) float64 {
	switch b.kind {
	case boxShort:
		return 13
	case boxPoint:
		h := 5.0
		for _, p := range b.items {
			h += float64(linesIn(o.clock(p.Start)+" "+p.DisplayTitle(), b.w-padX-10)) * 18
		}
		return h
	}
	n := linesIn(b.items[0].DisplayTitle(), b.w-o.pad())
	h := 5 + float64(n)*lineH
	if n+1 <= b.lines {
		h += timeH
	}
	return min(b.h, h)
}

// reserveMoments keeps the lane of a card busy down to any moment within it, so
// a moment or a todo is never drawn inside someone else's card.
func reserveMoments(boxes []*box) {
	for _, b := range boxes {
		if b.kind != boxBlock {
			continue
		}
		for _, p := range boxes {
			if p.kind == boxPoint && p.y > b.y && p.y < b.y+b.h-1 {
				b.head = max(b.head, p.y-b.y+3)
			}
		}
	}
}

func arrange(boxes []*box, width float64) float64 {
	want, end := 0.0, -1.0
	var group, done []*box
	flush := func() {
		if len(group) > 0 {
			want = max(want, spread(group, done, width))
			done = append(done, group...)
			group = nil
		}
	}
	for _, b := range boxes {
		if b.y >= end+1.5 {
			flush()
			end = -1
		}
		b.lane = 0
		for slices.ContainsFunc(group, func(g *box) bool { return g.lane == b.lane && g.y+g.head > b.y-1.5 }) {
			b.lane++
		}
		b.inset = 0
		for _, g := range group {
			if g.lane == b.lane && g.bottom > b.y+1 {
				b.inset += insetX
			}
		}
		group = append(group, b)
		end = max(end, b.y+b.head)
	}
	flush()
	return want
}

// spread gives the lanes of one group their widths. The group may start on top
// of longer events laid out before it.
func spread(group, done []*box, width float64) float64 {
	n := 0
	for _, b := range group {
		n = max(n, b.lane+1)
	}
	need, nice, pull := make([]float64, n), make([]float64, n), make([]float64, n)
	for i := range pull {
		pull[i] = 1
	}
	for _, b := range group {
		b.span = n
		for _, g := range group {
			if g.lane > b.lane && g.y < b.bottom && b.y < g.bottom {
				b.span = min(b.span, g.lane)
			}
		}
		pad := b.inset
		if pad > 0 {
			pad += 4
		}
		need[b.lane] = max(need[b.lane], b.need+pad)
		nice[b.lane] = max(nice[b.lane], b.nice+pad)
		pull[b.lane] = max(pull[b.lane], float64(len([]rune(b.items[0].Title))))
	}
	least := sum(need)

	left, right := gapX, width-2*gapX
	var under []*box
	for _, d := range done {
		if d.kind != boxPoint && d.bottom > group[0].y+1 {
			under = append(under, d)
		}
	}
	over := false
	if len(under) > 0 {
		// Free space beside the longer events first, then inside one, then across.
		big := slices.MaxFunc(under, func(a, b *box) int { return cmp.Compare(a.w, b.w) })
		edge, first := 0.0, math.Inf(1)
		for _, u := range under {
			edge = max(edge, u.x+u.w)
			first = min(first, u.x)
		}
		switch {
		case edge+gapX+least <= right:
			left = edge + gapX
		case gapX+least <= first-gapX:
			right = first - gapX
		case insetX+least <= big.w-4:
			over, left, right = true, big.x+insetX, big.x+big.w-4
		case first < gapX+insetX:
			over, left, right = true, first+insetX, right-4
		default:
			over = true
		}
	}
	if sum(nice) <= right-left {
		need = nice
	}
	total, free := sum(need), right-left-sum(need)
	lanes := make([]float64, n)
	for i := range lanes {
		if free >= 0 {
			lanes[i] = need[i] + free*pull[i]/sum(pull)
		} else {
			lanes[i] = need[i] * (right - left) / total
		}
	}
	for _, b := range group {
		b.x = left + sum(lanes[:b.lane]) + b.inset
		b.w = sum(lanes[b.lane:b.span]) - b.inset
		if b.span < n {
			b.w -= gapX
		}
		if b.inset > 0 {
			b.w -= 4
		}
		b.over = over || b.inset > 0
	}
	margin := 4.0
	if over {
		margin = 8
	}
	return left + least + margin
}

func sum(xs []float64) float64 {
	t := 0.0
	for _, x := range xs {
		t += x
	}
	return t
}

// wantWidth is the narrowest width, a multiple of TrackPx, at which a day shows
// every title whole.
func wantWidth(day time.Time, items []Item, floor, hourPx float64, o Options) int {
	k := int(math.Ceil(floor / TrackPx))
	for k < MaxTrack {
		w := float64(k * TrackPx)
		if _, want := place(day, items, w-1, hourPx, o); want <= w-1 || w >= maxWant {
			break
		}
		k++
	}
	return k
}
