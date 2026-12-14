package statement

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

// dateFormat is a way of writing the dates of a statement. order is "DMY",
// "MDY" or "YMD", used when the user fixes the date order. The Go layouts
// accept one or two digits for day and month.
type dateFormat struct{ name, layout, order string }

// dateFormats in order of preference when a file fits several equally well.
var dateFormats = []dateFormat{
	{"DD/MM/YYYY", "2/1/2006", "DMY"},
	{"MM/DD/YYYY", "1/2/2006", "MDY"},
	{"YYYY-MM-DD", "2006-1-2", "YMD"},
	{"DD-MM-YYYY", "2-1-2006", "DMY"},
	{"MM-DD-YYYY", "1-2-2006", "MDY"},
	{"DD.MM.YYYY", "2.1.2006", "DMY"},
	{"YYYYMMDD", "20060102", "YMD"},
	{"YYYY/MM/DD", "2006/1/2", "YMD"},
	{"DD.MM.YY", "2.1.06", "DMY"},
	{"DD/MM/YY", "2/1/06", "DMY"},
	{"MM/DD/YY", "1/2/06", "MDY"},
	{"DD-MM-YY", "2-1-06", "DMY"},
	{"D Mon YYYY", "2 Jan 2006", "DMY"},
	{"DD-Mon-YYYY", "2-Jan-2006", "DMY"},
	{"Mon D, YYYY", "Jan 2, 2006", "MDY"},
	{"D Month YYYY", "2 January 2006", "DMY"},
	{"Month D, YYYY", "January 2, 2006", "MDY"},
}

// timeSuffix is a time of day after a date, as in 2026-05-27 14:47:20 or
// 2026-05-27T14:47:20+02:00.
var timeSuffix = regexp.MustCompile(`[ T]\d{1,2}:\d{2}(:\d{2})?.*$`)

func stripTime(s string) string { return timeSuffix.ReplaceAllString(strings.TrimSpace(s), "") }

// pickDateFormat chooses the one format that reads every date. When several
// do, it takes the one under which the dates are in order (an export is
// sorted, oldest or newest first), and on a tie the earliest in dateFormats,
// reporting the tie as ambiguous. order, when not empty, keeps only the
// formats of that order ("DMY" or "MDY") and the year-first ones.
func pickDateFormat(dates []string, order string) (dateFormat, []time.Time, bool, error) {
	best, bestScore, tie := -1, 0, false
	var bestParsed []time.Time
	for i, f := range dateFormats {
		if order != "" && f.order != order && f.order != "YMD" {
			continue
		}
		parsed := make([]time.Time, len(dates))
		ok := true
		for j, s := range dates {
			t, err := time.Parse(f.layout, stripTime(s))
			if err != nil {
				ok = false
				break
			}
			parsed[j] = t
		}
		if !ok {
			continue
		}
		score := disorder(parsed)
		switch {
		case best < 0 || score < bestScore:
			best, bestScore, bestParsed, tie = i, score, parsed, false
		case score == bestScore:
			tie = true
		}
	}
	if best < 0 {
		return dateFormat{}, nil, false, fmt.Errorf("no single date format fits every row (first date %q)", dates[0])
	}
	return dateFormats[best], bestParsed, tie, nil
}

// disorder counts the neighbouring pairs out of order, in whichever
// direction (ascending or descending) the dates mostly run.
func disorder(ts []time.Time) int {
	up, down := 0, 0
	for i := 1; i < len(ts); i++ {
		if ts[i].Before(ts[i-1]) {
			up++
		}
		if ts[i].After(ts[i-1]) {
			down++
		}
	}
	return min(up, down)
}
