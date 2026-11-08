package store

import (
	"strings"
	"testing"
)

func TestGiftCodeEntropyAndNormalization(t *testing.T) {
	seen := map[string]bool{}
	for range 100 {
		code, digest, hint, err := newGiftCode()
		if err != nil || len(code) != 42 || seen[code] || strings.Contains(hint, code) {
			t.Fatal("invalid random code")
		}
		seen[code] = true
		for _, variant := range []string{code, strings.ToLower(code), " \n" + strings.ReplaceAll(code, "-", " ") + "\t"} {
			got, valid := giftCodeHash(variant)
			if !valid || got != digest {
				t.Fatal("normalization changed code identity")
			}
		}
	}
	for _, code := range []string{"", strings.Repeat("A", 200), "RC-" + strings.Repeat("0", 32), "RC-" + strings.Repeat("A", 31), "XX-" + strings.Repeat("A", 32), "ＲＣ-" + strings.Repeat("A", 32)} {
		if _, valid := giftCodeHash(code); valid {
			t.Fatal("invalid format accepted")
		}
	}
}
