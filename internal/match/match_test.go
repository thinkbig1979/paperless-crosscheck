package match

import (
	"reflect"
	"testing"
	"time"

	"github.com/thinkbig1979/paperless-crosscheck/internal/paperless"
	"github.com/thinkbig1979/paperless-crosscheck/internal/statement"
)

func day(d int) time.Time { return time.Date(2023, 4, d, 0, 0, 0, 0, time.UTC) }

func TestRun(t *testing.T) {
	txs := []statement.Transaction{
		{Date: day(10), Amount: -5000}, // 0: matches doc A (2 days)
		{Date: day(10), Amount: -5000}, // 1: same amount, only doc B left, 6 days: ok
		{Date: day(10), Amount: -5000}, // 2: no doc left -> unmatched
		{Date: day(10), Amount: -1234}, // 3: doc C is 20 days off -> unmatched
		{Date: day(10), Amount: 9999},  // 4: incoming, doc D 1 cent off within tolerance
	}
	docs := []paperless.Document{
		{ID: 1, Created: day(12), Amount: 5000},
		{ID: 2, Created: day(4), Amount: 5000},
		{ID: 3, Created: day(30), Amount: 1234},
		{ID: 4, Created: day(10), Amount: 10000},
	}
	r := Run(txs, docs, Options{WindowDays: 7, ToleranceCents: 1})
	if got := r.Matched[0].ID; got != 1 {
		t.Errorf("tx0 -> doc %d, want 1 (closest date)", got)
	}
	if got := r.Matched[1].ID; got != 2 {
		t.Errorf("tx1 -> doc %d, want 2", got)
	}
	if got := r.Matched[4].ID; got != 4 {
		t.Errorf("tx4 -> doc %d, want 4", got)
	}
	if want := []int{2, 3}; !reflect.DeepEqual(r.Unmatched, want) {
		t.Errorf("unmatched = %v, want %v", r.Unmatched, want)
	}
}

func TestFilter(t *testing.T) {
	txs := []statement.Transaction{
		{Line: 1, Date: day(1), Amount: -1},
		{Line: 2, Date: day(5), Amount: -1},
		{Line: 3, Date: day(5), Amount: 1},
		{Line: 4, Date: day(9), Amount: -1},
		{Line: 5, Date: day(10), Amount: -1},
	}
	lines := func(ts []statement.Transaction) (l []int) {
		for _, t := range ts {
			l = append(l, t.Line)
		}
		return l
	}
	if got := lines(Filter(txs, day(5), day(9), false)); !reflect.DeepEqual(got, []int{2, 3, 4}) {
		t.Errorf("range, both ends included = %v", got)
	}
	if got := lines(Filter(txs, day(5), day(9), true)); !reflect.DeepEqual(got, []int{2, 4}) {
		t.Errorf("outgoing only = %v", got)
	}
	if got := lines(Filter(txs, time.Time{}, time.Time{}, false)); len(got) != 5 {
		t.Errorf("open range = %v", got)
	}
}

func TestNearest(t *testing.T) {
	docs := []paperless.Document{
		{ID: 1, Created: day(1), Amount: 5000},
		{ID: 2, Created: day(18), Amount: 5000},
		{ID: 3, Created: day(12), Amount: 5001},
		{ID: 4, Created: day(11), Amount: 7000},
	}
	tx := statement.Transaction{Date: day(10), Amount: -5000}
	if d, ok := Nearest(tx, docs, 0); !ok || d.ID != 2 {
		t.Errorf("exact amount: got %d %v, want doc 2 (8 days beats 9)", d.ID, ok)
	}
	if d, ok := Nearest(tx, docs, 1); !ok || d.ID != 3 {
		t.Errorf("tolerance 1: got %d %v, want doc 3", d.ID, ok)
	}
	if _, ok := Nearest(statement.Transaction{Date: day(10), Amount: -1}, docs, 0); ok {
		t.Error("no same-amount doc: want ok = false")
	}
}

func TestUnclaimed(t *testing.T) {
	docs := []paperless.Document{
		{ID: 1, Created: day(2)},  // claimed
		{ID: 2, Created: day(3)},  // unclaimed, in range
		{ID: 3, Created: day(1)},  // unclaimed, before range
		{ID: 4, Created: day(20)}, // unclaimed, last day
		{ID: 5, Created: day(21)}, // unclaimed, after range
	}
	res := Result{Matched: map[int]paperless.Document{0: docs[0]}}
	var ids []int
	for _, d := range Unclaimed(docs, res, day(2), day(20)) {
		ids = append(ids, d.ID)
	}
	if !reflect.DeepEqual(ids, []int{2, 4}) {
		t.Errorf("unclaimed = %v, want [2 4]", ids)
	}
}

func TestCurrencyMustAgree(t *testing.T) {
	txs := []statement.Transaction{
		{Date: day(10), Amount: -5000, Currency: "USD"}, // 0: only doc is EUR -> unmatched
		{Date: day(10), Amount: -5000, Currency: ""},    // 1: unknown currency matches any
		{Date: day(10), Amount: -7000, Currency: "EUR"}, // 2: doc without currency matches
	}
	docs := []paperless.Document{
		{ID: 1, Created: day(10), Amount: 5000, Currency: "EUR"},
		{ID: 2, Created: day(10), Amount: 7000},
	}
	r := Run(txs, docs, Options{WindowDays: 7})
	if _, ok := r.Matched[0]; ok {
		t.Error("USD payment matched a EUR document")
	}
	if r.Matched[1].ID != 1 || r.Matched[2].ID != 2 {
		t.Errorf("matched = %+v", r.Matched)
	}
	if _, ok := Nearest(txs[0], docs, 0); ok {
		t.Error("Nearest must not suggest a document in another currency")
	}
}
