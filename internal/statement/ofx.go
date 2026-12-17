package statement

import (
	"fmt"
	"html"
	"regexp"
	"strings"
	"time"
)

var (
	ofxTxn = regexp.MustCompile(`(?is)<STMTTRN>(.*?)</STMTTRN>`)
	ofxCur = regexp.MustCompile(`(?i)<CURDEF>\s*([A-Za-z]{3})`)
	ofxAcc = regexp.MustCompile(`(?i)<ACCTID>\s*([^<\r\n]+)`)
)

// ofxLeaves holds the pattern of each leaf element read, compiled once
// rather than per transaction.
var ofxLeaves = func() map[string]*regexp.Regexp {
	m := map[string]*regexp.Regexp{}
	for _, tag := range []string{"DTPOSTED", "TRNAMT", "NAME", "MEMO", "CURSYM", "ACCTID"} {
		m[tag] = regexp.MustCompile(`(?i)<` + tag + `>\s*([^<\r\n]*)`)
	}
	return m
}()

// ofxLeaf returns the value of a leaf element, which OFX 1.x leaves unclosed
// (<TRNAMT>-12.50) and OFX 2.x closes (<TRNAMT>-12.50</TRNAMT>).
func ofxLeaf(block, tag string) string {
	if m := ofxLeaves[tag].FindStringSubmatch(block); m != nil {
		return html.UnescapeString(strings.TrimSpace(m[1]))
	}
	return ""
}

// ParseOFX reads an OFX or QFX statement, version 1 (SGML) or 2 (XML).
func ParseOFX(data []byte) (Statement, error) {
	st := Statement{Format: "OFX"}
	text, _ := decode(data)
	currency := ""
	if m := ofxCur.FindStringSubmatch(text); m != nil {
		currency = currencyCode(m[1])
	}
	account := ""
	if m := ofxAcc.FindStringSubmatch(text); m != nil {
		account = strings.TrimSpace(m[1])
	}
	for n, m := range ofxTxn.FindAllStringSubmatch(text, -1) {
		b := m[1]
		posted := ofxLeaf(b, "DTPOSTED")
		if len(posted) < 8 {
			return st, fmt.Errorf("transaction %d: no posting date", n+1)
		}
		date, err := time.Parse("20060102", posted[:8])
		if err != nil {
			return st, fmt.Errorf("transaction %d: %w", n+1, err)
		}
		cents, err := parseDecimal(ofxLeaf(b, "TRNAMT"))
		if err != nil {
			return st, fmt.Errorf("transaction %d: %w", n+1, err)
		}
		name := ofxLeaf(b, "NAME")
		desc := ofxLeaf(b, "MEMO")
		if desc == "" {
			desc = name
		}
		ccy := currency
		if c := currencyCode(ofxLeaf(b, "CURSYM")); c != "" {
			ccy = c
		}
		st.Transactions = append(st.Transactions, Transaction{
			Line: n + 1, Date: date, Amount: cents, Currency: ccy, Account: account,
			Counterparty: ofxLeaf(b, "ACCTID"), Name: name, Description: desc,
		})
	}
	return st, st.finish()
}
