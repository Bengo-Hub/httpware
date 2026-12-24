package recap

import (
	"strings"
	"sync"
)

// Copy is the fixed wording of one card in one language. Placeholders: {display} (the
// formatted value), {label} (a day, an item, a month), {change} (the growth, e.g. "12% more")
// and {year}.
type Copy struct {
	Title   string
	Caption string
}

var (
	copyMu sync.RWMutex
	copies = map[string]map[string]Copy{} // key -> locale -> copy
)

// RegisterCopy adds or replaces the wording of a card key. Services call it from init for
// their own keys; the shared keys below are registered here so every service words them alike.
func RegisterCopy(key string, en, sw Copy) {
	copyMu.Lock()
	defer copyMu.Unlock()
	copies[key] = map[string]Copy{"en": en, "sw": sw}
}

// CopyFor returns the wording of key in locale, falling back to English, then to the key.
func CopyFor(key, locale string) Copy {
	copyMu.RLock()
	defer copyMu.RUnlock()
	if byLocale, ok := copies[key]; ok {
		if c, ok := byLocale[locale]; ok && c.Title != "" {
			return c
		}
		if c, ok := byLocale["en"]; ok {
			return c
		}
	}
	return Copy{Title: strings.ReplaceAll(key, "_", " ")}
}

// Fill replaces the placeholders in s.
func Fill(s string, vals map[string]string) string {
	for k, v := range vals {
		s = strings.ReplaceAll(s, "{"+k+"}", v)
	}
	return s
}

func init() {
	shared := []struct {
		key    string
		en, sw Copy
	}{
		{"revenue", Copy{"Total sales", "You sold {display} in {year}."}, Copy{"Mauzo yote", "Uliuza {display} mwaka {year}."}},
		{"orders", Copy{"Orders", "{display} orders served."}, Copy{"Oda", "Oda {display} zilihudumiwa."}},
		{"avg_ticket", Copy{"Average sale", "The average sale was {display}."}, Copy{"Wastani wa mauzo", "Wastani wa kila mauzo ulikuwa {display}."}},
		{"best_day", Copy{"Best day", "{label} was the biggest day: {display}."}, Copy{"Siku bora", "{label} ndiyo ilikuwa siku kubwa zaidi: {display}."}},
		{"best_month", Copy{"Best month", "{label} led the year with {display}."}, Copy{"Mwezi bora", "{label} uliongoza mwaka kwa {display}."}},
		{"busiest_hour", Copy{"Busiest hour", "Most sales came between {label}."}, Copy{"Saa yenye shughuli nyingi", "Mauzo mengi yalikuja kati ya {label}."}},
		{"busiest_weekday", Copy{"Busiest day of the week", "{label} was the busiest day of the week."}, Copy{"Siku ya wiki yenye shughuli", "{label} ndiyo siku yenye shughuli nyingi zaidi."}},
		{"top_items", Copy{"Top sellers", "The items people came back for."}, Copy{"Vinavyouzwa zaidi", "Bidhaa ambazo watu walirudi kununua."}},
		{"top_category", Copy{"Top category", "{label} sold the most: {display}."}, Copy{"Kundi bora", "{label} liliuza zaidi: {display}."}},
		{"new_customers", Copy{"New customers", "{display} new customers joined."}, Copy{"Wateja wapya", "Wateja wapya {display} walijiunga."}},
		{"returning_customers", Copy{"Returning customers", "{display} customers came back more than once."}, Copy{"Wateja waliorudi", "Wateja {display} walirudi zaidi ya mara moja."}},
		{"growth_revenue", Copy{"Against last year", "Sales were {change} than the same days last year."}, Copy{"Ukilinganisha na mwaka jana", "Mauzo yalikuwa {change} kuliko siku hizo mwaka jana."}},
		{"visits", Copy{"Your visits", "You visited {display} times in {year}."}, Copy{"Ziara zako", "Ulitutembelea mara {display} mwaka {year}."}},
		{"spend", Copy{"Your total", "You spent {display} with us."}, Copy{"Jumla yako", "Ulitumia {display} kwetu."}},
		{"favourite_item", Copy{"Your favourite", "{label} was your top pick, {display} times."}, Copy{"Unachopenda zaidi", "{label} ndicho ulichochagua zaidi, mara {display}."}},
		{"favourite_time", Copy{"Your usual time", "You usually came by between {label}."}, Copy{"Muda wako wa kawaida", "Kwa kawaida ulikuja kati ya {label}."}},
		{"first_visit", Copy{"Where it started", "Your first visit this year was on {label}."}, Copy{"Ilipoanzia", "Ziara yako ya kwanza mwaka huu ilikuwa {label}."}},
		{"points_earned", Copy{"Points earned", "You earned {display} loyalty points."}, Copy{"Pointi ulizopata", "Ulipata pointi {display} za uaminifu."}},
		{"staff_orders", Copy{"Your sales", "You rang up {display} orders."}, Copy{"Mauzo yako", "Uliuza oda {display}."}},
		{"staff_revenue", Copy{"Your total", "Your sales came to {display}."}, Copy{"Jumla yako", "Mauzo yako yalifika {display}."}},
		{"staff_top_item", Copy{"Your top seller", "You sold {label} the most: {display}."}, Copy{"Uliuza zaidi", "Uliuza {label} zaidi: {display}."}},
		{"staff_shifts", Copy{"Shifts", "You worked {display} shifts."}, Copy{"Zamu", "Ulifanya zamu {display}."}},
	}
	for _, c := range shared {
		RegisterCopy(c.key, c.en, c.sw)
	}
}
