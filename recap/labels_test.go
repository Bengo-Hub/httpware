package recap

import (
	"testing"
	"time"
)

func TestLabels(t *testing.T) {
	cases := []struct{ got, want string }{
		{MonthLabel(time.March, "en"), "March"},
		{MonthLabel(time.March, "sw"), "Machi"},
		{MonthLabel(time.March, "fr"), "March"},
		{MonthLabel(0, "en"), ""},
		{WeekdayLabel(time.Friday, "en"), "Friday"},
		{WeekdayLabel(time.Sunday, "sw"), "Jumapili"},
		{HourLabel(18, "en"), "18:00 and 19:00"},
		{HourLabel(23, "sw"), "23:00 na 00:00"},
		{HourLabel(24, "en"), ""},
		{DateLabel(time.Date(2026, time.March, 3, 10, 0, 0, 0, time.UTC), "sw"), "3 Machi"},
		{DateLabel(time.Time{}, "en"), ""},
	}
	for i, c := range cases {
		if c.got != c.want {
			t.Errorf("case %d: got %q, want %q", i, c.got, c.want)
		}
	}
}
