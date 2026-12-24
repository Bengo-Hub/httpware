package recap

import (
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/Bengo-Hub/httpware/money"
)

// Builder assembles one service's recap. It drops empty and zero cards, so a recap never
// shows "0 orders", and it refuses a personal recap under the minimum activity.
type Builder struct {
	r        Recap
	s        Settings
	source   string
	activity float64
	min      float64
}

// NewBuilder starts a recap of one subject for one window.
func NewBuilder(scope Scope, subjectID, source string, w Window, s Settings) *Builder {
	return &Builder{
		s:      s,
		source: source,
		r: Recap{
			Contract:   ContractVersion,
			Scope:      scope,
			SubjectID:  subjectID,
			Year:       w.Year,
			Label:      s.Label,
			Locale:     s.Locale,
			Timezone:   s.Timezone,
			PeriodFrom: w.From,
			PeriodTo:   w.To,
			CoveredTo:  w.CoveredTo,
			Final:      w.Final,
			Version:    1,
			Sources:    []string{source},
		},
	}
}

// Require sets the activity measure and its minimum (for example visits against
// min_customer_visits). Build fails with ErrBelowThreshold when activity < min.
func (b *Builder) Require(activity, min float64) *Builder {
	b.activity, b.min = activity, min
	return b
}

func (b *Builder) add(kind Kind, key string, value float64, unit, label string) *Card {
	c := Card{Kind: kind, Key: key, Source: b.source, Value: value, Unit: unit, Label: label}
	c.Display = FormatValue(value, unit)
	b.r.Cards = append(b.r.Cards, c)
	return &b.r.Cards[len(b.r.Cards)-1]
}

// Stat adds a single-number card; a zero or negative value adds nothing.
func (b *Builder) Stat(key string, value float64, unit string) *Builder {
	if value > 0 {
		b.add(KindStat, key, value, unit, "")
	}
	return b
}

// Peak adds a best-moment card (a day, an hour, a month); it needs a label and a value.
func (b *Builder) Peak(key, label string, value float64, unit string) *Builder {
	if label != "" && value > 0 {
		b.add(KindPeak, key, value, unit, label)
	}
	return b
}

// Milestone adds a first or a record (a first visit date, the 1,000th order).
func (b *Builder) Milestone(key, label string, value float64, unit string) *Builder {
	if label != "" {
		b.add(KindMilestone, key, value, unit, label)
	}
	return b
}

// Growth adds a this-year-against-last-year card. It is skipped without a real comparison
// (nothing last year), so it never claims an invented "100% more".
func (b *Builder) Growth(key string, value, compare float64, unit string) *Builder {
	if value <= 0 || compare <= 0 {
		return b
	}
	pct := math.Round((value-compare)/compare*1000) / 10
	if math.Abs(pct) < 0.5 {
		// A flat year has no story to tell and "the same than" reads badly; leave it out.
		return b
	}
	c := b.add(KindGrowth, key, value, unit, "")
	cmp := compare
	c.Compare, c.ChangePct = &cmp, &pct
	return b
}

// Top adds a ranked list, keeping positive rows up to the settings' list size.
func (b *Builder) Top(key, unit string, items []Item) *Builder {
	kept := make([]Item, 0, len(items))
	for _, it := range items {
		if it.Value > 0 && strings.TrimSpace(it.Label) != "" {
			if it.Unit == "" {
				it.Unit = unit
			}
			kept = append(kept, it)
		}
		if len(kept) == b.s.TopListSize {
			break
		}
	}
	if len(kept) == 0 {
		return b
	}
	c := b.add(KindTopList, key, kept[0].Value, unit, kept[0].Label)
	c.Items = kept
	return b
}

// Build finishes the recap: it words every card, stamps the time and validates the result.
func (b *Builder) Build(now time.Time) (Recap, error) {
	if b.min > 0 && b.activity < b.min {
		return Recap{}, ErrBelowThreshold
	}
	year := strconv.Itoa(b.r.Year)
	for i := range b.r.Cards {
		c := &b.r.Cards[i]
		cp := CopyFor(c.Key, b.r.Locale)
		vals := map[string]string{"display": c.Display, "label": c.Label, "year": year}
		if c.ChangePct != nil {
			vals["change"] = ChangeText(*c.ChangePct, b.r.Locale)
		}
		c.Title = Fill(cp.Title, vals)
		c.Caption = Fill(cp.Caption, vals)
	}
	b.r.ComputedAt = now.UTC()
	if err := b.r.Validate(); err != nil {
		return Recap{}, err
	}
	return b.r, nil
}

// FormatValue renders a value for a card: a currency code gets its minor units and grouping
// ("KES 1,250,000"), "%" a percentage, anything else a grouped count.
func FormatValue(v float64, unit string) string {
	switch {
	case isCurrency(unit):
		dp := money.Places(unit)
		r := money.Round(v, dp)
		if r == math.Trunc(r) {
			dp = 0
		}
		return unit + " " + group(strconv.FormatFloat(r, 'f', dp, 64))
	case unit == "%":
		return strconv.FormatFloat(math.Round(v*10)/10, 'f', -1, 64) + "%"
	case v == math.Trunc(v):
		return group(strconv.FormatFloat(v, 'f', 0, 64))
	default:
		return group(strconv.FormatFloat(math.Round(v*10)/10, 'f', 1, 64))
	}
}

// ChangeText words a growth percentage ("12% more", "asilimia 12 zaidi").
func ChangeText(pct float64, locale string) string {
	n := strconv.FormatFloat(math.Abs(pct), 'f', -1, 64)
	switch {
	case pct > 0 && locale == "sw":
		return "asilimia " + n + " zaidi"
	case pct < 0 && locale == "sw":
		return "asilimia " + n + " chini"
	case locale == "sw":
		return "sawa"
	case pct > 0:
		return n + "% more"
	case pct < 0:
		return n + "% less"
	}
	return "the same"
}

func isCurrency(unit string) bool {
	if len(unit) != 3 {
		return false
	}
	for _, r := range unit {
		if r < 'A' || r > 'Z' {
			return false
		}
	}
	return true
}

func group(s string) string {
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	intPart, frac, hasFrac := strings.Cut(s, ".")
	var b strings.Builder
	for i, r := range intPart {
		if i > 0 && (len(intPart)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	out := b.String()
	if hasFrac {
		out += "." + frac
	}
	if neg {
		out = "-" + out
	}
	return out
}
