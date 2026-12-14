package statement

import (
	"encoding/xml"
	"fmt"
	"strings"
	"time"
)

// The parts of a CAMT.053 (or .052) statement that are read. Tags without a
// namespace match the elements of any version of the schema.
type camtDoc struct {
	Stmts []camtStmt `xml:"BkToCstmrStmt>Stmt"`
	Rpts  []camtStmt `xml:"BkToCstmrAcctRpt>Rpt"`
}

type camtStmt struct {
	IBAN    string      `xml:"Acct>Id>IBAN"`
	Other   string      `xml:"Acct>Id>Othr>Id"`
	Ccy     string      `xml:"Acct>Ccy"`
	Entries []camtEntry `xml:"Ntry"`
}

type camtAmt struct {
	Value string `xml:",chardata"`
	Ccy   string `xml:"Ccy,attr"`
}

type camtDate struct {
	Dt   string `xml:"Dt"`
	DtTm string `xml:"DtTm"`
}

func (d camtDate) parse() (time.Time, bool) {
	s := d.Dt
	if s == "" && len(d.DtTm) >= 10 {
		s = d.DtTm[:10]
	}
	t, err := time.Parse("2006-01-02", s)
	return t, err == nil
}

type camtParty struct {
	Nm    string `xml:"Nm"`
	PtyNm string `xml:"Pty>Nm"` // camt.053.001.08 and later
}

func (p camtParty) name() string {
	if p.Nm != "" {
		return p.Nm
	}
	return p.PtyNm
}

type camtTx struct {
	Amt       camtAmt   `xml:"Amt"`
	TxAmt     camtAmt   `xml:"AmtDtls>TxAmt>Amt"`
	CdtDbtInd string    `xml:"CdtDbtInd"`
	Cdtr      camtParty `xml:"RltdPties>Cdtr"`
	Dbtr      camtParty `xml:"RltdPties>Dbtr"`
	CdtrIBAN  string    `xml:"RltdPties>CdtrAcct>Id>IBAN"`
	DbtrIBAN  string    `xml:"RltdPties>DbtrAcct>Id>IBAN"`
	Ustrd     []string  `xml:"RmtInf>Ustrd"`
	StrdRef   string    `xml:"RmtInf>Strd>CdtrRefInf>Ref"`
	EndToEnd  string    `xml:"Refs>EndToEndId"`
	AddtlInf  string    `xml:"AddtlTxInf"`
}

type camtEntry struct {
	Amt       camtAmt  `xml:"Amt"`
	CdtDbtInd string   `xml:"CdtDbtInd"`
	BookgDt   camtDate `xml:"BookgDt"`
	ValDt     camtDate `xml:"ValDt"`
	AddtlInf  string   `xml:"AddtlNtryInf"`
	Txs       []camtTx `xml:"NtryDtls>TxDtls"`
}

// ParseCAMT reads an ISO 20022 CAMT.053 bank statement (or CAMT.052 report).
// An entry that bundles several transactions with their own amounts, as a
// batch, gives one transaction each.
func ParseCAMT(data []byte) (Statement, error) {
	st := Statement{Format: "CAMT.053"}
	var doc camtDoc
	if err := xml.Unmarshal(data, &doc); err != nil {
		return st, fmt.Errorf("read CAMT XML: %w", err)
	}
	n := 0
	for _, s := range append(doc.Stmts, doc.Rpts...) {
		acct := s.IBAN
		if acct == "" {
			acct = s.Other
		}
		for _, e := range s.Entries {
			n++
			date, ok := e.BookgDt.parse()
			if !ok {
				if date, ok = e.ValDt.parse(); !ok {
					return st, fmt.Errorf("entry %d: no booking date", n)
				}
			}
			// Split a batch only when every part carries its own amount.
			parts := []camtTx{{}}
			if len(e.Txs) == 1 {
				parts = e.Txs
			} else if len(e.Txs) > 1 {
				split := true
				for _, t := range e.Txs {
					if t.amount().Value == "" {
						split = false
					}
				}
				if split {
					parts = e.Txs
				} else {
					parts = e.Txs[:1]
				}
			}
			for _, t := range parts {
				amt, ind := e.Amt, e.CdtDbtInd
				if len(parts) > 1 {
					amt = t.amount()
					if t.CdtDbtInd != "" {
						ind = t.CdtDbtInd
					}
				}
				cents, err := parseDecimal(amt.Value)
				if err != nil {
					return st, fmt.Errorf("entry %d: %w", n, err)
				}
				party, iban := t.Cdtr.name(), t.CdtrIBAN
				if ind == "DBIT" {
					cents = -cents
				} else {
					party, iban = t.Dbtr.name(), t.DbtrIBAN
				}
				desc := strings.Join(append(t.Ustrd, t.StrdRef), " ")
				if strings.TrimSpace(desc) == "" {
					desc = firstNonEmpty(t.AddtlInf, e.AddtlInf, t.EndToEnd)
				}
				ccy := currencyCode(amt.Ccy)
				if ccy == "" {
					ccy = currencyCode(s.Ccy)
				}
				st.Transactions = append(st.Transactions, Transaction{
					Line: n, Date: date, Amount: cents, Currency: ccy, Account: acct,
					Counterparty: iban, Name: strings.TrimSpace(party), Description: strings.TrimSpace(desc),
				})
			}
		}
	}
	return st, st.finish()
}

func (t camtTx) amount() camtAmt {
	if t.Amt.Value != "" {
		return t.Amt
	}
	return t.TxAmt
}

func firstNonEmpty(s ...string) string {
	for _, v := range s {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
