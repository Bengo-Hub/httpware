package recap

import "time"

// Window is the stretch of time one recap year covers, in the tenant's timezone.
// A year is labelled by the calendar year it starts in, so a fiscal year starting 07-01
// labelled 2026 runs from 1 July 2026 to 30 June 2027.
type Window struct {
	Year      int
	From      time.Time // first instant of the year
	To        time.Time // first instant after the year (exclusive)
	CoveredTo time.Time // where the data stops: To once final, now while the year runs
	Final     bool      // the year is over, so its numbers no longer change
}

// Window returns the recap window of the given year as seen at now.
func (s Settings) Window(year int, now time.Time) Window {
	loc := s.Location()
	from := s.FiscalYearStart.In(year, loc)
	to := s.FiscalYearStart.In(year+1, loc)
	n := now.In(loc)
	covered := to
	if n.Before(to) {
		covered = n
	}
	if covered.Before(from) {
		covered = from
	}
	return Window{Year: year, From: from, To: to, CoveredTo: covered, Final: !n.Before(to)}
}

// CurrentYear is the label of the recap year that contains now.
func (s Settings) CurrentYear(now time.Time) int {
	n := now.In(s.Location())
	y := n.Year()
	if n.Before(s.FiscalYearStart.In(y, s.Location())) {
		y--
	}
	return y
}

// provisionalStart is the first day the running year's recap is shown as "year so far".
func (s Settings) provisionalStart(w Window) time.Time {
	loc := s.Location()
	p := s.ProvisionalFrom.In(w.From.Year(), loc)
	if p.Before(w.From) {
		p = s.ProvisionalFrom.In(w.From.Year()+1, loc)
	}
	if !p.Before(w.To) {
		// A provisional day outside the year means "only once final".
		return w.To
	}
	return p
}

// launcherEnd is the instant the launcher banner stops promoting a year after it ends.
func (s Settings) launcherEnd(w Window) time.Time {
	loc := s.Location()
	e := s.LauncherUntil.In(w.To.Year(), loc)
	if e.Before(w.To) {
		e = s.LauncherUntil.In(w.To.Year()+1, loc)
	}
	return e.AddDate(0, 0, 1)
}

// Open reports whether the given year's recap may be viewed at now: any finished year, and
// the running year from its provisional day. Years that have not started are closed.
func (s Settings) Open(year int, now time.Time) bool {
	if !s.Enabled {
		return false
	}
	w := s.Window(year, now)
	if w.Final {
		return true
	}
	if now.Before(w.From) {
		return false
	}
	return !now.Before(s.provisionalStart(w))
}

// LauncherYear returns the year the in-app launcher should promote at now, if any: the
// running year once its provisional day has come, else the year just ended until the
// launcher end day. The scheduled job computes this year and nothing else.
func (s Settings) LauncherYear(now time.Time) (int, bool) {
	if !s.Enabled {
		return 0, false
	}
	cur := s.CurrentYear(now)
	if w := s.Window(cur, now); !now.Before(s.provisionalStart(w)) {
		return cur, true
	}
	prev := s.Window(cur-1, now)
	if now.Before(s.launcherEnd(prev)) {
		return cur - 1, true
	}
	return 0, false
}

// SameSpanLastYear returns the matching stretch of the year before, for an honest growth
// card: while a year runs, "so far this year" is compared with the same days last year, not
// with the whole of last year.
func (s Settings) SameSpanLastYear(w Window) (from, to time.Time) {
	prev := s.Window(w.Year-1, w.To.AddDate(-1, 0, 0))
	end := w.CoveredTo.AddDate(-1, 0, 0)
	if end.After(prev.To) {
		end = prev.To
	}
	return prev.From, end
}
