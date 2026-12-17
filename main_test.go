package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/thinkbig1979/paperless-crosscheck/internal/statement"
)

func TestWriteCSVFormatsCentsAndDefusesFormulas(t *testing.T) {
	path := filepath.Join(t.TempDir(), "out.csv")
	rows := []row{
		{date: "2026-10-02", tx: statement.Transaction{Amount: -123456789012345678, Currency: "EUR", Name: "=HYPERLINK(\"x\")", Description: "+31 order"}},
		{date: "2026-10-03", tx: statement.Transaction{Amount: -5, Currency: "EUR", Name: "@SUM(A1)", Counterparty: "NL00", Description: "-minus"}},
	}
	if err := writeCSV(path, rows); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := "Date;Amount;Currency;Name;Counterparty;Description\n" +
		"2026-10-02;-1234567890123456,78;EUR;\"'=HYPERLINK(\"\"x\"\")\";;'+31 order\n" +
		"2026-10-03;-0,05;EUR;'@SUM(A1);NL00;'-minus\n"
	if string(got) != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestWithDescriptionLeavesInputAlone(t *testing.T) {
	saved := []int{4, 5}
	got := withDescription(saved, 0, 7)
	if !slices.Equal(got, []int{7, 5}) {
		t.Errorf("got %v, want [7 5]", got)
	}
	if !slices.Equal(saved, []int{4, 5}) {
		t.Errorf("input changed to %v: the saved mapping must stay as it was until the draft is used", saved)
	}
	if got := withDescription([]int{4}, 1, -1); !slices.Equal(got, []int{4}) {
		t.Errorf("clearing the second: got %v, want [4]", got)
	}
}
