// Command paperless-crosscheck lists the bank transactions of a bunq CSV export
// that have no invoice or receipt in Paperless-ngx.
package main

import (
	"context"
	"encoding/csv"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/bankai-tensei/gowaku"
	"github.com/bankai-tensei/gowaku/layout"
	"github.com/bankai-tensei/gowaku/widgets/basic"
	"github.com/bankai-tensei/gowaku/widgets/collection"
	"github.com/bankai-tensei/gowaku/widgets/control"
	"github.com/bankai-tensei/gowaku/widgets/field"

	"github.com/edwin/paperless-crosscheck/internal/bunq"
	"github.com/edwin/paperless-crosscheck/internal/config"
	"github.com/edwin/paperless-crosscheck/internal/match"
	"github.com/edwin/paperless-crosscheck/internal/paperless"
)

// row is a transaction ready to show, with its strings formatted once.
type row struct {
	tx                 bunq.Transaction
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
	tx                   bunq.Transaction
	date, amount, name   string
	docID                int
	doc, title, refCheck string
}

// docRow is a document on its own.
type docRow struct {
	id                  int
	date, amount, title string
}

func newDocRow(d paperless.Document) docRow {
	r := docRow{id: d.ID, date: day(d.Created), title: d.Title}
	if d.Amount != 0 {
		r.amount = money(d.Amount)
	}
	return r
}

// The tabs of the results.
const (
	tabUnmatched = iota
	tabMatched
	tabUnclaimed
	tabEmpty
)

// diagMargin is how many days beyond the window documents are fetched, to
// show the closest document of an unmatched transaction.
const diagMargin = 60

type app struct{ gowaku.StatefulBase }

type appState struct {
	gowaku.StateBase
	cfgPath string
	cfg     config.Config

	fields  []paperless.CustomField
	csvPath string
	stmt    bunq.Statement
	// from and to limit the check, both days included. Opening a statement
	// sets them to its first and last dates.
	from, to time.Time

	busy      bool
	msg       string
	msgSev    control.InfoSeverity
	summary   string
	rows      []row // unmatched transactions
	matched   []pairRow
	unclaimed []docRow // documents with an amount no transaction claimed
	empty     []docRow // documents whose amount field is still empty
	tab       int
	sort      collection.TableSort
}

func (app) CreateState() gowaku.State { return &appState{} }

func (s *appState) InitState() {
	s.cfg = config.Default()
	p, err := config.Path()
	if err != nil {
		s.msg, s.msgSev = "No config directory: "+err.Error(), control.SeverityError
		return
	}
	s.cfgPath = p
	if s.cfg, err = config.Load(p); err != nil {
		s.msg, s.msgSev = "Could not read settings: "+err.Error(), control.SeverityError
	}
	if s.cfg.URL != "" && s.cfg.Token != "" {
		s.loadFields()
	}
	// A statement given on the command line, as by "Open with", is read
	// once the window runs.
	if len(os.Args) > 1 {
		path := os.Args[1]
		gowaku.Post(func() { s.loadCSV(path) })
	}
}

func (s *appState) client() *paperless.Client {
	return &paperless.Client{BaseURL: strings.TrimSpace(s.cfg.URL), Token: strings.TrimSpace(s.cfg.Token)}
}

func (s *appState) save() {
	if s.cfgPath == "" {
		return
	}
	if err := config.Save(s.cfgPath, s.cfg); err != nil {
		s.msg, s.msgSev = "Could not save settings: "+err.Error(), control.SeverityError
	}
}

func (s *appState) set(msg string, isErr bool) {
	sev := control.SeverityInfo
	if isErr {
		sev = control.SeverityError
	}
	s.setSev(msg, sev)
}

func (s *appState) setSev(msg string, sev control.InfoSeverity) {
	s.SetState(func() { s.msg, s.msgSev, s.busy = msg, sev, false })
}

// background runs fn off the UI goroutine and hands its result back.
func (s *appState) background(fn func() func()) {
	s.SetState(func() { s.busy, s.msg = true, "" })
	go func() {
		done := fn()
		gowaku.Post(func() {
			if s.Mounted() {
				done()
			}
		})
	}()
}

func (s *appState) loadFields() {
	s.save()
	c := s.client()
	s.background(func() func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		fs, err := c.CustomFields(ctx)
		return func() {
			if err != nil {
				s.set("Could not load custom fields: "+err.Error(), true)
				return
			}
			var money []paperless.CustomField
			for _, f := range fs {
				if f.DataType == "monetary" {
					money = append(money, f)
				}
			}
			s.SetState(func() { s.fields = money })
			if len(money) == 0 {
				s.set("Connected, but the server has no monetary custom field. Create one under Manage → Custom Fields.", true)
				return
			}
			s.set(fmt.Sprintf("Connected. %d monetary field(s) found.", len(money)), false)
		}
	})
}

func (s *appState) openCSV() {
	gowaku.ShowFileDialog(s.Context(), gowaku.FileDialog{
		Title:   "Open bunq statement",
		Folder:  s.cfg.LastFolder,
		Filters: []gowaku.FileFilter{{Name: "CSV files", Patterns: []string{"*.csv"}}},
	}, func(paths []string, err error) {
		gowaku.Post(func() {
			if err != nil {
				s.set("File dialog: "+err.Error(), true)
				return
			}
			if len(paths) > 0 {
				s.loadCSV(paths[0])
			}
		})
	})
}

// loadCSV reads a bunq statement and sets the date range to its first and
// last dates.
func (s *appState) loadCSV(path string) {
	f, err := os.Open(path)
	if err != nil {
		s.set(err.Error(), true)
		return
	}
	defer f.Close()
	st, err := bunq.Parse(f)
	if err != nil {
		s.set("Could not read "+filepath.Base(path)+": "+err.Error(), true)
		return
	}
	s.SetState(func() {
		s.csvPath, s.stmt, s.summary = path, st, ""
		s.rows, s.matched, s.unclaimed, s.empty = nil, nil, nil, nil
		s.from, s.to = st.From, st.To
		s.cfg.LastFolder = filepath.Dir(path)
	})
	s.save()
	msg := fmt.Sprintf("Read %d transactions from %s, %s to %s (dates read as %s).",
		len(st.Transactions), filepath.Base(path), day(st.From), day(st.To), st.DateFormat)
	if st.Ambiguous {
		s.setSev(msg+" Day and month could not be told apart in this file: check that the From and To dates are right.", control.SeverityWarning)
		return
	}
	s.set(msg, false)
}

func (s *appState) check() {
	s.save()
	c, fieldID := s.client(), s.cfg.FieldID
	opt := match.Options{WindowDays: s.cfg.WindowDays, ToleranceCents: s.cfg.ToleranceCents}
	txs := match.Filter(s.stmt.Transactions, s.from, s.to, s.cfg.OnlyOutgoing)
	// A receipt may be dated up to the window before or after the payment.
	// match.Run applies the window; the wider fetch only feeds the
	// closest-document hints.
	docFrom, docTo := s.from.AddDate(0, 0, -opt.WindowDays), s.to.AddDate(0, 0, opt.WindowDays)
	fetchFrom, fetchTo := docFrom.AddDate(0, 0, -diagMargin), docTo.AddDate(0, 0, diagMargin)
	s.background(func() func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		set, err := c.Documents(ctx, fieldID, fetchFrom, fetchTo)
		return func() {
			if err != nil {
				s.set("Could not load documents: "+err.Error(), true)
				return
			}
			res := match.Run(txs, set.WithAmount, opt)
			allDocs := set.All()
			paired := map[int]bool{}
			for _, d := range res.Matched {
				paired[d.ID] = true
			}
			rows := make([]row, 0, len(res.Unmatched))
			for _, i := range res.Unmatched {
				t := txs[i]
				r := row{tx: t, date: day(t.Date), amount: money(t.Amount), name: displayName(t)}
				if d, ok := match.Nearest(t, set.WithAmount, opt.ToleranceCents); ok {
					r.nearestID, r.nearest = d.ID, describeNearest(t, d, paired[d.ID])
				}
				if h, ok := match.Evidence(t, allDocs, opt.WindowDays); ok {
					r.evidenceID = h.Doc.ID
					r.evidence = fmt.Sprintf("#%d: %q in %s, %s", h.Doc.ID, h.What, h.Where, gapText(t, h.Doc))
				}
				rows = append(rows, r)
			}
			var matched []pairRow
			for i, d := range res.Matched {
				t := txs[i]
				r := pairRow{tx: t, date: day(t.Date), amount: money(t.Amount), name: displayName(t),
					docID: d.ID, doc: fmt.Sprintf("#%d %s, %s", d.ID, day(d.Created), gapText(t, d)), title: d.Title}
				if h, ok := match.Evidence(t, allDocs, opt.WindowDays); ok {
					if h.Doc.ID == d.ID {
						r.refCheck = fmt.Sprintf("agrees: %q in %s", h.What, h.Where)
					} else {
						r.refCheck = fmt.Sprintf("points to #%d: %q in %s", h.Doc.ID, h.What, h.Where)
					}
				}
				matched = append(matched, r)
			}
			sort.Slice(matched, func(i, j int) bool { return matched[i].tx.Date.Before(matched[j].tx.Date) })
			var unclaimed, empty []docRow
			for _, d := range match.Unclaimed(set.WithAmount, res, s.from, s.to) {
				unclaimed = append(unclaimed, newDocRow(d))
			}
			// An empty amount may belong to a payment near the edge of the range,
			// so these are listed across the whole window.
			for _, d := range set.EmptyAmount {
				if !d.Created.Before(docFrom) && !d.Created.After(docTo) {
					empty = append(empty, newDocRow(d))
				}
			}
			for _, l := range [][]docRow{unclaimed, empty} {
				sort.Slice(l, func(i, j int) bool { return l[i].date < l[j].date })
			}
			s.SetState(func() {
				s.rows, s.matched, s.unclaimed, s.empty = rows, matched, unclaimed, empty
				s.applySort()
				s.summary = fmt.Sprintf("Checked at %s. %s to %s: %d of %d transactions matched; window %d days, documents dated %s to %s.",
					time.Now().Format("15:04:05"), day(s.from), day(s.to), len(matched), len(txs), opt.WindowDays, day(docFrom), day(docTo))
			})
			s.set("", false)
		}
	})
}

func day(t time.Time) string { return t.Format("2006-01-02") }

// displayName is the counterparty name, or its IBAN when the name is empty.
func displayName(t bunq.Transaction) string {
	if t.Name != "" {
		return t.Name
	}
	return t.Counterparty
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

// docTable lists documents; a double click opens one in Paperless.
func (s *appState) docTable(label string, rows []docRow, withAmount bool) gowaku.Widget {
	cols := []collection.TableColumn[docRow]{
		{Title: "Document", Width: 90, Text: func(r docRow) string { return fmt.Sprintf("#%d", r.id) }},
		{Title: "Date", Width: 110, Text: func(r docRow) string { return r.date }},
	}
	if withAmount {
		cols = append(cols, collection.TableColumn[docRow]{Title: "Amount", Width: 120, Trailing: true, Text: func(r docRow) string { return r.amount }})
	}
	cols = append(cols, collection.TableColumn[docRow]{Title: "Title", Width: 640, Text: func(r docRow) string { return r.title }})
	return collection.Table[docRow]{
		Label: label, Rows: rows, Columns: cols,
		OnActivate: func(i int) {
			if i < len(rows) {
				s.openDoc(rows[i].id)
			}
		},
	}
}

// gapText says when document d is dated relative to transaction t.
func gapText(t bunq.Transaction, d paperless.Document) string {
	gap := int(d.Created.Sub(t.Date).Hours() / 24)
	switch {
	case gap < 0:
		return fmt.Sprintf("%d days before", -gap)
	case gap > 0:
		return fmt.Sprintf("%d days after", gap)
	}
	return "same day"
}

// describeNearest says how far document d is from transaction t, as in
// "#534 2026-10-18, 8 days before".
func describeNearest(t bunq.Transaction, d paperless.Document, paired bool) string {
	out := fmt.Sprintf("#%d %s, %s", d.ID, day(d.Created), gapText(t, d))
	if paired {
		out += ", paired with another payment"
	}
	return out
}

func money(cents int64) string {
	sign := ""
	if cents < 0 {
		sign, cents = "-", -cents
	}
	return fmt.Sprintf("%s€ %d,%02d", sign, cents/100, cents%100)
}

func (s *appState) applySort() {
	by := s.sort
	if by.Order == collection.SortNone {
		by = collection.TableSort{Column: 0, Order: collection.SortAscending}
	}
	less := func(a, b row) bool {
		switch by.Column {
		case 1:
			return a.tx.Amount < b.tx.Amount
		case 2:
			return strings.ToLower(a.name) < strings.ToLower(b.name)
		}
		return a.tx.Date.Before(b.tx.Date)
	}
	sort.SliceStable(s.rows, func(i, j int) bool {
		if by.Order == collection.SortDescending {
			return less(s.rows[j], s.rows[i])
		}
		return less(s.rows[i], s.rows[j])
	})
}

func (s *appState) export() {
	name := "unmatched.csv"
	if s.csvPath != "" {
		name = strings.TrimSuffix(filepath.Base(s.csvPath), ".csv") + "-unmatched.csv"
	}
	gowaku.ShowFileDialog(s.Context(), gowaku.FileDialog{
		Title: "Save unmatched transactions", Save: true, Name: name, Folder: s.cfg.LastFolder,
		Filters: []gowaku.FileFilter{{Name: "CSV files", Patterns: []string{"*.csv"}}},
	}, func(paths []string, err error) {
		gowaku.Post(func() {
			if err != nil || len(paths) == 0 {
				if err != nil {
					s.set("File dialog: "+err.Error(), true)
				}
				return
			}
			if err := writeCSV(paths[0], s.rows); err != nil {
				s.set("Could not save: "+err.Error(), true)
				return
			}
			s.set("Saved "+paths[0], false)
		})
	})
}

func writeCSV(path string, rows []row) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	w := csv.NewWriter(f)
	w.Comma = ';'
	w.Write([]string{"Date", "Amount", "Name", "Counterparty", "Description"})
	for _, r := range rows {
		w.Write([]string{r.date, strings.ReplaceAll(fmt.Sprintf("%.2f", float64(r.tx.Amount)/100), ".", ","),
			r.tx.Name, r.tx.Counterparty, r.tx.Description})
	}
	w.Flush()
	if err := w.Error(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func (s *appState) Build(ctx gowaku.BuildContext) gowaku.Widget {
	th := basic.ThemeOf(ctx)
	idle := func(fn func()) func() {
		if s.busy {
			return nil
		}
		return fn
	}

	fieldOpts := make([]field.DropdownOption[int], len(s.fields))
	for i, f := range s.fields {
		fieldOpts[i] = field.DropdownOption[int]{Value: f.ID, Label: f.Name}
	}

	var checkPress func()
	rangeOK := !s.from.IsZero() && !s.to.IsZero() && !s.from.After(s.to)
	if s.csvPath != "" && s.cfg.FieldID != 0 && rangeOK {
		checkPress = idle(s.check)
	}
	var resetRange func()
	if s.csvPath != "" {
		resetRange = func() { s.SetState(func() { s.from, s.to = s.stmt.From, s.stmt.To }) }
	}
	var exportPress func()
	if len(s.rows) > 0 {
		exportPress = s.export
	}
	csvLabel := "No statement loaded"
	if s.csvPath != "" {
		csvLabel = fmt.Sprintf("%s (%d transactions, %s to %s)", filepath.Base(s.csvPath),
			len(s.stmt.Transactions), day(s.stmt.From), day(s.stmt.To))
	}
	status := s.msg
	if s.busy {
		status = "Working…"
	}

	return basic.Pad(16, basic.Column{Spacing: 12, Cross: layout.CrossStretch, Children: []gowaku.Widget{
		basic.Text{Content: "Paperless cross-check", Style: th.Text.Title},
		basic.Row{Spacing: 12, Cross: layout.CrossEnd, Children: []gowaku.Widget{
			basic.Expanded{Flex: 2, Child: field.Input{
				Label: "Paperless URL", Placeholder: "https://paperless.example.com", Value: s.cfg.URL,
				OnChange: func(v string) { s.SetState(func() { s.cfg.URL = v }) },
			}},
			basic.Expanded{Flex: 2, Child: field.Input{
				Label: "API token", Obscure: true, Value: s.cfg.Token,
				OnChange: func(v string) { s.SetState(func() { s.cfg.Token = v }) },
			}},
			control.Button{Label: "Connect", OnPress: idle(s.loadFields)},
		}},
		basic.Row{Spacing: 12, Cross: layout.CrossEnd, Children: []gowaku.Widget{
			basic.SizedBox{Width: 220, Child: field.DropdownMenu[int]{
				Label: "Amount field", Placeholder: "Connect first", Value: s.cfg.FieldID, Options: fieldOpts,
				OnChange: func(v int) { s.SetState(func() { s.cfg.FieldID = v }); s.save() },
			}},
			basic.SizedBox{Width: 150, Child: field.NumberField{
				Label: "Date window (days)", Value: float64(s.cfg.WindowDays), Min: 0, Max: 365, Step: 1,
				OnChange: func(v float64) { s.SetState(func() { s.cfg.WindowDays = int(v) }) },
			}},
			basic.SizedBox{Width: 150, Child: field.NumberField{
				Label: "Tolerance (cents)", Value: float64(s.cfg.ToleranceCents), Min: 0, Max: 10000, Step: 1,
				OnChange: func(v float64) { s.SetState(func() { s.cfg.ToleranceCents = int64(v) }) },
			}},
			control.Checkbox{
				Label: "Outgoing payments only", Value: s.cfg.OnlyOutgoing,
				OnChange: func(v bool) { s.SetState(func() { s.cfg.OnlyOutgoing = v }) },
			},
		}},
		basic.Row{Spacing: 12, Cross: layout.CrossCenter, Children: []gowaku.Widget{
			control.Button{Label: "Open bunq CSV…", OnPress: idle(s.openCSV)},
			basic.Expanded{Child: basic.Text{Content: csvLabel, Style: th.Text.Body}},
		}},
		basic.Row{Spacing: 12, Cross: layout.CrossEnd, Children: []gowaku.Widget{
			basic.SizedBox{Width: 180, Child: field.DatePicker{
				Label: "From", Placeholder: "Open a CSV", Value: s.from, Max: s.to, InitialMonth: s.from,
				OnChange: func(t time.Time) { s.SetState(func() { s.from = t }) },
			}},
			basic.SizedBox{Width: 180, Child: field.DatePicker{
				Label: "To", Placeholder: "Open a CSV", Value: s.to, Min: s.from, InitialMonth: s.to,
				OnChange: func(t time.Time) { s.SetState(func() { s.to = t }) },
			}},
			control.Button{Label: "Use CSV dates", OnPress: resetRange},
			basic.Expanded{Child: basic.SizedBox{}},
			control.Button{Label: "Check", Style: control.ButtonPrimary, OnPress: checkPress},
			control.Button{Label: "Export unmatched…", OnPress: exportPress},
		}},
		control.InfoBar{
			Open: status != "", Message: status,
			Severity: s.msgSev,
			OnClose:  func() { s.SetState(func() { s.msg = "" }) },
		},
		basic.Text{Content: s.summary, Style: th.Text.Body},
		basic.Expanded{Child: control.Tabs{
			Label: "Results", Selected: s.tab,
			OnChange: func(i int) { s.SetState(func() { s.tab = i }) },
			Pages: []control.TabPage{
				{Label: fmt.Sprintf("Unmatched transactions (%d)", len(s.rows)), Child: s.unmatchedTable()},
				{Label: fmt.Sprintf("Matched (%d)", len(s.matched)), Child: s.matchedTable()},
				{Label: fmt.Sprintf("Documents without a payment (%d)", len(s.unclaimed)),
					Child: s.docTable("Documents with an amount that no transaction matched", s.unclaimed, true)},
				{Label: fmt.Sprintf("Documents missing an amount (%d)", len(s.empty)),
					Child: s.docTable("Documents whose amount field is empty", s.empty, false)},
			},
		}},
	}})
}

func (s *appState) unmatchedTable() gowaku.Widget {
	return collection.Table[row]{
		Label: "Transactions without a document",
		Rows:  s.rows,
		Sort:  s.sort,
		OnSort: func(ts collection.TableSort) {
			s.SetState(func() { s.sort = ts; s.applySort() })
		},
		Columns: []collection.TableColumn[row]{
			{Title: "Date", Width: 110, Sortable: true, Text: func(r row) string { return r.date }},
			{Title: "Amount", Width: 120, Sortable: true, Trailing: true, Text: func(r row) string { return r.amount }},
			{Title: "Name", Width: 240, Sortable: true, Text: func(r row) string { return r.name }},
			{Title: "Closest same amount", Width: 300, Text: func(r row) string { return r.nearest }},
			{Title: "Reference found", Width: 340, Text: func(r row) string { return r.evidence }},
			{Title: "Description", Width: 360, Text: func(r row) string { return r.tx.Description }},
		},
		OnActivate: func(i int) {
			if i >= len(s.rows) {
				return
			}
			id := s.rows[i].nearestID
			if id == 0 {
				id = s.rows[i].evidenceID
			}
			s.openDoc(id)
		},
	}
}

func (s *appState) matchedTable() gowaku.Widget {
	return collection.Table[pairRow]{
		Label: "Transactions and their documents",
		Rows:  s.matched,
		Columns: []collection.TableColumn[pairRow]{
			{Title: "Date", Width: 110, Text: func(r pairRow) string { return r.date }},
			{Title: "Amount", Width: 120, Trailing: true, Text: func(r pairRow) string { return r.amount }},
			{Title: "Name", Width: 220, Text: func(r pairRow) string { return r.name }},
			{Title: "Document", Width: 260, Text: func(r pairRow) string { return r.doc }},
			{Title: "Reference check", Width: 300, Text: func(r pairRow) string { return r.refCheck }},
			{Title: "Document title", Width: 360, Text: func(r pairRow) string { return r.title }},
		},
		OnActivate: func(i int) {
			if i < len(s.matched) {
				s.openDoc(s.matched[i].docID)
			}
		},
	}
}

func main() {
	if err := gowaku.Run(gowaku.App{
		Title:  "Paperless cross-check",
		Width:  1100,
		Height: 720,
		Home:   app{},
	}); err != nil {
		log.Fatal(err)
	}
}
