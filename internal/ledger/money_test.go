package ledger

import "testing"

func TestParseDecimal(t *testing.T) {
	cases := []struct {
		in     string
		places int
		want   int64
		bad    bool
	}{
		{"2425", 2, 242500, false},
		{"2,425.5", 2, 242550, false},
		{"₹ 1,23,456.78", 2, 12345678, false},
		{".5", 2, 50, false},
		{"5.", 2, 500, false},
		{"0", 2, 0, false},
		{"1500.125", 3, 1500125, false},
		{"1.234", 2, 0, true},
		{"-5", 2, 0, true},
		{"1e3", 2, 0, true},
		{"", 2, 0, true},
		{".", 2, 0, true},
		{"12.3.4", 2, 0, true},
		{"abc", 2, 0, true},
		{"9999999999999999", 2, 0, true},
	}
	for _, c := range cases {
		got, err := ParseDecimal(c.in, c.places)
		if c.bad {
			if err == nil {
				t.Errorf("ParseDecimal(%q) = %d, want an error", c.in, got)
			}
			continue
		}
		if err != nil || got != c.want {
			t.Errorf("ParseDecimal(%q, %d) = %d, %v; want %d", c.in, c.places, got, err, c.want)
		}
	}
}

func TestParseBounds(t *testing.T) {
	if _, err := ParsePercent("100.01"); err == nil {
		t.Error("a percentage over 100 was accepted")
	}
	if v, err := ParsePercent("2.5"); err != nil || v != 250 {
		t.Errorf("ParsePercent(2.5) = %d, %v", v, err)
	}
	if _, err := ParseKg("1000000.001"); err == nil {
		t.Error("a weight over the bound was accepted")
	}
	if _, err := ParseRupees("10000000000.01"); err == nil {
		t.Error("an amount over the bound was accepted")
	}
}

func TestMulDivRoundsHalfAwayFromZero(t *testing.T) {
	cases := []struct{ a, b, c, want int64 }{
		{3637500, 250, 10000, 90938}, // 909.375 → 909.38
		{3637500, 100, 10000, 36375},
		{1, 1, 2, 1},
		{1, 1, 3, 0},
		{-1, 1, 2, -1},
		{-3637500, 250, 10000, -90938},
	}
	for _, c := range cases {
		if got := mulDiv(c.a, c.b, c.c); got != c.want {
			t.Errorf("mulDiv(%d,%d,%d) = %d, want %d", c.a, c.b, c.c, got, c.want)
		}
	}
}

func TestSaleValue(t *testing.T) {
	// 1,500 kg = 15 quintals at ₹2,425 a quintal = ₹36,375.
	if got := SaleValue(1_500_000, 242500); got != 3637500 {
		t.Errorf("SaleValue = %d, want 3637500", got)
	}
	// 12.345 kg at ₹1,999.99/qtl = ₹246.898... → ₹246.90
	if got := SaleValue(12345, 199999); got != 24690 {
		t.Errorf("SaleValue = %d, want 24690", got)
	}
	// the largest lot the ledger accepts does not overflow
	if got := SaleValue(MaxGrams, MaxRate); got != 1_000_000_000_000 {
		t.Errorf("SaleValue at the bounds = %d", got)
	}
}

func TestFormatting(t *testing.T) {
	rupees := map[int64]string{0: "0.00", 5: "0.05", 100: "1.00", 99999: "999.99",
		100000: "1,000.00", 12345678: "1,23,456.78", 1234567890: "1,23,45,678.90", -90938: "-909.38"}
	for in, want := range rupees {
		if got := FormatRupees(in); got != want {
			t.Errorf("FormatRupees(%d) = %q, want %q", in, got, want)
		}
	}
	kg := map[int64]string{1_500_000: "1,500", 12345: "12.345", 500: "0.5", 2_500_250: "2,500.25"}
	for in, want := range kg {
		if got := FormatKg(in); got != want {
			t.Errorf("FormatKg(%d) = %q, want %q", in, got, want)
		}
	}
	if got := FormatPercent(250); got != "2.5" {
		t.Errorf("FormatPercent(250) = %q", got)
	}
	if got := FormatPercent(85); got != "0.85" {
		t.Errorf("FormatPercent(85) = %q", got)
	}
}

func TestDates(t *testing.T) {
	if d, err := ParseDate(" 2026-04-02 "); err != nil || d != "2026-04-02" {
		t.Errorf("ParseDate = %q, %v", d, err)
	}
	for _, bad := range []string{"2026-02-30", "02/04/2026", "", "2026-4-2"} {
		if _, err := ParseDate(bad); err == nil {
			t.Errorf("ParseDate(%q) accepted", bad)
		}
	}
	if got := AddDays("2026-02-25", 7); got != "2026-03-04" {
		t.Errorf("AddDays = %q", got)
	}
	if got := DaysBetween("2026-04-09", "2026-04-20"); got != 11 {
		t.Errorf("DaysBetween = %d", got)
	}
}
