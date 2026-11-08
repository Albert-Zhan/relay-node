package store

import (
	"testing"
	"time"
)

func TestBillingPolicyBoundariesTimezoneAndCurve(t *testing.T) {
	p := NodeBillingPolicy{BaseRateMillis: 1500, Timezone: "Asia/Shanghai", Periods: []RatePeriod{{Days: []int{1}, StartMinute: 0, EndMinute: 480, RateMillis: 500}}}
	if err := ValidateBillingPolicy(p); err != nil {
		t.Fatal(err)
	}
	loc, _ := time.LoadLocation(p.Timezone)
	for _, test := range []struct {
		at   time.Time
		want int64
	}{{time.Date(2026, 11, 9, 0, 0, 0, 0, loc), 500}, {time.Date(2026, 11, 9, 7, 59, 59, 0, loc), 500}, {time.Date(2026, 11, 9, 8, 0, 0, 0, loc), 1500}, {time.Date(2026, 11, 10, 1, 0, 0, 0, loc), 1500}} {
		got, err := p.RateAt(test.at.UTC())
		if err != nil || got != test.want {
			t.Fatal(test.at, got, err)
		}
	}
	curve := p.Curve()
	if len(curve) != 7 || len(curve[1].Segments) != 2 || curve[1].Segments[0].EndMinute != 480 || curve[1].Segments[1].RateMillis != 1500 {
		t.Fatal(curve)
	}
	for _, d := range curve {
		end := 0
		for _, segment := range d.Segments {
			if segment.StartMinute != end {
				t.Fatal("curve has a gap")
			}
			end = segment.EndMinute
		}
		if end != 1440 {
			t.Fatal("curve does not cover the day")
		}
	}
	p.Timezone = "America/New_York"
	p.Periods = []RatePeriod{{Days: []int{0}, StartMinute: 60, EndMinute: 120, RateMillis: 500}}
	for _, stamp := range []string{"2026-11-01T05:30:00Z", "2026-11-01T06:30:00Z"} {
		at, _ := time.Parse(time.RFC3339, stamp)
		got, err := p.RateAt(at)
		if err != nil || got != 500 {
			t.Fatal("repeated DST hour uses local clock", stamp, got, err)
		}
	}
}
func TestBillingPolicyRejectsAmbiguousPeriods(t *testing.T) {
	base := NodeBillingPolicy{BaseRateMillis: 1000, Timezone: "UTC"}
	for _, periods := range [][]RatePeriod{{{Days: []int{1}, StartMinute: 60, EndMinute: 60, RateMillis: 1000}}, {{Days: []int{1, 1}, EndMinute: 60, RateMillis: 1000}}, {{Days: []int{7}, EndMinute: 60, RateMillis: 1000}}, {{Days: []int{1}, EndMinute: 60, RateMillis: 0}}, {{Days: []int{1}, EndMinute: 120, RateMillis: 500}, {Days: []int{1}, StartMinute: 119, EndMinute: 180, RateMillis: 2000}}} {
		p := base
		p.Periods = periods
		if ValidateBillingPolicy(p) == nil {
			t.Fatal("invalid periods accepted", periods)
		}
	}
	for _, zone := range []string{"Local", "", "../UTC", "Not/A_Zone"} {
		p := base
		p.Timezone = zone
		if ValidateBillingPolicy(p) == nil {
			t.Fatal("invalid timezone accepted", zone)
		}
	}
}
