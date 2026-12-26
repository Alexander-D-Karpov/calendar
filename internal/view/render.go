package view

type Rendered struct {
	Grid   *Grid
	Month  *MonthView
	Year   *YearView
	Agenda *AgendaView
	List   *WeekList
}

func Render(p Period, items []Item, o Options) Rendered {
	// Seven columns do not fit a phone, a list of the same days does.
	if o.Phone && (p.Kind == Week || p.Kind == ThreeDay) {
		return Rendered{List: BuildWeekList(p, items, o)}
	}
	switch p.Kind {
	case Month:
		return Rendered{Month: BuildMonth(p, items, o)}
	case Year:
		return Rendered{Year: BuildYear(p, items, o)}
	case Agenda:
		return Rendered{Agenda: BuildAgenda(p, items, o)}
	}
	return Rendered{Grid: BuildGrid(p, items, o)}
}
