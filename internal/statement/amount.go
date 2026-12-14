package statement

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// ParseAmount reads an amount as banks write it into cents, in either
// notation: -1.234,56 or -1,234.56, with or without a currency symbol or
// code, a plus sign, a trailing minus (12,50-) or parentheses for negatives.
// When both '.' and ',' occur, the last is the decimal point. When one occurs
// more than once, it groups thousands. When one occurs once, it is the
// decimal point unless exactly three digits follow, as money has at most two
// decimals: 1,23 is 1.23, 1,234 is 1234.
func ParseAmount(s string) (int64, error) {
	orig := s
	s = strings.TrimSpace(s)
	neg := false
	if strings.HasPrefix(s, "(") && strings.HasSuffix(s, ")") {
		neg, s = true, s[1:len(s)-1]
	}
	if strings.HasSuffix(s, "-") {
		neg, s = true, strings.TrimSuffix(s, "-")
	}
	// Keep digits, separators and a sign; drop symbols, codes and spaces
	// (including thin and non-breaking spaces used to group thousands).
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9', r == '.', r == ',':
			b.WriteRune(r)
		case r == '-' || r == '−':
			neg = !neg
		}
	}
	s = b.String()
	if s == "" || strings.Trim(s, ".,") == "" {
		return 0, fmt.Errorf("unrecognised amount %q", orig)
	}
	dot, comma := strings.Count(s, "."), strings.Count(s, ",")
	switch {
	case dot > 0 && comma > 0:
		dec, group := ",", "."
		if strings.LastIndex(s, ".") > strings.LastIndex(s, ",") {
			dec, group = ".", ","
		}
		s = strings.Replace(strings.ReplaceAll(s, group, ""), dec, ".", 1)
	case dot+comma > 1:
		s = strings.NewReplacer(".", "", ",", "").Replace(s)
	case dot+comma == 1:
		i := strings.IndexAny(s, ".,")
		if len(s)-i-1 == 3 {
			s = s[:i] + s[i+1:]
		} else {
			s = s[:i] + "." + s[i+1:]
		}
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, fmt.Errorf("unrecognised amount %q", orig)
	}
	c := int64(math.Round(f * 100))
	if neg {
		c = -c
	}
	return c, nil
}

// parseDecimal reads a machine-written amount such as 1234.5 (XML, OFX) or
// 1234,5 (MT940), whose only separator is the decimal point.
func parseDecimal(s string) (int64, error) {
	t := strings.Replace(strings.TrimSpace(s), ",", ".", 1)
	f, err := strconv.ParseFloat(t, 64)
	if err != nil {
		return 0, fmt.Errorf("unrecognised amount %q", s)
	}
	return int64(math.Round(f * 100)), nil
}
