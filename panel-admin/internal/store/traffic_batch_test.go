package store

import "testing"

func TestBillingIndependentOfChunkingAndRateChanges(t *testing.T) {
	for _, rate := range []int64{1, 500, 1000, 1500, 1999, 100000} {
		total, carry := int64(0), int64(0)
		for range 1001 {
			b, next, err := billBytes(1, rate, carry)
			if err != nil {
				t.Fatal(err)
			}
			total += b
			carry = next
		}
		combined, combinedCarry, err := billBytes(1001, rate, 0)
		if err != nil || total != combined || carry != combinedCarry {
			t.Fatal(rate, total, combined, carry, combinedCarry)
		}
	}
	a, carry, _ := billBytes(1, 1500, 0)
	b, carry, _ := billBytes(1, 500, carry)
	if a+b != 2 || carry != 0 {
		t.Fatal("fraction lost on rate change", a, b, carry)
	}
	for _, input := range [][3]int64{{-1, 1000, 0}, {1, 100001, 0}, {1, 1000, -501}, {1, 1000, 500}} {
		if _, _, err := billBytes(input[0], input[1], input[2]); err == nil {
			t.Fatal("invalid input accepted")
		}
	}
}
