package store

import (
	"math"
	"testing"
	"time"
)

func TestEffectiveAccess(t *testing.T) {
	now := time.Date(2026, 11, 8, 0, 0, 0, 0, time.UTC)
	past, future := now.Add(-time.Second), now.Add(time.Second)
	tests := []struct {
		name string
		user User
		want AccessState
	}{
		{"unlimited", User{Enabled: true}, AccessAvailable},
		{"disabled", User{}, AccessDisabled},
		{"deleted", User{DeletedAt: &past}, AccessDeleted},
		{"expired", User{Enabled: true, ExpiresAt: &past}, AccessExpired},
		{"exact expiry", User{Enabled: true, ExpiresAt: &now}, AccessExpired},
		{"future expiry", User{Enabled: true, ExpiresAt: &future}, AccessAvailable},
		{"remaining byte", User{Enabled: true, Quota: 100, Upload: 50, Download: 49}, AccessAvailable},
		{"exact quota", User{Enabled: true, Quota: 100, Upload: 50, Download: 50}, AccessQuotaExhausted},
		{"over quota", User{Enabled: true, Quota: 100, Upload: 101}, AccessQuotaExhausted},
		{"counter overflow", User{Enabled: true, Quota: math.MaxInt64, Upload: math.MaxInt64 - 1, Download: 4}, AccessQuotaExhausted},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.user.AccessState(now); got != tt.want {
				t.Fatalf("got %s want %s", got, tt.want)
			}
		})
	}
	if (Node{Enabled: true, TrafficLimit: 100, Upload: 40, Download: 60}).AccessState() != AccessQuotaExhausted {
		t.Fatal("node quota boundary")
	}
	if (Node{Enabled: true, Upload: math.MaxInt64, Download: 100}).AccessState() != AccessAvailable {
		t.Fatal("unlimited quota")
	}
}
