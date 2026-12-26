package view

import (
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/Alexander-D-Karpov/calendar/internal/domain"
	"github.com/Alexander-D-Karpov/calendar/internal/markdown"
)

const ExcerptRunes = 200

func FromOccurrences(occs []domain.Occurrence, cals []domain.Calendar) []Item {
	byID := make(map[domain.ID]domain.Calendar, len(cals))
	for _, c := range cals {
		byID[c.ID] = c
	}
	out := make([]Item, 0, len(occs))
	for _, o := range occs {
		e := o.Event
		c := byID[e.CalendarID]
		color := e.Color
		if color == "" {
			color = c.Color
		}
		it := Item{
			ID:           e.ID.String(),
			Title:        e.Title,
			Location:     e.Location,
			Excerpt:      markdown.Plain(e.Body, ExcerptRunes),
			Color:        Hex(color),
			CalendarName: c.Name,
			AllDay:       e.AllDay,
			Tentative:    e.Status == domain.StatusTentative,
			Private:      e.Visibility == domain.VisibilityPrivate,
			ReadOnly:     c.ReadOnly || e.ReadOnly,
			Start:        e.Start,
			End:          e.End,
			Recurring:    e.IsMaster() || e.IsOverride(),
			Moment:       !e.AllDay && !e.End.After(e.Start),
			Free:         e.Transparency == domain.TransparencyTransparent,
		}
		if o.Instance != nil && !e.IsOverride() {
			it.Instance = InstanceParam(e, *o.Instance)
		}
		out = append(out, it)
	}
	return out
}

func FromTodos(todos []domain.Todo, lists []domain.TodoList) []Item {
	byID := make(map[domain.ID]domain.TodoList, len(lists))
	for _, l := range lists {
		byID[l.ID] = l
	}
	out := make([]Item, 0, len(todos))
	for _, t := range todos {
		start, end, allDay, ok := t.Span()
		if !ok {
			continue
		}
		l := byID[t.ListID]
		out = append(out, Item{
			ID:           t.ID.String(),
			Title:        t.Title,
			Excerpt:      markdown.Plain(t.Body, ExcerptRunes),
			Color:        Hex(l.Color),
			CalendarName: l.Name,
			AllDay:       allDay,
			Todo:         true,
			Moment:       !allDay && t.Duration <= 0,
			Recurring:    t.RRule != "",
			Free:         true,
			Done:         t.Done(),
			ChecksDone:   t.ChecksDone(),
			ChecksTotal:  len(t.Checks),
			Start:        start,
			End:          end,
		})
	}
	return out
}

func Redact(items []Item, detail string) []Item {
	out := make([]Item, 0, len(items))
	for _, it := range items {
		if it.Private {
			continue
		}
		it.Static = true
		switch detail {
		case domain.DetailFull:
		case domain.DetailTitles:
			it.Location, it.Excerpt = "", ""
		default:
			it.Title, it.Location, it.Excerpt, it.CalendarName = "Busy", "", "", ""
			it.ChecksDone, it.ChecksTotal, it.Tentative = 0, 0, false
		}
		out = append(out, it)
	}
	return out
}

// ForFriend is Redact for somebody the owner knows: a private event is not
// hidden but shown as busy, or a common free hour would turn out taken.
func ForFriend(items []Item, detail string) []Item {
	out := make([]Item, 0, len(items))
	for _, it := range items {
		it.Static = true
		it.From, it.People, it.Also, it.Pending = "", "", nil, false
		if it.Private || detail == domain.DetailBusy {
			it.Title, it.Location, it.Excerpt, it.CalendarName = "Busy", "", "", ""
			it.Recurring, it.Tentative = true, false
		} else if detail != domain.DetailFull {
			it.Location, it.Excerpt, it.CalendarName = "", "", ""
		}
		out = append(out, it)
	}
	return out
}

// Repaint gives every item one colour, which stands for a person.
func Repaint(items []Item, color string) []Item {
	out := slices.Clone(items)
	for i := range out {
		out[i].Color, out[i].Also = color, nil
	}
	return out
}

// Mute steps the viewer's own events back while other people are laid over
// them. Events they share with somebody keep their colour.
func Mute(items []Item) []Item {
	out := slices.Clone(items)
	for i := range out {
		if out[i].Pending || out[i].Folk() != "" {
			continue
		}
		out[i].Muted, out[i].Also = true, nil
	}
	return out
}

// Merge folds the same event found in several calendars into one that lists
// them all.
func Merge(items []Item) []Item {
	type key struct {
		title      string
		start, end int64
		allDay     bool
	}
	at := map[key]int{}
	out := make([]Item, 0, len(items))
	for _, it := range items {
		k := key{it.Title, it.Start.Unix(), it.End.Unix(), it.AllDay}
		if i, ok := at[k]; ok && !it.Todo && !out[i].Todo && it.Title != "" && it.CalendarName != out[i].CalendarName {
			out[i].Also = append(out[i].Also, Swatch{Color: it.Color, Name: it.CalendarName})
			continue
		}
		if _, ok := at[k]; !ok {
			at[k] = len(out)
		}
		out = append(out, it)
	}
	return out
}

func Colors(items []Item, cals []domain.Calendar) []string {
	set := map[string]bool{}
	for _, it := range items {
		if it.Color != "" {
			set[it.Color] = true
		}
		for _, s := range it.Also {
			set[s.Color] = true
		}
	}
	for _, c := range cals {
		set[Hex(c.Color)] = true
	}
	return slices.Sorted(maps.Keys(set))
}

func InstanceParam(e domain.Event, t time.Time) string {
	if e.AllDay {
		return t.UTC().Format(domain.DateLayout)
	}
	return t.UTC().Format(time.RFC3339)
}

func Hex(color string) string {
	return strings.TrimPrefix(color, "#")
}

func ParseInstance(s string, allDay bool) (time.Time, bool) {
	layout := time.RFC3339
	if allDay {
		layout = domain.DateLayout
	}
	t, err := time.Parse(layout, s)
	return t, err == nil
}
