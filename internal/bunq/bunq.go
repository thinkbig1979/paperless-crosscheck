// Package bunq reads the CSV statement export of bunq.
//
// The header is Date, Interest Date, Amount, Account, Counterparty, Name,
// Description. Depending on the export settings the fields are separated by
// semicolons or commas, dates are DD/MM/YYYY or YYYY-MM-DD, and amounts are
// written -1.234,56 or -1,234.56. Parse detects each per file.
package bunq

import (
	"bufio"
	"encoding/csv"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"time"
)

// Transaction is one line of a statement. Amount is in cents; negative is money out.
type Transaction struct {
	Line         int // line number in the file, for reference
	Date         time.Time
	Amount       int64
	Account      string
	Counterparty string // IBAN of the other party
	Name         string
	Description  string
}

// dateFormat is a way of writing the dates of a statement. The Go layouts
// accept one or two digits for day and month.
type dateFormat struct{ name, layout string }

// dateFormats in order of preference when a file fits several equally well:
// bunq NL writes day first.
var dateFormats = []dateFormat{
	{"DD/MM/YYYY", "2/1/2006"},
	{"MM/DD/YYYY", "1/2/2006"},
	{"YYYY-MM-DD", "2006-1-2"},
	{"DD-MM-YYYY", "2-1-2006"},
	{"MM-DD-YYYY", "1-2-2006"},
}

// Statement is a parsed export.
type Statement struct {
	Transactions []Transaction
	// DateFormat is how the dates were read, such as DD/MM/YYYY. One format
	// is used for the whole file.
	DateFormat string
	// Ambiguous reports that another format fitted the file just as well, so
	// the dates may be read with day and month swapped.
	Ambiguous bool
	// From and To are the first and last transaction dates.
	From, To time.Time
}

// Parse reads a bunq CSV export.
func Parse(r io.Reader) (Statement, error) {
	var st Statement
	br := bufio.NewReader(r)
	first, err := br.ReadString('\n')
	if err != nil && err != io.EOF {
		return st, fmt.Errorf("read header: %w", err)
	}
	cr := csv.NewReader(io.MultiReader(strings.NewReader(first), br))
	cr.Comma = separator(first)
	cr.LazyQuotes = true
	cr.FieldsPerRecord = -1

	header, err := cr.Read()
	if err != nil {
		return st, fmt.Errorf("read header: %w", err)
	}
	col := map[string]int{}
	for i, h := range header {
		h = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(h, "\uFEFF")))
		col[h] = i
	}
	for _, need := range []string{"date", "amount"} {
		if _, ok := col[need]; !ok {
			return st, fmt.Errorf("column %q missing from header %v", need, header)
		}
	}
	get := func(rec []string, name string) string {
		i, ok := col[name]
		if !ok || i >= len(rec) {
			return ""
		}
		return strings.TrimSpace(rec[i])
	}

	var dates []string
	line := 1
	for {
		rec, err := cr.Read()
		line++
		if err == io.EOF {
			break
		}
		if err != nil {
			return st, fmt.Errorf("line %d: %w", line, err)
		}
		if len(rec) == 1 && strings.TrimSpace(rec[0]) == "" {
			continue
		}
		amt, err := ParseAmount(get(rec, "amount"))
		if err != nil {
			return st, fmt.Errorf("line %d: %w", line, err)
		}
		dates = append(dates, get(rec, "date"))
		st.Transactions = append(st.Transactions, Transaction{
			Line:         line,
			Amount:       amt,
			Account:      get(rec, "account"),
			Counterparty: get(rec, "counterparty"),
			Name:         get(rec, "name"),
			Description:  get(rec, "description"),
		})
	}
	if len(dates) == 0 {
		return st, fmt.Errorf("no transactions in file")
	}

	f, parsed, ambiguous, err := pickDateFormat(dates)
	if err != nil {
		return st, err
	}
	st.DateFormat, st.Ambiguous = f.name, ambiguous
	for i := range st.Transactions {
		t := parsed[i]
		st.Transactions[i].Date = t
		if st.From.IsZero() || t.Before(st.From) {
			st.From = t
		}
		if t.After(st.To) {
			st.To = t
		}
	}
	return st, nil
}

// pickDateFormat chooses the one format that reads every date. When several
// do, it takes the one under which the dates are in order (an export is
// sorted, oldest or newest first), and on a tie the earliest in dateFormats,
// reporting the tie as ambiguous.
func pickDateFormat(dates []string) (dateFormat, []time.Time, bool, error) {
	best, bestScore, tie := -1, 0, false
	var bestParsed []time.Time
	for i, f := range dateFormats {
		parsed := make([]time.Time, len(dates))
		ok := true
		for j, s := range dates {
			t, err := time.Parse(f.layout, s)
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

// ParseDate reads a single date in any known format, day first when in doubt.
func ParseDate(s string) (time.Time, error) {
	for _, f := range dateFormats {
		if t, err := time.Parse(f.layout, s); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("unrecognised date %q", s)
}

// separator picks the field separator of a CSV from its header line: the one
// of semicolon, comma and tab that occurs most outside quotes. bunq exports
// with a semicolon or a comma depending on the settings.
func separator(header string) rune {
	counts := map[rune]int{}
	quoted := false
	for _, c := range header {
		switch {
		case c == '"':
			quoted = !quoted
		case !quoted && (c == ';' || c == ',' || c == '\t'):
			counts[c]++
		}
	}
	best := ';'
	for _, c := range []rune{',', '\t'} {
		if counts[c] > counts[best] {
			best = c
		}
	}
	return best
}

// ParseAmount reads an amount into cents, in either notation: -1.234,56 or
// -1,234.56. When both '.' and ',' occur, the last is the decimal point. When
// one occurs more than once, it groups thousands. When one occurs once, it is
// the decimal point unless exactly three digits follow, as money has at most
// two decimals: 1,23 is 1.23, 1,234 is 1234.
func ParseAmount(s string) (int64, error) {
	s = strings.ReplaceAll(strings.TrimSpace(s), " ", "")
	if s == "" {
		return 0, fmt.Errorf("empty amount")
	}
	orig := s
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
	return int64(math.Round(f * 100)), nil
}
