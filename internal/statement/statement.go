// Package statement reads bank statement exports: CSV from any bank (with
// detected or user-given columns), CAMT.053 XML, MT940 and OFX/QFX.
package statement

import (
	"bytes"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
)

// Transaction is one booking. Amount is in cents; negative is money out.
type Transaction struct {
	Line         int // line or entry number in the file, for reference
	Date         time.Time
	Amount       int64
	Currency     string // ISO code such as EUR; empty when the file does not say
	Account      string // own account
	Counterparty string // account (IBAN) of the other party
	Name         string // name of the other party
	Description  string
}

// Statement is a parsed export.
type Statement struct {
	Transactions []Transaction
	// Format names the kind of file: CSV, CAMT.053, MT940 or OFX.
	Format string
	// DateFormat is how CSV dates were read, such as DD/MM/YYYY. One format
	// is used for the whole file. Empty for formats with fixed dates.
	DateFormat string
	// Ambiguous reports that another date format fitted the file just as
	// well, so day and month may be swapped.
	Ambiguous bool
	// From and To are the first and last transaction dates.
	From, To time.Time
}

// Kind is the kind of an export file.
type Kind uint8

// The kinds Sniff tells apart.
const (
	KindCSV Kind = iota
	KindCAMT
	KindMT940
	KindOFX
)

// Sniff tells the kind of an export from its content.
func Sniff(data []byte) Kind {
	head := data
	if len(head) > 4096 {
		head = head[:4096]
	}
	h := string(head)
	switch {
	case strings.Contains(h, "BkToCstmrStmt") || strings.Contains(h, "BkToCstmrAcctRpt") || strings.Contains(h, "camt.05"):
		return KindCAMT
	case strings.Contains(h, "OFXHEADER") || strings.Contains(strings.ToUpper(h), "<OFX>"):
		return KindOFX
	case strings.Contains(h, ":20:") && (strings.Contains(h, ":61:") || strings.Contains(h, ":60F:") || strings.Contains(h, ":25:")):
		return KindMT940
	}
	return KindCSV
}

// ParseAuto reads any supported export without help: CSV columns must be
// recognised from the header.
func ParseAuto(data []byte) (Statement, error) {
	switch Sniff(data) {
	case KindCAMT:
		return ParseCAMT(data)
	case KindMT940:
		return ParseMT940(data)
	case KindOFX:
		return ParseOFX(data)
	}
	f, err := ReadCSV(data)
	if err != nil {
		return Statement{}, err
	}
	m, ok := DetectMapping(f.Header)
	if !ok || !f.HasHeader {
		return Statement{}, fmt.Errorf("the columns of this CSV could not be recognised; map them by hand")
	}
	return f.Parse(m)
}

// decode returns data as UTF-8 text without a byte order mark. Text that is
// not valid UTF-8 is read as Windows-1252, the usual encoding of older
// exports.
func decode(data []byte) (string, string) {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	if utf8.Valid(data) {
		return string(data), "UTF-8"
	}
	out, err := charmap.Windows1252.NewDecoder().Bytes(data)
	if err != nil {
		return string(data), "unknown"
	}
	return string(out), "Windows-1252"
}

// finish sets From and To from the transactions.
func (st *Statement) finish() error {
	if len(st.Transactions) == 0 {
		return fmt.Errorf("no transactions in file")
	}
	st.From, st.To = time.Time{}, time.Time{}
	for _, t := range st.Transactions {
		if st.From.IsZero() || t.Date.Before(st.From) {
			st.From = t.Date
		}
		if t.Date.After(st.To) {
			st.To = t.Date
		}
	}
	return nil
}

// currencyCode returns s as an ISO currency code, or "" when it is not one.
func currencyCode(s string) string {
	s = strings.ToUpper(strings.TrimSpace(s))
	if len(s) != 3 {
		return ""
	}
	for _, r := range s {
		if r < 'A' || r > 'Z' {
			return ""
		}
	}
	return s
}
