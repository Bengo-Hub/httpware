package recap

import (
	"fmt"
	"strconv"
	"time"
)

// Labels for peak and milestone cards (a month, a day of the week, an hour, a date), in the
// recap's locale, so every service names them alike. An unknown locale falls back to English.

var monthNames = map[string][12]string{
	"en": {"January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"},
	"sw": {"Januari", "Februari", "Machi", "Aprili", "Mei", "Juni", "Julai", "Agosti", "Septemba", "Oktoba", "Novemba", "Desemba"},
}

// Indexed by time.Weekday, so Sunday comes first.
var weekdayNames = map[string][7]string{
	"en": {"Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"},
	"sw": {"Jumapili", "Jumatatu", "Jumanne", "Jumatano", "Alhamisi", "Ijumaa", "Jumamosi"},
}

var andWord = map[string]string{"en": "and", "sw": "na"}

func pick[T any](m map[string]T, locale string) T {
	if v, ok := m[locale]; ok {
		return v
	}
	return m["en"]
}

// MonthLabel names a month ("March", "Machi").
func MonthLabel(m time.Month, locale string) string {
	if m < time.January || m > time.December {
		return ""
	}
	return pick(monthNames, locale)[m-1]
}

// WeekdayLabel names a day of the week ("Friday", "Ijumaa").
func WeekdayLabel(d time.Weekday, locale string) string {
	if d < time.Sunday || d > time.Saturday {
		return ""
	}
	return pick(weekdayNames, locale)[d]
}

// HourLabel words the one-hour slot that starts at hour (0 to 23) on the 24-hour clock, for
// the "between {label}" captions: "18:00 and 19:00", "18:00 na 19:00". The 24-hour clock is
// used in Swahili too, since the Swahili clock counts from 07:00 and would mislead here.
func HourLabel(hour int, locale string) string {
	if hour < 0 || hour > 23 {
		return ""
	}
	return fmt.Sprintf("%02d:00 %s %02d:00", hour, pick(andWord, locale), (hour+1)%24)
}

// DateLabel names a day of the year ("3 March", "3 Machi").
func DateLabel(t time.Time, locale string) string {
	if t.IsZero() {
		return ""
	}
	return strconv.Itoa(t.Day()) + " " + MonthLabel(t.Month(), locale)
}
