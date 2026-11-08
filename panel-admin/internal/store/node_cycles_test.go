package store

import (
	"testing"
	"time"
)

func TestNodeMonthlyBoundaries(t *testing.T) {
	for _, tc := range []struct {
		from, want string
		day        int
	}{{"2027-01-31T10:00:00Z", "2027-02-28T00:00:00Z", 31}, {"2028-01-31T10:00:00Z", "2028-02-29T00:00:00Z", 31}, {"2028-02-29T00:00:00Z", "2028-03-31T00:00:00Z", 31}, {"2027-12-31T12:00:00Z", "2028-01-15T00:00:00Z", 15}} {
		at, _ := time.Parse(time.RFC3339, tc.from)
		if got := NextNodeReset(at, tc.day).Format(time.RFC3339); got != tc.want {
			t.Fatal(tc, got)
		}
	}
}
func TestRegistrationDomainBoundaries(t *testing.T) {
	p := RegistrationPolicy{DomainMode: "deny", Domains: []string{"example.com"}}
	for email, want := range map[string]bool{"a@example.com": false, "a@sub.example.com": false, "a@example.com.evil": true, "a@notexample.com": true} {
		if p.Allows(email) != want {
			t.Fatal(email)
		}
	}
	for _, d := range []string{"*.example.com", "x@example.com", "https://example.com", "a..com", "-x.com"} {
		if _, err := Domain(d); err == nil {
			t.Fatal(d)
		}
	}
}
