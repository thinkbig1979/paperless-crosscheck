package main

import (
	"fmt"
	"path/filepath"

	"github.com/bankai-tensei/gowaku"
	"github.com/bankai-tensei/gowaku/layout"
	"github.com/bankai-tensei/gowaku/widgets/basic"
	"github.com/bankai-tensei/gowaku/widgets/collection"
	"github.com/bankai-tensei/gowaku/widgets/control"
	"github.com/bankai-tensei/gowaku/widgets/field"

	"github.com/thinkbig1979/paperless-crosscheck/internal/statement"
)

// guessNote is shown wherever a CSV is read, since its layout is guessed.
const guessNote = "CSV exports differ per bank, so the columns, date order and number format are guessed. " +
	"If your bank offers a CAMT.053, MT940 or OFX export, use that instead: those state every field and need no guessing."

// mapping is the column mapping screen for a CSV whose layout is unknown or
// that the user wants to correct.
type mapping struct {
	path  string
	file  *statement.CSVFile
	draft statement.Mapping
}

// openMapping shows the mapping screen for f, starting from m.
func (s *appState) openMapping(path string, f *statement.CSVFile, m statement.Mapping) {
	s.SetState(func() { s.mapping = &mapping{path: path, file: f, draft: m} })
}

// applyMapping parses the CSV with the drafted mapping and, if that works,
// remembers the mapping for files of the same layout.
func (s *appState) applyMapping() {
	mp := s.mapping
	st, err := mp.file.Parse(mp.draft)
	if err != nil {
		s.set("This mapping does not work: "+err.Error(), true)
		return
	}
	if s.cfg.Mappings == nil {
		s.cfg.Mappings = map[string]statement.Mapping{}
	}
	s.cfg.Mappings[mp.file.Signature()] = mp.draft
	s.SetState(func() { s.mapping = nil })
	s.useStatement(mp.path, st, mp.file, mp.draft)
}

// withDescription returns desc with its description column k (0 or 1) set
// to col, -1 for none. It builds a new slice: desc may be shared with a saved
// mapping, which must not change until the draft is used.
func withDescription(desc []int, k, col int) []int {
	pair := [2]int{-1, -1}
	copy(pair[:], desc)
	pair[k] = col
	var out []int
	for _, c := range pair {
		if c >= 0 {
			out = append(out, c)
		}
	}
	return out
}

func (s *appState) mappingView(th themeText) gowaku.Widget {
	mp := s.mapping
	f, d := mp.file, &mp.draft
	opts := []field.DropdownOption[int]{{Value: -1, Label: "—"}}
	for i, h := range f.Header {
		label := fmt.Sprintf("%d: %s", i+1, h)
		if len([]rune(label)) > 28 {
			label = string([]rune(label)[:27]) + "…"
		}
		opts = append(opts, field.DropdownOption[int]{Value: i, Label: label})
	}
	pick := func(label string, v *int) gowaku.Widget {
		return basic.SizedBox{Width: 175, Child: field.DropdownMenu[int]{
			Label: label, Value: *v, Options: opts,
			OnChange: func(x int) { s.SetState(func() { *v = x }) },
		}}
	}
	descAt := func(k int) int {
		if k < len(d.Description) {
			return d.Description[k]
		}
		return -1
	}
	desc := func(label string, k int) gowaku.Widget {
		return basic.SizedBox{Width: 175, Child: field.DropdownMenu[int]{
			Label: label, Value: descAt(k), Options: opts,
			OnChange: func(x int) {
				s.SetState(func() { d.Description = withDescription(d.Description, k, x) })
			},
		}}
	}
	order := basic.SizedBox{Width: 175, Child: field.DropdownMenu[string]{
		Label: "Date order", Value: d.DateOrder,
		Options: []field.DropdownOption[string]{
			{Value: "", Label: "Detect"}, {Value: "DMY", Label: "Day first (31/12)"}, {Value: "MDY", Label: "Month first (12/31)"},
		},
		OnChange: func(x string) { s.SetState(func() { d.DateOrder = x }) },
	}}

	// Preview the first rows under the file's own column names.
	n := min(len(f.Rows), 8)
	cols := make([]collection.TableColumn[[]string], len(f.Header))
	for i, h := range f.Header {
		cols[i] = collection.TableColumn[[]string]{Title: fmt.Sprintf("%d: %s", i+1, h), Width: 150, Text: func(r []string) string {
			if i < len(r) {
				return r[i]
			}
			return ""
		}}
	}
	var use func()
	if d.Complete() {
		use = s.applyMapping
	}
	header := "has a header row"
	if !f.HasHeader {
		header = "has no header row"
	}
	return basic.Column{Spacing: 12, Cross: layout.CrossStretch, Children: []gowaku.Widget{
		basic.Text{Content: fmt.Sprintf("Map the columns of %s (%s, %s, separator %q)", filepath.Base(mp.path), f.Encoding, header, f.Separator), Style: th.title},
		control.InfoBar{Open: true, Severity: control.SeverityWarning, Message: guessNote},
		basic.Text{Content: "Required: a date, and either an amount or debit/credit columns. Direction is only needed when amounts carry no sign.", Style: th.body},
		basic.Row{Spacing: 10, Cross: layout.CrossEnd, Children: []gowaku.Widget{
			pick("Date *", &d.Date), pick("Amount", &d.Amount), pick("Debit (money out)", &d.Debit),
			pick("Credit (money in)", &d.Credit), pick("Direction (Af/Bij, D/C)", &d.Direction),
		}},
		basic.Row{Spacing: 10, Cross: layout.CrossEnd, Children: []gowaku.Widget{
			pick("Name", &d.Name), pick("Counterparty IBAN", &d.Counterparty), desc("Description", 0),
			desc("Description 2", 1), pick("Currency", &d.Currency), order,
		}},
		basic.Expanded{Child: collection.Table[[]string]{Label: "First rows of the file", Rows: f.Rows[:n], Columns: cols, Select: collection.TableSelectNone}},
		basic.Row{Spacing: 12, Children: []gowaku.Widget{
			basic.Expanded{Child: basic.SizedBox{}},
			control.Button{Label: "Cancel", OnPress: func() { s.SetState(func() { s.mapping = nil }) }},
			control.Button{Label: "Use this mapping", Style: control.ButtonPrimary, OnPress: use},
		}},
	}}
}
