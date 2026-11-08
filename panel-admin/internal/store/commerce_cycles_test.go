package store

import (
	"testing"
	"time"
)

func TestCalendarTermsAndResetAnchor(t *testing.T) {
	anchor := time.Date(2028, 1, 31, 12, 30, 0, 0, time.UTC)
	if got := AddTerm(anchor, 1, 0); got.Day() != 29 || got.Month() != time.February {
		t.Fatal(got)
	}
	s := UserService{StartedAt: anchor, ResetUnit: "month", ResetEvery: 1}
	if got := cycleAt(s, 2); got.Month() != time.March || got.Day() != 31 {
		t.Fatal("month end drift", got)
	}
	if got := cycleIndex(s, time.Date(2028, 4, 30, 12, 30, 0, 0, time.UTC)); got != 3 {
		t.Fatal("boundary", got)
	}
	if got := cycleIndex(s, time.Date(2028, 4, 30, 12, 29, 0, 0, time.UTC)); got != 2 {
		t.Fatal("early reset", got)
	}
	s.ResetUnit, s.ResetEvery = "day", 7
	if got := cycleIndex(s, anchor.AddDate(0, 0, 70)); got != 10 {
		t.Fatal("missed periods", got)
	}
}
