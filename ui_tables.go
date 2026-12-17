package main

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/bankai-tensei/gowaku"
	"github.com/bankai-tensei/gowaku/widgets/collection"

	"github.com/thinkbig1979/paperless-crosscheck/internal/paperless"
	"github.com/thinkbig1979/paperless-crosscheck/internal/statement"
)

// row is an unmatched transaction ready to show, with its strings formatted once.
type row struct {
	tx                 statement.Transaction
	date, amount, name string
	// nearest describes the closest document with the same amount, outside
	// the window or already paired; nearestID is 0 when there is none.
	nearest   string
	nearestID int
	// evidence describes a document that mentions a reference or the name
	// of the transaction; evidenceID is 0 when there is none.
	evidence   string
	evidenceID int
}

// pairRow is a transaction and the document it was paired with.
type pairRow struct {
	tx                   statement.Transaction
	date, amount, name   string
	docID                int
	docDate              time.Time
	doc, title, refCheck string
}

// docRow is a document on its own.
type docRow struct {
	id                  int
	created             time.Time
	cents               int64
	date, amount, title string
}

func newDocRow(d paperless.Document) docRow {
	r := docRow{id: d.ID, created: d.Created, cents: d.Amount, date: day(d.Created), title: d.Title}
	if d.Amount != 0 {
		r.amount = money(d.Amount, d.Currency)
	}
	return r
}

// The tabs of the results.
const (
	tabUnmatched = iota
	tabMatched
	tabUnclaimed
	tabEmpty
	tabCount
)

// column is a column of a results table. cmp orders two rows by it; every
// column sorts.
type column[T any] struct {
	title    string
	width    float32
	trailing bool
	text     func(T) string
	cmp      func(a, b T) int
}

func byText[T any](f func(T) string) func(a, b T) int {
	return func(a, b T) int { return strings.Compare(strings.ToLower(f(a)), strings.ToLower(f(b))) }
}

func byTime[T any](f func(T) time.Time) func(a, b T) int {
	return func(a, b T) int { return f(a).Compare(f(b)) }
}

func byNumber[T any, N cmp.Ordered](f func(T) N) func(a, b T) int {
	return func(a, b T) int { return cmp.Compare(f(a), f(b)) }
}

// sortRows orders rows by ts; with no sort, by column dateCol ascending,
// the order the results come in.
func sortRows[T any](rows []T, ts collection.TableSort, cols []column[T], dateCol int) {
	c, desc := dateCol, false
	if ts.Order != collection.SortNone && ts.Column >= 0 && ts.Column < len(cols) {
		c, desc = ts.Column, ts.Order == collection.SortDescending
	}
	f := cols[c].cmp
	slices.SortStableFunc(rows, func(a, b T) int {
		if desc {
			return f(b, a)
		}
		return f(a, b)
	})
}

// resultTable shows rows in a sortable table; a double click opens the
// document that open returns, when it is not 0.
func resultTable[T any](s *appState, tab int, label string, rows []T, cols []column[T], dateCol int, open func(T) int) gowaku.Widget {
	tc := make([]collection.TableColumn[T], len(cols))
	for i, c := range cols {
		tc[i] = collection.TableColumn[T]{Title: c.title, Width: c.width, Trailing: c.trailing, Text: c.text, Sortable: true}
	}
	return collection.Table[T]{
		Label: label, Rows: rows, Columns: tc, Sort: s.sorts[tab],
		OnSort: func(ts collection.TableSort) {
			s.SetState(func() {
				s.sorts[tab] = ts
				sortRows(rows, ts, cols, dateCol)
			})
		},
		OnActivate: func(i int) {
			if i < len(rows) {
				s.openDoc(open(rows[i]))
			}
		},
	}
}

func unmatchedCols() []column[row] {
	return []column[row]{
		{"Date", 110, false, func(r row) string { return r.date }, byTime(func(r row) time.Time { return r.tx.Date })},
		{"Amount", 130, true, func(r row) string { return r.amount }, byNumber(func(r row) int64 { return r.tx.Amount })},
		{"Name", 220, false, func(r row) string { return r.name }, byText(func(r row) string { return r.name })},
		{"Closest same amount", 300, false, func(r row) string { return r.nearest }, byText(func(r row) string { return r.nearest })},
		{"Reference found", 340, false, func(r row) string { return r.evidence }, byText(func(r row) string { return r.evidence })},
		{"Description", 360, false, func(r row) string { return r.tx.Description }, byText(func(r row) string { return r.tx.Description })},
	}
}

func matchedCols() []column[pairRow] {
	return []column[pairRow]{
		{"Date", 110, false, func(r pairRow) string { return r.date }, byTime(func(r pairRow) time.Time { return r.tx.Date })},
		{"Amount", 130, true, func(r pairRow) string { return r.amount }, byNumber(func(r pairRow) int64 { return r.tx.Amount })},
		{"Name", 220, false, func(r pairRow) string { return r.name }, byText(func(r pairRow) string { return r.name })},
		{"Document", 260, false, func(r pairRow) string { return r.doc }, byTime(func(r pairRow) time.Time { return r.docDate })},
		{"Reference check", 300, false, func(r pairRow) string { return r.refCheck }, byText(func(r pairRow) string { return r.refCheck })},
		{"Document title", 360, false, func(r pairRow) string { return r.title }, byText(func(r pairRow) string { return r.title })},
	}
}

func docCols(withAmount bool) []column[docRow] {
	cols := []column[docRow]{
		{"Document", 90, false, func(r docRow) string { return fmt.Sprintf("#%d", r.id) }, byNumber(func(r docRow) int { return r.id })},
		{"Date", 110, false, func(r docRow) string { return r.date }, byTime(func(r docRow) time.Time { return r.created })},
	}
	if withAmount {
		cols = append(cols, column[docRow]{"Amount", 130, true, func(r docRow) string { return r.amount }, byNumber(func(r docRow) int64 { return r.cents })})
	}
	return append(cols, column[docRow]{"Title", 640, false, func(r docRow) string { return r.title }, byText(func(r docRow) string { return r.title })})
}

// sortAll puts every tab in the order its header shows.
func (s *appState) sortAll() {
	sortRows(s.rows, s.sorts[tabUnmatched], unmatchedCols(), 0)
	sortRows(s.matched, s.sorts[tabMatched], matchedCols(), 0)
	sortRows(s.unclaimed, s.sorts[tabUnclaimed], docCols(true), 1)
	sortRows(s.empty, s.sorts[tabEmpty], docCols(false), 1)
}

// unmatchedDoc is the document a double click on an unmatched transaction
// opens: the one that mentions its reference or name, else the closest with
// the same amount.
func unmatchedDoc(r row) int {
	if r.evidenceID != 0 {
		return r.evidenceID
	}
	return r.nearestID
}

func (s *appState) resultTabs() []gowaku.Widget {
	return []gowaku.Widget{
		resultTable(s, tabUnmatched, "Transactions without a document", s.rows, unmatchedCols(), 0, unmatchedDoc),
		resultTable(s, tabMatched, "Transactions and their documents", s.matched, matchedCols(), 0, func(r pairRow) int { return r.docID }),
		resultTable(s, tabUnclaimed, "Documents with an amount that no transaction matched", s.unclaimed, docCols(true), 1, func(r docRow) int { return r.id }),
		resultTable(s, tabEmpty, "Documents whose amount field is empty", s.empty, docCols(false), 1, func(r docRow) int { return r.id }),
	}
}

// symbols are the currency signs shown in place of a code.
var symbols = map[string]string{"EUR": "€", "USD": "$", "GBP": "£", "JPY": "¥", "CHF": "CHF", "": ""}

// money formats cents with their currency, as -€ 14,38 or -USD 14,38; an
// amount without a currency shows the number alone.
func money(cents int64, currency string) string {
	sign := ""
	if cents < 0 {
		sign, cents = "-", -cents
	}
	sym, ok := symbols[currency]
	if !ok {
		sym = currency
	}
	if sym != "" {
		sym += " "
	}
	return fmt.Sprintf("%s%s%d,%02d", sign, sym, cents/100, cents%100)
}

// openDoc opens document id in the Paperless web UI.
func (s *appState) openDoc(id int) {
	if id == 0 {
		return
	}
	if err := gowaku.OpenURL(s.client().DocURL(id)); err != nil {
		s.set("Could not open the document: "+err.Error(), true)
	}
}
