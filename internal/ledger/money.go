package ledger

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Every amount in this package is an exact integer: money in paise, weight in
// grams, a percentage in basis points (hundredths of a per cent). Nothing is
// ever held in a binary float, so a commission of 2.5 per cent on ₹1,23,456.78
// comes out the same to the paisa every time it is worked out.

// GramsPerQuintal is the mandi trading unit: rates are quoted in rupees per
// quintal of 100 kg.
const GramsPerQuintal = 100_000

// Bounds that keep every multiplication well inside int64. A single lot of a
// thousand tonnes at ₹10 lakh a quintal is far beyond any real mandi trade.
const (
	MaxGrams  = 1_000_000_000     // 1,000 tonnes
	MaxRate   = 100_000_000       // ₹10,00,000 a quintal, in paise
	MaxAmount = 1_000_000_000_000 // ₹1,000 crore, in paise
	MaxBps    = 10_000            // 100 per cent
	MaxBags   = 1_000_000
)

// ParseDecimal reads a non-negative decimal written by a person — "1,250.5",
// "2.5", "40" — into an integer scaled by 10^places, exactly. Indian digit
// grouping commas and spaces are ignored. More decimal places than the unit
// carries is refused rather than rounded, so a typed figure is never silently
// changed.
func ParseDecimal(raw string, places int) (int64, error) {
	s := strings.NewReplacer(",", "", " ", "", "₹", "").Replace(strings.TrimSpace(raw))
	if s == "" {
		return 0, errors.New("a number is needed")
	}
	whole, frac, hasPoint := strings.Cut(s, ".")
	if whole == "" && (!hasPoint || frac == "") {
		return 0, fmt.Errorf("%q is not a number", raw)
	}
	if len(frac) > places {
		return 0, fmt.Errorf("%q has more than %d decimal places", raw, places)
	}
	for _, part := range []string{whole, frac} {
		for _, r := range part {
			if r < '0' || r > '9' {
				return 0, fmt.Errorf("%q is not a plain non-negative number", raw)
			}
		}
	}
	if len(whole) > 15 {
		return 0, fmt.Errorf("%q is too large", raw)
	}
	frac += strings.Repeat("0", places-len(frac))
	value, err := strconv.ParseInt(whole+frac, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%q is not a number", raw)
	}
	return value, nil
}

// ParseRupees reads an amount in rupees into paise.
func ParseRupees(raw string) (int64, error) {
	v, err := ParseDecimal(raw, 2)
	if err != nil {
		return 0, err
	}
	if v > MaxAmount {
		return 0, fmt.Errorf("₹%s is larger than this ledger accepts", raw)
	}
	return v, nil
}

// ParseKg reads a weight in kilograms (up to three decimals) into grams.
func ParseKg(raw string) (int64, error) {
	v, err := ParseDecimal(raw, 3)
	if err != nil {
		return 0, err
	}
	if v > MaxGrams {
		return 0, fmt.Errorf("%s kg is larger than this ledger accepts", raw)
	}
	return v, nil
}

// ParsePercent reads a percentage (up to two decimals) into basis points.
func ParsePercent(raw string) (int64, error) {
	v, err := ParseDecimal(raw, 2)
	if err != nil {
		return 0, err
	}
	if v > MaxBps {
		return 0, fmt.Errorf("%s%% is more than 100 per cent", raw)
	}
	return v, nil
}

// mulDiv returns a*b/c rounded half away from zero. Callers keep a*b inside
// int64 through the Max bounds above.
func mulDiv(a, b, c int64) int64 {
	p := a * b
	if p < 0 {
		return -((-p + c/2) / c)
	}
	return (p + c/2) / c
}

// SaleValue is the value of a lot: weight times the rate per quintal, rounded
// to the paisa.
func SaleValue(grams, ratePerQtl int64) int64 {
	return mulDiv(grams, ratePerQtl, GramsPerQuintal)
}

// FormatRupees writes paise as Indian-grouped rupees: 123456789 → "12,34,567.89".
func FormatRupees(paise int64) string {
	sign := ""
	if paise < 0 {
		sign = "-"
		paise = -paise
	}
	return fmt.Sprintf("%s%s.%02d", sign, groupIndian(paise/100), paise%100)
}

// FormatKg writes grams as kilograms, trimming needless decimals.
func FormatKg(grams int64) string {
	sign := ""
	if grams < 0 {
		sign = "-"
		grams = -grams
	}
	out := sign + groupIndian(grams/1000)
	if rest := grams % 1000; rest != 0 {
		out += strings.TrimRight(fmt.Sprintf(".%03d", rest), "0")
	}
	return out
}

// FormatPercent writes basis points as a percentage: 250 → "2.5".
func FormatPercent(bps int64) string {
	out := strconv.FormatInt(bps/100, 10)
	if rest := bps % 100; rest != 0 {
		out += strings.TrimRight(fmt.Sprintf(".%02d", rest), "0")
	}
	return out
}

// groupIndian groups digits the Indian way: the last three, then pairs.
func groupIndian(n int64) string {
	s := strconv.FormatInt(n, 10)
	if len(s) <= 3 {
		return s
	}
	head, tail := s[:len(s)-3], s[len(s)-3:]
	var parts []string
	for len(head) > 2 {
		parts = append([]string{head[len(head)-2:]}, parts...)
		head = head[:len(head)-2]
	}
	parts = append([]string{head}, parts...)
	return strings.Join(parts, ",") + "," + tail
}

// ParseDate checks an ISO date (YYYY-MM-DD). Dates are kept as strings in that
// form, so they sort and compare correctly as plain text.
func ParseDate(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return "", fmt.Errorf("%q is not a date in the form YYYY-MM-DD", raw)
	}
	return t.Format(time.DateOnly), nil
}

// AddDays moves an ISO date by n days. The date must already be valid.
func AddDays(date string, n int) string {
	t, _ := time.Parse(time.DateOnly, date)
	return t.AddDate(0, 0, n).Format(time.DateOnly)
}

// DaysBetween counts whole days from a to b (positive when b is later).
func DaysBetween(a, b string) int {
	ta, _ := time.Parse(time.DateOnly, a)
	tb, _ := time.Parse(time.DateOnly, b)
	return int(tb.Sub(ta).Hours() / 24)
}

// Today is the local calendar date.
func Today() string { return time.Now().Format(time.DateOnly) }
