package store

import (
	"golang.org/x/crypto/bcrypt"
	"strings"
	"testing"
)

func TestPortalAccountInput(t *testing.T) {
	for _, bad := range []string{"", "a", "Name <a@example.com>", "a@example.com\nBcc:b@example.com", "中文@example.com", "a b@example.com", strings.Repeat("a", 255) + "@example.com"} {
		if _, err := NormalizeEmail(bad); err == nil {
			t.Errorf("accepted email %q", bad)
		}
	}
	if got, err := NormalizeEmail(" A@Example.COM "); err != nil || got != "a@example.com" {
		t.Fatalf("normalize %q %v", got, err)
	}
	for _, bad := range []string{strings.Repeat("a", 11), strings.Repeat("a", 73), strings.Repeat("密", 25)} {
		if _, err := PortalPasswordHash(bad); err == nil {
			t.Fatal("accepted invalid byte length")
		}
	}
	hash, err := PortalPasswordHash("portal-test-password")
	if err != nil || bcrypt.CompareHashAndPassword([]byte(hash), []byte("portal-test-password")) != nil {
		t.Fatal("password hash invalid")
	}
}
