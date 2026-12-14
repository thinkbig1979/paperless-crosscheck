package match

import (
	"reflect"
	"testing"

	"github.com/thinkbig1979/paperless-crosscheck/internal/paperless"
	"github.com/thinkbig1979/paperless-crosscheck/internal/statement"
)

func TestReferences(t *testing.T) {
	cases := map[string][]string{
		"invoice 90000001":                 {"90000001"},
		"10001/700001 Periode 11/1/2026":   {"10001", "700001"},
		"1234567890123456":                 {"1234567890123456"},
		"order 1234 ref 2026-09":           nil,
		"HOSTCO* HOLD ONLY M NCHEN, DE":    nil,
		"Rent 20260920 and 20260920 again": {"20260920"},
	}
	for in, want := range cases {
		if got := References(in); !reflect.DeepEqual(got, want) {
			t.Errorf("References(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestNameTokens(t *testing.T) {
	cases := map[string][]string{
		"ACME Group B.V. AMO Springfield": {"acme", "springfield"},
		"HOSTCO* HOLD ONLY":               {"hostco"},
		"bunq BV":                         {"bunq"},
		"Taxoffice":                       {"taxoffice"},
		"":                                nil,
	}
	for in, want := range cases {
		if got := NameTokens(in); !reflect.DeepEqual(got, want) {
			t.Errorf("NameTokens(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestEvidence(t *testing.T) {
	docs := []paperless.Document{
		{ID: 1, Created: day(1), Title: "Scan 1", Content: "Hostco GmbH invoice total 14,05"},       // name, 9 days
		{ID: 2, Created: day(25), Title: "Scan 2", Content: "Betalingskenmerk 1234 5678 9012 3456"}, // grouped number, far
		{ID: 3, Created: day(12), Title: "Scan 3", Content: "hostconus and hostconia"},              // no whole word
		{ID: 4, Created: day(11), FileName: "bunq-invoice-90000001.pdf"},                            // number in file name
		{ID: 5, Created: day(30), Content: "Hostco again"},                                          // name, outside window
		{ID: 6, Created: day(10), Content: "ref 112345678901234561 other"},                          // digits embedded: no hit
	}
	ev := func(name, desc string, window int) (Hit, bool) {
		return Evidence(statement.Transaction{Date: day(10), Name: name, Description: desc}, docs, window)
	}
	if h, ok := ev("Taxoffice", "1234567890123456", 7); !ok || h.Doc.ID != 2 || h.Where != "OCR text" || h.What != "1234567890123456" {
		t.Errorf("grouped number in OCR, any date: got %+v %v", h, ok)
	}
	if h, ok := ev("bunq BV", "invoice 90000001", 7); !ok || h.Doc.ID != 4 || h.Where != "file name" {
		t.Errorf("number in file name: got %+v %v", h, ok)
	}
	if h, ok := ev("HOSTCO* HOLD ONLY", "HOSTCO* HOLD ONLY M NCHEN, DE", 10); !ok || h.Doc.ID != 1 || h.What != "hostco" {
		t.Errorf("name within window: got %+v %v", h, ok)
	}
	if h, ok := ev("HOSTCO* HOLD ONLY", "x", 7); ok {
		t.Errorf("name hits outside the window must not count: got %+v", h)
	}
	both := []paperless.Document{{ID: 9, Created: day(10), FileName: "hostco.pdf", Content: "Invoice 90000001"}}
	if h, ok := Evidence(statement.Transaction{Date: day(10), Name: "Hostco", Description: "invoice 90000001"}, both, 7); !ok || h.What != "90000001" || h.Where != "OCR text" {
		t.Errorf("a reference in the OCR text beats the name in the file name of the same document: got %+v %v", h, ok)
	}
	if h, ok := ev("Hostco", "invoice 90000001", 10); !ok || h.Doc.ID != 4 {
		t.Errorf("number hit beats a closer-in-rank name hit: got %+v %v", h, ok)
	}
}
