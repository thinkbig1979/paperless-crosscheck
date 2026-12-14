// Package match pairs bank transactions with Paperless documents by amount and date.
package match

import (
	"sort"
	"time"

	"github.com/thinkbig1979/paperless-crosscheck/internal/paperless"
	"github.com/thinkbig1979/paperless-crosscheck/internal/statement"
)

// Options sets how close a document must be to count as the receipt of a transaction.
type Options struct {
	WindowDays     int   // max days between transaction date and document date
	ToleranceCents int64 // max difference between the absolute amounts
}

// Result holds, for each transaction, the document it was paired with, if any.
type Result struct {
	Matched   map[int]paperless.Document // index into the transactions
	Unmatched []int                      // indexes into the transactions, in input order
}

// sameCurrency reports whether two currency codes can be the same: they
// are, or one of them is unknown.
func sameCurrency(a, b string) bool { return a == "" || b == "" || a == b }

func abs(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}

func days(a, b time.Time) int {
	d := a.Sub(b).Hours() / 24
	if d < 0 {
		d = -d
	}
	return int(d + 0.5)
}

// Run pairs each transaction with at most one document and each document with
// at most one transaction. Sign is ignored, since documents store positive
// totals. Closest pairs are taken first: smallest amount difference, then
// smallest date gap.
func Run(txs []statement.Transaction, docs []paperless.Document, o Options) Result {
	type pair struct {
		t, d, gap int
		diff      int64
	}
	var pairs []pair
	for ti, t := range txs {
		for di, d := range docs {
			if !sameCurrency(t.Currency, d.Currency) {
				continue
			}
			diff := abs(abs(t.Amount) - abs(d.Amount))
			if diff > o.ToleranceCents {
				continue
			}
			gap := days(t.Date, d.Created)
			if gap > o.WindowDays {
				continue
			}
			pairs = append(pairs, pair{ti, di, gap, diff})
		}
	}
	sort.SliceStable(pairs, func(i, j int) bool {
		if pairs[i].diff != pairs[j].diff {
			return pairs[i].diff < pairs[j].diff
		}
		return pairs[i].gap < pairs[j].gap
	})
	res := Result{Matched: map[int]paperless.Document{}}
	usedDoc := map[int]bool{}
	for _, p := range pairs {
		if _, done := res.Matched[p.t]; done || usedDoc[p.d] {
			continue
		}
		res.Matched[p.t] = docs[p.d]
		usedDoc[p.d] = true
	}
	for i := range txs {
		if _, ok := res.Matched[i]; !ok {
			res.Unmatched = append(res.Unmatched, i)
		}
	}
	return res
}

// Filter keeps the transactions dated from from to to, both days included,
// and with onlyOutgoing only money going out. A zero from or to leaves that
// end open.
func Filter(txs []statement.Transaction, from, to time.Time, onlyOutgoing bool) []statement.Transaction {
	var out []statement.Transaction
	for _, t := range txs {
		if (!from.IsZero() && t.Date.Before(from)) || (!to.IsZero() && t.Date.After(to)) {
			continue
		}
		if onlyOutgoing && t.Amount >= 0 {
			continue
		}
		out = append(out, t)
	}
	return out
}

// Nearest returns the document closest in date to t whose amount is within
// tol of it, whatever the date gap, to show why t found no match.
func Nearest(t statement.Transaction, docs []paperless.Document, tol int64) (paperless.Document, bool) {
	best, bestGap := -1, 0
	for i, d := range docs {
		if !sameCurrency(t.Currency, d.Currency) || abs(abs(t.Amount)-abs(d.Amount)) > tol {
			continue
		}
		if gap := days(t.Date, d.Created); best < 0 || gap < bestGap {
			best, bestGap = i, gap
		}
	}
	if best < 0 {
		return paperless.Document{}, false
	}
	return docs[best], true
}

// Unclaimed returns the documents dated from from to to, both days included,
// that no transaction of res was paired with.
func Unclaimed(docs []paperless.Document, res Result, from, to time.Time) []paperless.Document {
	claimed := map[int]bool{}
	for _, d := range res.Matched {
		claimed[d.ID] = true
	}
	var out []paperless.Document
	for _, d := range docs {
		if !claimed[d.ID] && !d.Created.Before(from) && !d.Created.After(to) {
			out = append(out, d)
		}
	}
	return out
}
