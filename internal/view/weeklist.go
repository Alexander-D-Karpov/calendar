package view

import (
	"slices"
	"time"
)

// routineDays is how often something has to repeat within the days shown to be
// part of the routine rather than news.
const routineDays = 4

// WeekList is a week on a phone: every day is a row, what is special about the
// day stands out and the daily routine is listed under it.
type WeekList struct {
	Days []ListDay
}

type ListDay struct {
	Date    time.Time
	Weekday string
	Num     int
	Today   bool
	Href    string
	NewHref string
	Main    []ListItem
	Routine []ListItem
}

type ListItem struct {
	Item
	TimeLabel string
}

func BuildWeekList(p Period, items []Item, o Options) *WeekList {
	loc, today := o.loc(), o.today()
	days := p.Days()
	routine := routineOf(days, items, loc)
	out := &WeekList{}
	for _, d := range days {
		ld := ListDay{Date: d, Weekday: d.Format("Mon"), Num: d.Day(), Today: d.Equal(today), Href: o.link(Day, d), NewHref: o.newLink(d, 9*60, false)}
		for _, it := range sortedOn(d, items, loc) {
			li := ListItem{Item: it}
			if !it.AllDay {
				li.TimeLabel = o.clock(it.Start)
			}
			if routine[routineKey(it)] {
				ld.Routine = append(ld.Routine, li)
			} else {
				ld.Main = append(ld.Main, li)
			}
		}
		out.Days = append(out.Days, ld)
	}
	return out
}

func routineKey(it Item) string {
	return it.Title + "\x00" + it.CalendarName
}

func routineOf(days []time.Time, items []Item, loc *time.Location) map[string]bool {
	n := map[string]map[time.Time]bool{}
	for _, it := range items {
		if it.Todo || it.Long() || it.Pending || !it.Recurring {
			continue
		}
		k := routineKey(it)
		if n[k] == nil {
			n[k] = map[time.Time]bool{}
		}
		if first, _ := it.dates(loc); slices.ContainsFunc(days, first.Equal) {
			n[k][first] = true
		}
	}
	out := map[string]bool{}
	for k, on := range n {
		out[k] = len(on) >= routineDays
	}
	return out
}

func sortedOn(d time.Time, items []Item, loc *time.Location) []Item {
	var out []Item
	for _, it := range items {
		if first, last := it.dates(loc); !d.Before(first) && !d.After(last) {
			out = append(out, it)
		}
	}
	slices.SortStableFunc(out, func(a, b Item) int {
		if a.AllDay != b.AllDay {
			if a.AllDay {
				return -1
			}
			return 1
		}
		return a.Start.Compare(b.Start)
	})
	return out
}
