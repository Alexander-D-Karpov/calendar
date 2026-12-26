package view

import (
	"fmt"
	"regexp"
	"testing"
	"time"

	"github.com/Alexander-D-Karpov/calendar/internal/domain"
)

type sample struct {
	day   int
	start string
	mins  int
	title string
}

const (
	design  = "Проектирование вычислительных систем"
	econ    = "Экономика программной инженерии"
	quality = "Качество программного обеспечения"
	virt    = "Технологии виртуализации"
	netapps = "Разработка сетевых приложений"
	dishes  = "✓Разобрать посудомойку"
)

func sampleItems(monday time.Time, list []sample) []Item {
	var out []Item
	for i, s := range list {
		t, _ := time.Parse("15:04", s.start)
		at := monday.AddDate(0, 0, s.day).Add(time.Duration(t.Hour()*60+t.Minute()) * time.Minute)
		it := Item{ID: fmt.Sprint(i), Title: s.title, Color: "3b6ea5", Start: at, End: at.Add(time.Duration(s.mins) * time.Minute)}
		if s.mins == 0 {
			it.Moment, it.End = true, at
		}
		it.Todo = s.title[0] == dishes[0]
		out = append(out, it)
	}
	return out
}

var hardWeek = []sample{
	{0, "10:00", 0, "таблетос"}, {0, "13:30", 90, econ}, {0, "13:30", 90, quality}, {0, "17:00", 60, "Рубежка по СОА"}, {0, "17:30", 60, "Тренировка"},
	{1, "09:50", 90, design}, {1, "09:50", 90, virt}, {1, "10:00", 0, "таблетос"}, {1, "12:00", 60, "Рубежка по СОА"}, {1, "12:00", 30, "синк команда"}, {1, "12:30", 30, "синк"}, {1, "18:50", 190, "Визуализация данных — лаба"}, {1, "20:00", 60, "Тренировка"},
	{2, "11:00", 240, "Визуализация данных — лаба"}, {2, "11:30", 30, "синк"}, {2, "12:00", 30, "синк команда"}, {2, "13:00", 60, "Тренировка"}, {2, "18:50", 90, "Информационная безопасность"}, {2, "19:30", 90, "Облачные и туманные вычисления"},
	{3, "09:50", 90, design}, {3, "10:50", 90, virt}, {3, "12:00", 90, quality}, {3, "13:00", 90, netapps}, {3, "17:10", 90, quality},
	{4, "09:50", 180, econ}, {4, "10:00", 0, "таблетос"}, {4, "11:15", 0, dishes}, {4, "12:00", 30, "синк команда"}, {4, "16:00", 0, "таблетос"}, {4, "16:00", 0, "✓Написать рубежку за СОА"}, {4, "18:00", 15, "синк"}, {4, "18:15", 15, "синк команда"}, {4, "18:30", 15, "синк"},
	{5, "14:00", 90, "Информационная безопасность"}, {5, "14:00", 90, "Тренировка"}, {5, "14:30", 90, netapps}, {5, "15:00", 60, "Рубежка по СОА"},
}

// Nothing a person has to read may be covered or cut off, whatever the window.
func TestPlacedTextStaysVisible(t *testing.T) {
	monday := day(2026, 12, 21)
	items := sampleItems(monday, hardWeek)
	for _, width := range []float64{390, 800, 1100, 1440, 1920, 2560} {
		for _, kind := range []Kind{Day, ThreeDay, Week} {
			for d := range 7 {
				o := Options{Loc: time.UTC, Now: monday, Clock24: true, Width: width, Height: 900, Chrome: 74, Phone: width < 720, Extend: true}
				p := NewPeriod(kind, monday.AddDate(0, 0, d), time.Monday)
				g := placedGrid(p, items, o)
				hourPx := g.hourPx(lanesFor(p.Days(), items, false, o), o)
				for i, c := range g.Columns {
					track := float64(g.Tracks[i] * TrackPx)
					if !g.Wide {
						inner := width - gutterPx
						if !o.Phone {
							inner -= scrollbarPx
						}
						track *= inner / float64(total(g.Tracks)*TrackPx)
					}
					boxes, want := place(c.Date, items, track-1, hourPx, o)
					if phoneDay := o.Phone && kind == Day; want > track && !phoneDay && g.Tracks[i] < MaxTrack-3 {
						t.Errorf("%s %v day %d wants %.0f of %.0f", kind, width, c.Num, want, track)
					}
					checkBoxes(t, fmt.Sprintf("%s %v day %d", kind, width, c.Num), boxes, o)
				}
			}
		}
	}
}

func checkBoxes(t *testing.T, where string, boxes []*box, o Options) {
	t.Helper()
	overlap := func(a, b *box) bool { return b.x < a.x+a.w-1 && b.x+b.w > a.x+1 }
	for i, a := range boxes {
		if a.kind == boxBlock {
			if n := linesIn(a.items[0].Title, a.w-o.pad()); float64(n)*lineH+5 > a.h+2 && n > 1 {
				t.Errorf("%s: %q takes %d lines in %.0fpx", where, a.items[0].Title, n, a.h)
			}
		}
		for _, b := range boxes[i+1:] {
			if b.y >= a.y && b.y < a.y+a.textHeight(o)-1.5 && overlap(a, b) {
				t.Errorf("%s: %q covers the text of %q", where, b.items[0].Title, a.items[0].Title)
			}
			if b.kind == boxPoint && a.kind == boxBlock && b.y > a.y+1 && b.y < a.y+a.h-1 && overlap(a, b) {
				t.Errorf("%s: moment %q is drawn inside %q", where, b.items[0].Title, a.items[0].Title)
			}
		}
	}
}

func TestPlacedGridHours(t *testing.T) {
	monday := day(2026, 12, 21)
	p := NewPeriod(Week, monday, time.Monday)
	o := Options{Loc: time.UTC, Now: monday, Clock24: true, Width: 1440, Height: 900, Chrome: 74, NightHref: "?night=1"}
	for w := time.Sunday; w <= time.Saturday; w++ {
		o.Sleep = append(o.Sleep, domain.SleepWindow{Weekday: w, Start: 60, End: 9 * 60})
	}
	g := placedGrid(p, sampleItems(monday, []sample{{0, "10:00", 60, "a"}}), o)
	if g.From != 9 || g.NightLabel != "00:00–09:00" || len(g.Hours) != 15 {
		t.Fatalf("from %d, %q, %d hours", g.From, g.NightLabel, len(g.Hours))
	}
	if g := placedGrid(p, sampleItems(monday, []sample{{0, "07:30", 60, "early"}}), o); g.From != 7 {
		t.Fatalf("an early event must open its hour, from = %d", g.From)
	}
	o.Night = true
	if g := placedGrid(p, nil, o); g.From != 0 || g.NightHref == "" {
		t.Fatalf("night shown: from %d", g.From)
	}
}

func TestPlacedGridExtendsOnlyWhenNarrow(t *testing.T) {
	monday := day(2026, 12, 21)
	p := NewPeriod(Week, monday, time.Monday)
	items := sampleItems(monday, hardWeek)
	o := Options{Loc: time.UTC, Now: monday, Clock24: true, Width: 2200, Height: 900, Extend: true}
	if g := placedGrid(p, items, o); len(g.Columns) != 7 || g.Wide {
		t.Fatalf("wide window: %d columns", len(g.Columns))
	}
	o.Width = 1000
	if g := placedGrid(p, items, o); len(g.Columns) != 14 || !g.Wide {
		t.Fatalf("narrow window: %d columns", len(g.Columns))
	}
}

func TestPeopleOverlay(t *testing.T) {
	monday := day(2026, 12, 21)
	mine := sampleItems(monday, []sample{{0, "10:00", 60, "mine"}})
	other := sampleItems(monday, []sample{{0, "10:30", 90, "Busy"}, {0, "20:00", 0, "moment"}})
	o := Options{Loc: time.UTC, Now: monday.Add(8 * time.Hour), Clock24: true, Width: 1440, Height: 900, People: []Person{{Name: "Аня", Color: "8f7bea", Items: other}}}
	week := placedGrid(NewPeriod(Week, monday, time.Monday), mine, o)
	if len(week.Columns) != 7 || len(week.Columns[0].Rails) != 1 || week.Rails != 1 {
		t.Fatalf("week: %d columns, rails %+v", len(week.Columns), week.Columns[0].Rails)
	}
	want := []Band{{Row: 1, Span: 96}, {Row: 121, Span: 24}}
	if got := week.Columns[0].Busy; len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("busy = %v, want %v", got, want)
	}
	if !week.Columns[0].Blocks[0].Muted {
		t.Error("own events must step back")
	}
	one := placedGrid(NewPeriod(Day, monday, time.Monday), mine, o)
	if len(one.Columns) != 2 || one.Columns[0].Name != "You" || one.Columns[1].Name != "Аня" || len(one.Columns[1].Blocks) != 1 {
		t.Fatalf("day = %+v", one.Columns)
	}
}

func TestWeekListRoutine(t *testing.T) {
	monday := day(2026, 12, 21)
	var list []sample
	for d := range 7 {
		list = append(list, sample{d, "10:00", 0, "таблетос"})
	}
	items := sampleItems(monday, append(list, sample{0, "13:30", 90, econ}))
	for i := range items {
		items[i].Recurring = true
	}
	l := BuildWeekList(NewPeriod(Week, monday, time.Monday), items, Options{Loc: time.UTC, Now: monday, Clock24: true})
	if len(l.Days) != 7 || len(l.Days[0].Main) != 1 || len(l.Days[0].Routine) != 1 || l.Days[0].Main[0].TimeLabel != "13:30" {
		t.Fatalf("monday = %+v", l.Days[0])
	}
}

func TestMonthShowsEverything(t *testing.T) {
	p := NewPeriod(Month, day(2026, 12, 1), time.Monday)
	var list []sample
	for range 9 {
		list = append(list, sample{0, "10:00", 30, "x"})
	}
	m := BuildMonth(p, sampleItems(day(2026, 12, 7), list), Options{Loc: time.UTC, Clock24: true, Width: 1440})
	if d := m.Weeks[1].Days[0]; len(d.Items) != 9 || d.Hidden != 0 {
		t.Fatalf("items = %d, hidden %d", len(d.Items), d.Hidden)
	}
}

func TestMerge(t *testing.T) {
	a := Item{Title: "sync", CalendarName: "Work", Color: "111111", Start: at(10, 0), End: at(10, 30)}
	b := a
	b.CalendarName, b.Color = "Personal", "222222"
	if got := Merge([]Item{a, b, a}); len(got) != 2 || len(got[0].Also) != 1 || got[0].Also[0].Name != "Personal" {
		t.Fatalf("merged = %+v", got)
	}
}

func TestForFriend(t *testing.T) {
	items := []Item{{Title: "Doctor", Private: true, Location: "x"}, {Title: "Yoga", Location: "Hall"}}
	if got := ForFriend(items, domain.DetailTitles); got[0].Title != "Busy" || got[1].Title != "Yoga" || got[1].Location != "" {
		t.Fatalf("titles = %+v", got)
	}
	if got := ForFriend(items, domain.DetailFull); got[0].Title != "Busy" || got[0].Location != "" || got[1].Location != "Hall" {
		t.Fatalf("full = %+v", got)
	}
}

var tonePair = regexp.MustCompile(`--([ts])(f|d)?:light-dark\(#([0-9a-f]{6}),#([0-9a-f]{6})\)`)

func TestColorsStayReadable(t *testing.T) {
	hexes := append([]string{"3b6ea5", "5b7c5a", "ffd84d", "ff8800", "aa3355", "000000", "ffffff", "00ff00", "0000ff", "795548", "f6bf26", "d50000", "616161"}, PeopleColors...)
	for _, hex := range hexes {
		c := map[string][2]string{}
		for _, m := range tonePair.FindAllStringSubmatch(ColorCSS(hex), -1) {
			c[m[1]+m[2]] = [2]string{m[3], m[4]}
		}
		for theme := range 2 {
			for _, k := range []string{"t", "s"} {
				if r := contrast(c[k][theme], c[k+"f"][theme]); r < 5.5 {
					t.Errorf("%s %s theme %d: title contrast %.2f", hex, k, theme, r)
				}
				if r := contrast(c[k][theme], c[k+"d"][theme]); r < 4.5 {
					t.Errorf("%s %s theme %d: time contrast %.2f", hex, k, theme, r)
				}
			}
		}
	}
}
