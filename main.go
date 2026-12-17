// Command paperless-crosscheck lists the bank transactions of a statement
// export (CAMT.053, MT940, OFX or CSV) that have no invoice or receipt in
// Paperless-ngx.
package main

import (
	"context"
	"encoding/csv"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/bankai-tensei/gowaku"
	"github.com/bankai-tensei/gowaku/layout"
	"github.com/bankai-tensei/gowaku/text"
	"github.com/bankai-tensei/gowaku/widgets/basic"
	"github.com/bankai-tensei/gowaku/widgets/collection"
	"github.com/bankai-tensei/gowaku/widgets/control"
	"github.com/bankai-tensei/gowaku/widgets/field"

	"github.com/thinkbig1979/paperless-crosscheck/internal/config"
	"github.com/thinkbig1979/paperless-crosscheck/internal/match"
	"github.com/thinkbig1979/paperless-crosscheck/internal/paperless"
	"github.com/thinkbig1979/paperless-crosscheck/internal/statement"
)

// setupGuide explains how to add the amount field to Paperless-ngx.
const setupGuide = "https://github.com/thinkbig1979/paperless-crosscheck/blob/main/docs/paperless-setup.md"

// diagMargin is how many days beyond the window documents are fetched, to
// show the closest document of an unmatched transaction.
const diagMargin = 60

type app struct{ gowaku.StatefulBase }

type appState struct {
	gowaku.StateBase
	cfgPath string
	cfg     config.Config

	fields []paperless.CustomField

	// The loaded statement. csvFile and csvMap are set when it is a CSV, so
	// that its mapping can be changed.
	path    string
	stmt    statement.Statement
	csvFile *statement.CSVFile
	csvMap  statement.Mapping
	// from and to limit the check, both days included. Loading a statement
	// sets them to its first and last dates.
	from, to time.Time
	// mapping, when not nil, shows the column mapping screen.
	mapping *mapping

	busy    bool
	msg     string
	msgSev  control.InfoSeverity
	summary string

	rows      []row // unmatched transactions
	matched   []pairRow
	unclaimed []docRow // documents with an amount no transaction claimed
	empty     []docRow // documents whose amount field is still empty
	tab       int
	sorts     [tabCount]collection.TableSort
}

// themeText holds the text styles the views use.
type themeText struct{ title, body text.Style }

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
		gowaku.Post(func() { s.loadFile(path) })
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
				s.set("Connected, but the server has no monetary custom field, or this token cannot see it. "+
					"Create one under Manage → Custom Fields with data type Monetary: see "+setupGuide, true)
				return
			}
			// Connecting runs alongside loading a statement at start: keep
			// what that reported, such as the warning that a CSV was guessed.
			if s.msg != "" {
				s.SetState(func() { s.busy = false })
				return
			}
			s.set(fmt.Sprintf("Connected. %d monetary field(s) found.", len(money)), false)
		}
	})
}

// statementFilters lists the formats that need no guessing first.
var statementFilters = []gowaku.FileFilter{
	{Name: "Bank statements (CAMT.053, MT940, OFX, CSV)", Patterns: []string{"*.xml", "*.sta", "*.940", "*.mt940", "*.ofx", "*.qfx", "*.csv", "*.txt", "*.tsv"}},
	{Name: "CAMT.053 XML (exact)", Patterns: []string{"*.xml"}},
	{Name: "MT940 (exact)", Patterns: []string{"*.sta", "*.940", "*.mt940", "*.txt"}},
	{Name: "OFX / QFX (exact)", Patterns: []string{"*.ofx", "*.qfx"}},
	{Name: "CSV (columns are guessed)", Patterns: []string{"*.csv", "*.txt", "*.tsv"}},
}

func (s *appState) openFile() {
	gowaku.ShowFileDialog(s.Context(), gowaku.FileDialog{
		Title: "Open bank statement", Folder: s.cfg.LastFolder, Filters: statementFilters,
	}, func(paths []string, err error) {
		gowaku.Post(func() {
			if err != nil {
				s.set("File dialog: "+err.Error(), true)
				return
			}
			if len(paths) > 0 {
				s.loadFile(paths[0])
			}
		})
	})
}

// loadFile reads a statement. A structured format is read as is; a CSV is
// read with its saved or detected mapping, or opens the mapping screen.
func (s *appState) loadFile(path string) {
	data, err := os.ReadFile(path)
	if err != nil {
		s.set(err.Error(), true)
		return
	}
	s.cfg.LastFolder = filepath.Dir(path)
	s.save()
	var st statement.Statement
	switch statement.Sniff(data) {
	case statement.KindCAMT:
		st, err = statement.ParseCAMT(data)
	case statement.KindMT940:
		st, err = statement.ParseMT940(data)
	case statement.KindOFX:
		st, err = statement.ParseOFX(data)
	default:
		f, err := statement.ReadCSV(data)
		if err != nil {
			s.set("Could not read "+filepath.Base(path)+": "+err.Error(), true)
			return
		}
		m, saved := s.cfg.Mappings[f.Signature()]
		sure := saved
		if !saved {
			m, sure = statement.DetectMapping(f.Header)
			sure = sure && f.HasHeader
		}
		if !sure {
			s.openMapping(path, f, m)
			s.setSev("The columns of this CSV could not all be recognised: check the mapping below.", control.SeverityWarning)
			return
		}
		st, err := f.Parse(m)
		if err != nil {
			s.openMapping(path, f, m)
			s.set("Reading with the detected columns failed: "+err.Error()+". Check the mapping below.", true)
			return
		}
		s.useStatement(path, st, f, m)
		return
	}
	if err != nil {
		s.set("Could not read "+filepath.Base(path)+": "+err.Error(), true)
		return
	}
	s.useStatement(path, st, nil, statement.Mapping{})
}

// useStatement makes st the statement to check and says how far it can be
// trusted: exact for structured formats, guessed for CSV.
func (s *appState) useStatement(path string, st statement.Statement, f *statement.CSVFile, m statement.Mapping) {
	s.SetState(func() {
		s.path, s.stmt, s.csvFile, s.csvMap, s.summary = path, st, f, m, ""
		s.rows, s.matched, s.unclaimed, s.empty = nil, nil, nil, nil
		s.from, s.to = st.From, st.To
	})
	s.save()
	msg := fmt.Sprintf("Read %d transactions from %s, %s to %s.", len(st.Transactions), filepath.Base(path), day(st.From), day(st.To))
	if f == nil {
		s.set(msg+" "+st.Format+" states dates, amounts and currency exactly: nothing was guessed.", false)
		return
	}
	msg += fmt.Sprintf(" Dates read as %s. ", st.DateFormat)
	if st.Ambiguous {
		msg += "Day and month could not be told apart in this file: check From and To, or set the date order under Column mapping. "
	}
	s.setSev(msg+guessNote, control.SeverityWarning)
}

func (s *appState) check() {
	s.save()
	c, fieldID := s.client(), s.cfg.FieldID
	fieldCcy := ""
	for _, f := range s.fields {
		if f.ID == fieldID {
			fieldCcy = f.DefaultCurrency()
		}
	}
	opt := match.Options{WindowDays: s.cfg.WindowDays, ToleranceCents: s.cfg.ToleranceCents}
	// The date pickers stay usable while the check runs, so the results are
	// built from the range as it was when Check was pressed.
	from, to := s.from, s.to
	txs := match.Filter(s.stmt.Transactions, from, to, s.cfg.OnlyOutgoing)
	// A receipt may be dated up to the window before or after the payment.
	// match.Run applies the window; the wider fetch only feeds the
	// closest-document hints.
	docFrom, docTo := from.AddDate(0, 0, -opt.WindowDays), to.AddDate(0, 0, opt.WindowDays)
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
			// A value without a currency is in the field's default currency.
			for i := range set.WithAmount {
				if set.WithAmount[i].Currency == "" {
					set.WithAmount[i].Currency = fieldCcy
				}
			}
			s.showResults(txs, set, opt, from, to, docFrom, docTo)
		}
	})
}

func (s *appState) showResults(txs []statement.Transaction, set paperless.DocumentSet, opt match.Options, from, to, docFrom, docTo time.Time) {
	res := match.Run(txs, set.WithAmount, opt)
	allDocs := set.All()
	paired := map[int]bool{}
	for _, d := range res.Matched {
		paired[d.ID] = true
	}
	rows := make([]row, 0, len(res.Unmatched))
	for _, i := range res.Unmatched {
		t := txs[i]
		r := row{tx: t, date: day(t.Date), amount: money(t.Amount, t.Currency), name: displayName(t)}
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
		r := pairRow{tx: t, date: day(t.Date), amount: money(t.Amount, t.Currency), name: displayName(t),
			docID: d.ID, docDate: d.Created, doc: fmt.Sprintf("#%d %s, %s", d.ID, day(d.Created), gapText(t, d)), title: d.Title}
		if h, ok := match.Evidence(t, allDocs, opt.WindowDays); ok {
			if h.Doc.ID == d.ID {
				r.refCheck = fmt.Sprintf("agrees: %q in %s", h.What, h.Where)
			} else {
				r.refCheck = fmt.Sprintf("points to #%d: %q in %s", h.Doc.ID, h.What, h.Where)
			}
		}
		matched = append(matched, r)
	}
	var unclaimed, empty []docRow
	for _, d := range match.Unclaimed(set.WithAmount, res, from, to) {
		unclaimed = append(unclaimed, newDocRow(d))
	}
	// An empty amount may belong to a payment near the edge of the range,
	// so these are listed across the whole window.
	for _, d := range set.EmptyAmount {
		if !d.Created.Before(docFrom) && !d.Created.After(docTo) {
			empty = append(empty, newDocRow(d))
		}
	}
	s.SetState(func() {
		s.rows, s.matched, s.unclaimed, s.empty = rows, matched, unclaimed, empty
		s.sortAll()
		s.summary = fmt.Sprintf("Checked at %s. %s to %s: %d of %d transactions matched; window %d days, documents dated %s to %s.",
			time.Now().Format("15:04:05"), day(from), day(to), len(matched), len(txs), opt.WindowDays, day(docFrom), day(docTo))
	})
	if n := len(set.Unreadable); n > 0 {
		ids := make([]string, n)
		for i, id := range set.Unreadable {
			ids[i] = fmt.Sprintf("#%d", id)
		}
		s.setSev(fmt.Sprintf("%d document(s) hold an amount that could not be read and are listed under missing an amount: %s.",
			n, strings.Join(ids, ", ")), control.SeverityWarning)
		return
	}
	s.set("", false)
}

func day(t time.Time) string { return t.Format("2006-01-02") }

// displayName is the counterparty name, or its account when the name is empty.
func displayName(t statement.Transaction) string {
	if t.Name != "" {
		return t.Name
	}
	return t.Counterparty
}

// gapText says when document d is dated relative to transaction t.
func gapText(t statement.Transaction, d paperless.Document) string {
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
func describeNearest(t statement.Transaction, d paperless.Document, paired bool) string {
	out := fmt.Sprintf("#%d %s, %s", d.ID, day(d.Created), gapText(t, d))
	if paired {
		out += ", paired with another payment"
	}
	return out
}

func (s *appState) export() {
	name := strings.TrimSuffix(filepath.Base(s.path), filepath.Ext(s.path)) + "-unmatched.csv"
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
	w.Write([]string{"Date", "Amount", "Currency", "Name", "Counterparty", "Description", "Closest same amount", "Reference found"})
	for _, r := range rows {
		w.Write([]string{r.date, csvAmount(r.tx.Amount), r.tx.Currency,
			csvText(r.tx.Name), csvText(r.tx.Counterparty), csvText(r.tx.Description),
			csvText(r.nearest), csvText(r.evidence)})
	}
	w.Flush()
	if err := w.Error(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// csvAmount writes cents as a decimal with a comma, as in -14,05.
func csvAmount(cents int64) string {
	sign := ""
	if cents < 0 {
		sign, cents = "-", -cents
	}
	return fmt.Sprintf("%s%d,%02d", sign, cents/100, cents%100)
}

// csvText keeps a spreadsheet from reading a cell as a formula. Names and
// descriptions come from whoever paid or was paid, so a leading =, +, -, @,
// tab or carriage return gets a quote in front.
func csvText(v string) string {
	if v != "" && strings.ContainsRune("=+-@\t\r", rune(v[0])) {
		return "'" + v
	}
	return v
}

func (s *appState) Build(ctx gowaku.BuildContext) gowaku.Widget {
	th := basic.ThemeOf(ctx)
	tt := themeText{title: th.Text.Title, body: th.Text.Body}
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
	if s.path != "" && s.cfg.FieldID != 0 && rangeOK && s.mapping == nil {
		checkPress = idle(s.check)
	}
	var resetRange, editMapping, exportPress func()
	if s.path != "" {
		resetRange = func() { s.SetState(func() { s.from, s.to = s.stmt.From, s.stmt.To }) }
	}
	if s.csvFile != nil && s.mapping == nil {
		editMapping = func() { s.openMapping(s.path, s.csvFile, s.csvMap) }
	}
	if len(s.rows) > 0 {
		exportPress = s.export
	}
	fileLabel := "No statement loaded. CAMT.053, MT940 and OFX are read exactly; CSV needs guessing."
	if s.path != "" {
		how := s.stmt.Format + ", exact"
		if s.csvFile != nil {
			how = "CSV, columns guessed"
		}
		fileLabel = fmt.Sprintf("%s (%s; %d transactions, %s to %s)", filepath.Base(s.path), how,
			len(s.stmt.Transactions), day(s.stmt.From), day(s.stmt.To))
	}
	status := s.msg
	if s.busy {
		status = "Working…"
	}

	var body gowaku.Widget
	if s.mapping != nil {
		body = s.mappingView(tt)
	} else {
		tables := s.resultTabs()
		body = basic.Column{Spacing: 12, Cross: layout.CrossStretch, Children: []gowaku.Widget{
			basic.Text{Content: s.summary, Style: th.Text.Body},
			basic.Expanded{Child: control.Tabs{
				Label: "Results", Selected: s.tab,
				OnChange: func(i int) { s.SetState(func() { s.tab = i }) },
				Pages: []control.TabPage{
					{Label: fmt.Sprintf("Unmatched transactions (%d)", len(s.rows)), Child: tables[tabUnmatched]},
					{Label: fmt.Sprintf("Matched (%d)", len(s.matched)), Child: tables[tabMatched]},
					{Label: fmt.Sprintf("Documents without a payment (%d)", len(s.unclaimed)), Child: tables[tabUnclaimed]},
					{Label: fmt.Sprintf("Documents missing an amount (%d)", len(s.empty)), Child: tables[tabEmpty]},
				},
			}},
		}}
	}

	return basic.Pad(16, basic.Column{Spacing: 12, Cross: layout.CrossStretch, Children: []gowaku.Widget{
		basic.Text{Content: "Paperless Cross-Check", Style: th.Text.Title},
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
			control.Button{Label: "Open statement…", OnPress: idle(s.openFile)},
			basic.Expanded{Child: basic.Text{Content: fileLabel, Style: th.Text.Body}},
			control.Button{Label: "Column mapping…", OnPress: editMapping},
		}},
		basic.Row{Spacing: 12, Cross: layout.CrossEnd, Children: []gowaku.Widget{
			basic.SizedBox{Width: 180, Child: field.DatePicker{
				Label: "From", Placeholder: "Open a statement", Value: s.from, Max: s.to, InitialMonth: s.from,
				OnChange: func(t time.Time) { s.SetState(func() { s.from = t }) },
			}},
			basic.SizedBox{Width: 180, Child: field.DatePicker{
				Label: "To", Placeholder: "Open a statement", Value: s.to, Min: s.from, InitialMonth: s.to,
				OnChange: func(t time.Time) { s.SetState(func() { s.to = t }) },
			}},
			control.Button{Label: "Use statement dates", OnPress: resetRange},
			basic.Expanded{Child: basic.SizedBox{}},
			control.Button{Label: "Check", Style: control.ButtonPrimary, OnPress: checkPress},
			control.Button{Label: "Export unmatched…", OnPress: exportPress},
		}},
		control.InfoBar{
			Open: status != "", Message: status, Severity: s.msgSev,
			OnClose: func() { s.SetState(func() { s.msg = "" }) },
		},
		basic.Expanded{Child: body},
	}})
}

func main() {
	if err := gowaku.Run(gowaku.App{
		Title:  "Paperless Cross-Check",
		Width:  1200,
		Height: 800,
		Home:   app{},
	}); err != nil {
		log.Fatal(err)
	}
}
