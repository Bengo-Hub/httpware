// Package recap is the one contract every service uses for its year in review.
//
// Each service computes its own recap from its own data (data ownership rule), stores the
// result as a snapshot and serves it in this shape, so one viewer in shared-ui-lib shows any
// of them and MarketFlow can combine them. Numbers come from SQL only; titles and captions come
// from the fixed copy in copy.go, never from a model, so a recap always matches the service's
// own reports for the same dates.
package recap

import (
	"errors"
	"fmt"
	"time"
)

// ContractVersion is bumped when the JSON shape changes in a way a viewer must know about.
const ContractVersion = 1

// Scope says whose year a recap describes.
type Scope string

const (
	ScopeBusiness Scope = "business" // the tenant as a whole
	ScopeOutlet   Scope = "outlet"   // one outlet or branch of the tenant
	ScopeStaff    Scope = "staff"    // one staff member, rider or caretaker, shown only to them and to managers
	ScopeCustomer Scope = "customer" // one customer of a commerce tenant (keyed by CRM contact)
	ScopeGuest    Scope = "guest"    // one guest of a stay business
	ScopeHost     Scope = "host"     // one registry host (Hadia)
	ScopeGiver    Scope = "giver"    // one gift giver (Hadia)
	ScopeResident Scope = "resident" // one resident of a property (Maskani)
)

// Valid reports whether s is a known scope.
func (s Scope) Valid() bool {
	switch s {
	case ScopeBusiness, ScopeOutlet, ScopeStaff, ScopeCustomer, ScopeGuest, ScopeHost, ScopeGiver, ScopeResident:
		return true
	}
	return false
}

// Personal reports whether the recap is about one person outside the business. Such a recap
// may be sent to that person, so it must never name anyone else.
func (s Scope) Personal() bool {
	switch s {
	case ScopeCustomer, ScopeGuest, ScopeHost, ScopeGiver, ScopeResident:
		return true
	}
	return false
}

// Kind tells the viewer how to lay a card out.
type Kind string

const (
	KindStat      Kind = "stat"      // one big number
	KindTopList   Kind = "top_list"  // a ranked list
	KindPeak      Kind = "peak"      // the best or busiest moment (a day, an hour, a month)
	KindGrowth    Kind = "growth"    // this year against last year
	KindMilestone Kind = "milestone" // a first, a record or a round number
)

// Item is one row of a ranked list.
type Item struct {
	Label string  `json:"label"`
	Value float64 `json:"value"`
	Unit  string  `json:"unit,omitempty"`
	// Person marks a label that names a person (a cashier, a customer). Personal recaps reject it.
	Person bool `json:"person,omitempty"`
}

// Card is one slide of a recap.
type Card struct {
	Kind      Kind     `json:"kind"`
	Key       string   `json:"key"`
	Source    string   `json:"source"`
	Title     string   `json:"title"`
	Value     float64  `json:"value"`
	Unit      string   `json:"unit,omitempty"`
	Display   string   `json:"display"`
	Label     string   `json:"label,omitempty"`
	Compare   *float64 `json:"compare,omitempty"`
	ChangePct *float64 `json:"change_pct,omitempty"`
	Items     []Item   `json:"items,omitempty"`
	Caption   string   `json:"caption,omitempty"`
}

// Recap is one year in review for one subject.
type Recap struct {
	Contract   int       `json:"contract"`
	Scope      Scope     `json:"scope"`
	SubjectID  string    `json:"subject_id,omitempty"`
	Year       int       `json:"year"`
	Label      string    `json:"label"`
	Locale     string    `json:"locale"`
	Timezone   string    `json:"timezone"`
	PeriodFrom time.Time `json:"period_from"`
	PeriodTo   time.Time `json:"period_to"`
	CoveredTo  time.Time `json:"covered_to"`
	Final      bool      `json:"final"`
	ComputedAt time.Time `json:"computed_at"`
	Version    int       `json:"version"`
	Sources    []string  `json:"sources"`
	// Missing lists sources a combined recap could not include, with the reason, so the
	// viewer can say so instead of showing a silently smaller year.
	Missing []MissingSource `json:"missing,omitempty"`
	Cards   []Card          `json:"cards"`
}

// MissingSource is a service that was left out of a combined recap.
type MissingSource struct {
	Source string `json:"source"`
	Reason string `json:"reason"` // not_on_plan, unavailable, no_activity
}

var (
	// ErrNoActivity means the subject had nothing worth a card in the period.
	ErrNoActivity = errors.New("recap: no activity in the period")
	// ErrBelowThreshold means the subject is under the minimum activity for a personal recap.
	ErrBelowThreshold = errors.New("recap: activity below the minimum for a recap")
)

// Validate checks a recap before it is stored or served.
func (r Recap) Validate() error {
	if !r.Scope.Valid() {
		return fmt.Errorf("recap: unknown scope %q", r.Scope)
	}
	if r.Scope != ScopeBusiness && r.SubjectID == "" {
		return fmt.Errorf("recap: scope %s needs a subject", r.Scope)
	}
	if r.Year < 2000 || r.Year > 9999 {
		return fmt.Errorf("recap: year %d out of range", r.Year)
	}
	if !r.PeriodTo.After(r.PeriodFrom) {
		return errors.New("recap: period end must be after its start")
	}
	if len(r.Cards) == 0 {
		return ErrNoActivity
	}
	for _, c := range r.Cards {
		if c.Key == "" || c.Source == "" {
			return fmt.Errorf("recap: card %q needs a key and a source", c.Key)
		}
		if r.Scope.Personal() {
			for _, it := range c.Items {
				if it.Person {
					return fmt.Errorf("recap: card %q names a person in a personal recap", c.Key)
				}
			}
		}
	}
	return nil
}

// Merge combines recaps of the same subject and year from several services into one,
// keeping each service's cards in the order given and recording the sources left out.
func Merge(parts []Recap, missing []MissingSource) (Recap, error) {
	if len(parts) == 0 {
		return Recap{}, ErrNoActivity
	}
	out := parts[0]
	out.Cards = nil
	out.Sources = nil
	out.Missing = missing
	for _, p := range parts {
		if p.Year != out.Year || p.Scope != out.Scope {
			return Recap{}, fmt.Errorf("recap: cannot merge %s %d with %s %d", p.Scope, p.Year, out.Scope, out.Year)
		}
		out.Final = out.Final && p.Final
		if p.CoveredTo.Before(out.CoveredTo) {
			out.CoveredTo = p.CoveredTo
		}
		if p.ComputedAt.After(out.ComputedAt) {
			out.ComputedAt = p.ComputedAt
		}
		out.Sources = append(out.Sources, p.Sources...)
		out.Cards = append(out.Cards, p.Cards...)
	}
	return out, out.Validate()
}
