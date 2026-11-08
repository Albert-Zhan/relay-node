package otp

import (
	"encoding/base32"
	"testing"
	"time"
)

func TestRFC6238AndReplay(t *testing.T) {
	key := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString([]byte("12345678901234567890"))
	for at, want := range map[int64]string{59: "94287082", 1111111109: "07081804", 1111111111: "14050471", 1234567890: "89005924", 2000000000: "69279037", 20000000000: "65353130"} {
		got, err := Code(key, at/30, 8)
		if err != nil || got != want {
			t.Fatal(at, got, err)
		}
	}
	now := time.Unix(1234567890, 0)
	code, _ := Code(key, now.Unix()/30, 6)
	step, ok := Verify(key, code, now, -1)
	if !ok {
		t.Fatal("valid code rejected")
	}
	if _, ok = Verify(key, code, now, step); ok {
		t.Fatal("replay accepted")
	}
	if _, ok = Verify(key, code, now.Add(2*time.Minute), -1); ok {
		t.Fatal("expired code accepted")
	}
}
