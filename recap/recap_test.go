package recap

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

var nairobi, _ = time.LoadLocation("Africa/Nairobi")

func at(y int, m time.Month, d, h int) time.Time { return time.Date(y, m, d, h, 0, 0, 0, nairobi) }

func TestWindowCalendarYear(t *testing.T) {
	s := Defaults()
	w := s.Window(2026, at(2026, time.December, 24, 10))
	if !w.From.Equal(at(2026, time.January, 1, 0)) || !w.To.Equal(at(2027, time.January, 1, 0)) {
		t.Fatalf("window = %v .. %v", w.From, w.To)
	}
	if w.Final || !w.CoveredTo.Equal(at(2026, time.December, 24, 10)) {
		t.Fatalf("running year: final=%v covered=%v", w.Final, w.CoveredTo)
	}
	if f := s.Window(2026, at(2027, time.January, 2, 0)); !f.Final || !f.CoveredTo.Equal(f.To) {
		t.Fatalf("ended year should be final and fully covered: %+v", f)
	}
}

func TestWindowFiscalYearClampsShortMonths(t *testing.T) {
	s, err := Defaults().Apply([]byte(`{"fiscal_year_start":"02-30"}`))
	if err != nil {
		t.Fatal(err)
	}
	w := s.Window(2026, at(2026, time.June, 1, 0))
	if !w.From.Equal(at(2026, time.February, 28, 0)) {
		t.Fatalf("from = %v, want 28 Feb", w.From)
	}
	if got := s.CurrentYear(at(2026, time.January, 15, 0)); got != 2025 {
		t.Fatalf("15 Jan 2026 is in fiscal 2025, got %d", got)
	}
}

func TestOpenAndLauncher(t *testing.T) {
	s := Defaults()
	if s.Open(2026, at(2026, time.November, 30, 12)) {
		t.Fatal("running year must stay closed before 1 Dec")
	}
	if !s.Open(2026, at(2026, time.December, 1, 0)) || !s.Open(2025, at(2026, time.March, 1, 0)) {
		t.Fatal("provisional and past years must be open")
	}
	if s.Open(2027, at(2026, time.December, 24, 0)) {
		t.Fatal("a future year is closed")
	}
	cases := []struct {
		now  time.Time
		year int
		ok   bool
	}{
		{at(2026, time.December, 24, 9), 2026, true},
		{at(2027, time.January, 31, 23), 2026, true},
		{at(2027, time.February, 1, 0), 0, false},
		{at(2026, time.June, 1, 0), 0, false},
	}
	for _, c := range cases {
		y, ok := s.LauncherYear(c.now)
		if y != c.year || ok != c.ok {
			t.Errorf("LauncherYear(%v) = %d,%v want %d,%v", c.now, y, ok, c.year, c.ok)
		}
	}
	off, _ := s.Apply([]byte(`{"enabled":false}`))
	if _, ok := off.LauncherYear(at(2026, time.December, 24, 9)); ok || off.Open(2025, at(2026, time.March, 1, 0)) {
		t.Fatal("a disabled recap shows nothing")
	}
}

func TestSameSpanLastYear(t *testing.T) {
	s := Defaults()
	w := s.Window(2026, at(2026, time.December, 24, 10))
	from, to := s.SameSpanLastYear(w)
	if !from.Equal(at(2025, time.January, 1, 0)) || !to.Equal(at(2025, time.December, 24, 10)) {
		t.Fatalf("same span = %v .. %v", from, to)
	}
}

func TestBuilderDropsEmptyCardsAndWords(t *testing.T) {
	s := Defaults()
	w := s.Window(2026, at(2026, time.December, 24, 10))
	r, err := NewBuilder(ScopeBusiness, "", "pos", w, s).
		Stat("revenue", 1250000, "KES").
		Stat("orders", 0, "").
		Peak("best_day", "", 900, "KES").
		Growth("growth_revenue", 1250000, 1000000, "KES").
		Top("top_items", "", []Item{{Label: "Latte", Value: 420}, {Label: "", Value: 9}, {Label: "Tea", Value: 0}}).
		Build(at(2026, time.December, 24, 10))
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Cards) != 3 {
		t.Fatalf("want revenue, growth and top items, got %d cards: %+v", len(r.Cards), r.Cards)
	}
	if r.Cards[0].Display != "KES 1,250,000" || !strings.Contains(r.Cards[0].Caption, "KES 1,250,000 in 2026") {
		t.Fatalf("revenue card = %+v", r.Cards[0])
	}
	if g := r.Cards[1]; g.ChangePct == nil || *g.ChangePct != 25 || !strings.Contains(g.Caption, "25% more") {
		t.Fatalf("growth card = %+v", g)
	}
	if len(r.Cards[2].Items) != 1 {
		t.Fatalf("top list should keep only real rows: %+v", r.Cards[2].Items)
	}
}

func TestBuilderSwahiliAndThresholdAndPII(t *testing.T) {
	s, _ := Defaults().Apply([]byte(`{"locale":"sw","min_customer_visits":3}`))
	w := s.Window(2026, at(2026, time.December, 24, 10))
	if _, err := NewBuilder(ScopeCustomer, "c1", "pos", w, s).Require(2, float64(s.MinCustomerVisits)).
		Stat("visits", 2, "").Build(time.Now()); !errors.Is(err, ErrBelowThreshold) {
		t.Fatalf("want ErrBelowThreshold, got %v", err)
	}
	r, err := NewBuilder(ScopeCustomer, "c1", "pos", w, s).Require(5, 3).Stat("visits", 5, "").Build(time.Now())
	if err != nil || !strings.HasPrefix(r.Cards[0].Caption, "Ulitutembelea mara 5") {
		t.Fatalf("swahili caption: %v %+v", err, r.Cards)
	}
	_, err = NewBuilder(ScopeCustomer, "c1", "pos", w, s).
		Top("top_items", "", []Item{{Label: "Jane W.", Value: 3, Person: true}}).Build(time.Now())
	if err == nil || !strings.Contains(err.Error(), "names a person") {
		t.Fatalf("a personal recap must not name people, got %v", err)
	}
	if _, err := NewBuilder(ScopeBusiness, "", "pos", w, s).Build(time.Now()); !errors.Is(err, ErrNoActivity) {
		t.Fatalf("an empty recap is ErrNoActivity, got %v", err)
	}
}

func TestFormatValue(t *testing.T) {
	cases := map[string]string{
		FormatValue(1234.5, "KES"): "KES 1,234.50",
		FormatValue(5000, "UGX"):   "UGX 5,000",
		FormatValue(12.345, "%"):   "12.3%",
		FormatValue(1234567, ""):   "1,234,567",
		FormatValue(3.25, "kg"):    "3.3",
	}
	for got, want := range cases {
		if got != want {
			t.Errorf("got %q want %q", got, want)
		}
	}
}

func TestApplyKeepsDefaultsAndRejectsBadValues(t *testing.T) {
	d := Defaults()
	s, err := d.Apply([]byte(`{"label":"Mwaka Wako","min_customer_visits":0}`))
	if err != nil || s.Label != "Mwaka Wako" || s.MinCustomerVisits != 1 || s.ProvisionalFrom != d.ProvisionalFrom {
		t.Fatalf("apply = %+v, %v", s, err)
	}
	if bad, err := d.Apply([]byte(`{"timezone":"Mars/Base"}`)); err == nil || bad.Timezone != d.Timezone {
		t.Fatal("a bad timezone must be rejected and leave the defaults")
	}
	if m, err := d.ApplyMap(map[string]any{"provisional_from": "11-15"}); err != nil || m.ProvisionalFrom.String() != "11-15" {
		t.Fatalf("apply map = %+v, %v", m.ProvisionalFrom, err)
	}
}

func TestExcludeCategoriesFoldedAndReplaceable(t *testing.T) {
	d := Defaults()
	if len(d.ExcludeCategories) != 1 || d.ExcludeCategories[0] != "packaging" {
		t.Fatalf("default = %v", d.ExcludeCategories)
	}
	s, err := d.Apply([]byte(`{"exclude_categories":[" Packaging ","Carrier Bags","","carrier bags"]}`))
	if err != nil || len(s.ExcludeCategories) != 2 || s.ExcludeCategories[0] != "packaging" || s.ExcludeCategories[1] != "carrier bags" {
		t.Fatalf("apply = %v, %v", s.ExcludeCategories, err)
	}
	none, err := d.Apply([]byte(`{"exclude_categories":[]}`))
	if err != nil || none.ExcludeCategories == nil || len(none.ExcludeCategories) != 0 {
		t.Fatalf("an empty list must clear the default: %v, %v", none.ExcludeCategories, err)
	}
	s.ExcludeCategories[0] = "changed"
	if d.ExcludeCategories[0] != "packaging" {
		t.Fatal("Apply must not share the defaults' slice")
	}
}

func TestBackoffGivesUpAndStopsOnPermanent(t *testing.T) {
	b := Backoff{Base: time.Millisecond, Max: 4 * time.Millisecond, Attempts: 3}
	calls := 0
	err := b.Retry(context.Background(), func(context.Context) error { calls++; return errors.New("db down") })
	if !errors.Is(err, ErrGaveUp) || calls != 3 {
		t.Fatalf("want give-up after 3 calls, got %d: %v", calls, err)
	}
	calls = 0
	err = b.Retry(context.Background(), func(context.Context) error { calls++; return Permanent(errors.New("bad tenant")) })
	if calls != 1 || err == nil || errors.Is(err, ErrGaveUp) {
		t.Fatalf("a permanent error stops at once: calls=%d err=%v", calls, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := b.Retry(ctx, func(context.Context) error { return nil }); err == nil {
		t.Fatal("a cancelled context stops before the first call")
	}
	if d := (Backoff{Base: time.Second, Max: 5 * time.Second}).Delay(10); d != 5*time.Second {
		t.Fatalf("delay must cap at Max, got %v", d)
	}
}

func TestNeedsComputeAndRefresh(t *testing.T) {
	s := Defaults()
	now := at(2026, time.December, 24, 10)
	w := s.Window(2026, now)
	if !NeedsCompute(nil, w, now, 20*time.Hour) {
		t.Fatal("missing snapshot needs a compute")
	}
	fresh := &Recap{ComputedAt: now.Add(-time.Hour)}
	if NeedsCompute(fresh, w, now, 20*time.Hour) {
		t.Fatal("a fresh provisional snapshot waits")
	}
	ended := s.Window(2026, at(2027, time.January, 2, 0))
	if !NeedsCompute(fresh, ended, now, 20*time.Hour) || NeedsCompute(&Recap{Final: true}, ended, now, time.Hour) {
		t.Fatal("an ended year recomputes once, then stays final")
	}
	if ok, wait := RefreshAllowed(now.Add(-5*time.Minute), s, now); ok || wait != 10*time.Minute {
		t.Fatalf("refresh inside the cooldown: ok=%v wait=%v", ok, wait)
	}
}

func TestMerge(t *testing.T) {
	s := Defaults()
	w := s.Window(2026, at(2026, time.December, 24, 10))
	a, _ := NewBuilder(ScopeBusiness, "", "pos", w, s).Stat("revenue", 10, "KES").Build(time.Now())
	b, _ := NewBuilder(ScopeBusiness, "", "ordering", w, s).Stat("orders", 4, "").Build(time.Now())
	m, err := Merge([]Recap{a, b}, []MissingSource{{Source: "treasury", Reason: "not_on_plan"}})
	if err != nil || len(m.Cards) != 2 || strings.Join(m.Sources, ",") != "pos,ordering" || len(m.Missing) != 1 {
		t.Fatalf("merge = %+v, %v", m, err)
	}
}
