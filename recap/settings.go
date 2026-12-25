package recap

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"
)

// MonthDay is a calendar day without a year, written "MM-DD" in JSON and settings.
type MonthDay struct {
	Month time.Month
	Day   int
}

// String renders the day as "MM-DD".
func (m MonthDay) String() string { return fmt.Sprintf("%02d-%02d", int(m.Month), m.Day) }

// ParseMonthDay reads "MM-DD".
func ParseMonthDay(s string) (MonthDay, error) {
	var mo, d int
	if _, err := fmt.Sscanf(strings.TrimSpace(s), "%d-%d", &mo, &d); err != nil {
		return MonthDay{}, fmt.Errorf("recap: month-day %q: want MM-DD", s)
	}
	if mo < 1 || mo > 12 || d < 1 || d > 31 {
		return MonthDay{}, fmt.Errorf("recap: month-day %q out of range", s)
	}
	return MonthDay{Month: time.Month(mo), Day: d}, nil
}

// In returns the day in the given year and location, clamped to the month's last day
// (a fiscal start of 02-29 or 04-31 never overflows into the next month).
func (m MonthDay) In(year int, loc *time.Location) time.Time {
	last := time.Date(year, m.Month+1, 0, 0, 0, 0, 0, loc).Day()
	d := m.Day
	if d > last {
		d = last
	}
	return time.Date(year, m.Month, d, 0, 0, 0, 0, loc)
}

// MarshalJSON writes "MM-DD".
func (m MonthDay) MarshalJSON() ([]byte, error) { return json.Marshal(m.String()) }

// UnmarshalJSON reads "MM-DD".
func (m *MonthDay) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	v, err := ParseMonthDay(s)
	if err != nil {
		return err
	}
	*m = v
	return nil
}

// Settings are the recap options. The platform defaults come from Defaults and the
// RECAP_DEFAULTS environment value; a tenant's override is stored only when it customises
// something and is laid over the defaults with Apply, so a tenant inherits every later change
// to the defaults it did not touch.
type Settings struct {
	Enabled           bool     `json:"enabled"`
	Label             string   `json:"label"`
	Locale            string   `json:"locale"`
	Timezone          string   `json:"timezone"`
	FiscalYearStart   MonthDay `json:"fiscal_year_start"`
	ProvisionalFrom   MonthDay `json:"provisional_from"`
	LauncherUntil     MonthDay `json:"launcher_until"`
	MinCustomerVisits int      `json:"min_customer_visits"`
	StaffRecaps       bool     `json:"staff_recaps"`
	CustomerChannels  []string `json:"customer_channels"`
	RefreshCooldownM  int      `json:"refresh_cooldown_minutes"`
	TopListSize       int      `json:"top_list_size"`
	// ExcludeCategories are product categories left out of the top seller and top category
	// cards, matched by name without regard to case: things sold with an order, such as
	// packaging, that nobody comes back for. Free lines are always left out by the services.
	ExcludeCategories []string `json:"exclude_categories"`
}

// Defaults are the built-in platform defaults.
func Defaults() Settings {
	return Settings{
		Enabled:           true,
		Label:             "Year in Review",
		Locale:            "en",
		Timezone:          "Africa/Nairobi",
		FiscalYearStart:   MonthDay{Month: time.January, Day: 1},
		ProvisionalFrom:   MonthDay{Month: time.December, Day: 1},
		LauncherUntil:     MonthDay{Month: time.January, Day: 31},
		MinCustomerVisits: 3,
		StaffRecaps:       true,
		CustomerChannels:  []string{"email", "sms", "whatsapp"},
		RefreshCooldownM:  15,
		TopListSize:       5,
		ExcludeCategories: []string{"packaging"},
	}
}

// PlatformDefaults returns Defaults with the RECAP_DEFAULTS environment JSON laid over it,
// so the platform can change a default without a release. A bad value is ignored and the
// built-in default kept; the error is returned for the caller to log.
func PlatformDefaults() (Settings, error) {
	return Defaults().Apply([]byte(os.Getenv("RECAP_DEFAULTS")))
}

// Apply lays a JSON override (a tenant's customised keys only) over s. Keys absent from the
// override keep their current value. An invalid override leaves s unchanged.
func (s Settings) Apply(raw []byte) (Settings, error) {
	if len(strings.TrimSpace(string(raw))) == 0 || string(raw) == "null" {
		return s, nil
	}
	out := s
	out.CustomerChannels = append([]string(nil), s.CustomerChannels...)
	out.ExcludeCategories = append([]string(nil), s.ExcludeCategories...)
	if err := json.Unmarshal(raw, &out); err != nil {
		return s, fmt.Errorf("recap: settings override: %w", err)
	}
	if err := out.normalise(); err != nil {
		return s, err
	}
	return out, nil
}

// ApplyMap is Apply for an override held in a metadata map (for example a tenant settings
// row's metadata["year_recap"]).
func (s Settings) ApplyMap(m map[string]any) (Settings, error) {
	if len(m) == 0 {
		return s, nil
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return s, fmt.Errorf("recap: settings override: %w", err)
	}
	return s.Apply(raw)
}

func (s *Settings) normalise() error {
	if _, err := time.LoadLocation(s.Timezone); err != nil {
		return fmt.Errorf("recap: timezone %q: %w", s.Timezone, err)
	}
	if s.Label = strings.TrimSpace(s.Label); s.Label == "" {
		s.Label = Defaults().Label
	}
	if s.Locale != "sw" {
		s.Locale = "en"
	}
	if s.MinCustomerVisits < 1 {
		s.MinCustomerVisits = 1
	}
	if s.RefreshCooldownM < 1 {
		s.RefreshCooldownM = 1
	}
	if s.TopListSize < 1 || s.TopListSize > 10 {
		s.TopListSize = Defaults().TopListSize
	}
	s.ExcludeCategories = foldNames(s.ExcludeCategories)
	return nil
}

// foldNames trims and lower-cases names, dropping blanks and repeats, so a query can match a
// category with lower(category) = ANY(names). It never returns nil.
func foldNames(names []string) []string {
	out := make([]string, 0, len(names))
	seen := make(map[string]bool, len(names))
	for _, n := range names {
		n = strings.ToLower(strings.TrimSpace(n))
		if n == "" || seen[n] {
			continue
		}
		seen[n] = true
		out = append(out, n)
	}
	return out
}

// Location returns the settings' timezone, falling back to UTC.
func (s Settings) Location() *time.Location {
	if loc, err := time.LoadLocation(s.Timezone); err == nil {
		return loc
	}
	return time.UTC
}

// RefreshCooldown is the shortest time between two owner-requested refreshes of one recap.
func (s Settings) RefreshCooldown() time.Duration {
	return time.Duration(s.RefreshCooldownM) * time.Minute
}
