package backend

import "testing"

func TestCalculateVoucherDiscount(t *testing.T) {
	pct := Voucher{Type: "PERCENTAGE", Value: 20, MaxDiscount: 15000}
	if got := calculateVoucherDiscount(pct, 100000); got != 15000 {
		t.Fatalf("percentage cap: got %d, want 15000", got)
	}
	fixed := Voucher{Type: "FIXED_AMOUNT", Value: 25000}
	if got := calculateVoucherDiscount(fixed, 10000); got != 10000 {
		t.Fatalf("fixed discount must not exceed eligible subtotal: got %d", got)
	}
}
