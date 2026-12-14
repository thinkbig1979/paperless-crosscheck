package statement

import (
	"encoding/csv"
	"fmt"
	"io"
	"strings"
	"unicode"
)

// CSVFile is a CSV export read into rows, before its columns are mapped.
type CSVFile struct {
	// Header holds the column names; for a file without a header row it
	// holds "Column 1", "Column 2" and so on.
	Header    []string
	HasHeader bool
	Rows      [][]string
	Separator rune
	Encoding  string
	// firstLine is the line number of Rows[0] in the file, counted from 1.
	firstLine int
}

// Signature names the layout of the file, so that a mapping made for one
// export of a bank is found again for the next.
func (f *CSVFile) Signature() string {
	if !f.HasHeader {
		return fmt.Sprintf("noheader:%d:%q", len(f.Header), f.Separator)
	}
	parts := make([]string, len(f.Header))
	for i, h := range f.Header {
		parts[i] = normalize(h)
	}
	return "header:" + strings.Join(parts, "|")
}

// Mapping says which column holds what; -1 means none. The amount is in
// Amount, or split over Debit and Credit; Direction, when set, gives the sign
// of an unsigned Amount.
type Mapping struct {
	Date         int   `json:"date"`
	Amount       int   `json:"amount"`
	Debit        int   `json:"debit"`
	Credit       int   `json:"credit"`
	Direction    int   `json:"direction"`
	Currency     int   `json:"currency"`
	Name         int   `json:"name"`
	Counterparty int   `json:"counterparty"`
	Account      int   `json:"account"`
	Description  []int `json:"description"`
	// DateOrder is "" to detect it, "DMY" for day first or "MDY" for month
	// first.
	DateOrder string `json:"date_order"`
}

// NewMapping returns a mapping with no column assigned.
func NewMapping() Mapping {
	return Mapping{Date: -1, Amount: -1, Debit: -1, Credit: -1, Direction: -1, Currency: -1, Name: -1, Counterparty: -1, Account: -1}
}

// Complete reports whether m has what a transaction needs: a date and an amount.
func (m Mapping) Complete() bool {
	return m.Date >= 0 && (m.Amount >= 0 || m.Debit >= 0 || m.Credit >= 0)
}

// ReadCSV reads a CSV export: it decodes the text, finds the header row below
// any lines of account details, and detects the separator.
func ReadCSV(data []byte) (*CSVFile, error) {
	text, enc := decode(data)
	text = strings.ReplaceAll(text, "\r\n", "\n")
	lines := strings.Split(text, "\n")

	header, sep := -1, ','
	for i := 0; i < len(lines) && i < 30; i++ {
		s := separator(lines[i])
		fields, err := splitLine(lines[i], s)
		if err != nil || len(fields) < 2 {
			continue
		}
		if m, _ := DetectMapping(fields); m.Complete() {
			header, sep = i, s
			break
		}
	}
	f := &CSVFile{Encoding: enc}
	start := 0
	if header >= 0 {
		start, f.HasHeader = header, true
	} else {
		for i, l := range lines {
			if strings.TrimSpace(l) != "" {
				start, sep = i, separator(l)
				break
			}
		}
	}
	f.Separator = sep
	cr := csv.NewReader(strings.NewReader(strings.Join(lines[start:], "\n")))
	cr.Comma = sep
	cr.LazyQuotes = true
	cr.FieldsPerRecord = -1
	recs, err := cr.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("read CSV: %w", err)
	}
	var rows [][]string
	width := 0
	for _, r := range recs {
		if len(r) == 1 && strings.TrimSpace(r[0]) == "" {
			continue
		}
		for i := range r {
			r[i] = strings.TrimSpace(r[i])
		}
		rows = append(rows, r)
		width = max(width, len(r))
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("the file holds no rows")
	}
	if f.HasHeader {
		f.Header, f.Rows, f.firstLine = rows[0], rows[1:], start+2
	} else {
		f.Rows, f.firstLine = rows, start+1
		for i := 0; i < width; i++ {
			f.Header = append(f.Header, fmt.Sprintf("Column %d", i+1))
		}
	}
	return f, nil
}

func splitLine(line string, sep rune) ([]string, error) {
	cr := csv.NewReader(strings.NewReader(line))
	cr.Comma = sep
	cr.LazyQuotes = true
	cr.FieldsPerRecord = -1
	rec, err := cr.Read()
	if err == io.EOF {
		return nil, nil
	}
	return rec, err
}

// separator picks the field separator of a CSV from a line: the one of
// semicolon, comma and tab that occurs most outside quotes.
func separator(line string) rune {
	counts := map[rune]int{}
	quoted := false
	for _, c := range line {
		switch {
		case c == '"':
			quoted = !quoted
		case !quoted && (c == ';' || c == ',' || c == '\t' || c == '|'):
			counts[c]++
		}
	}
	best := ';'
	for _, c := range []rune{',', '\t', '|'} {
		if counts[c] > counts[best] {
			best = c
		}
	}
	return best
}

// normalize lowers a column name and keeps only its words: "Bedrag (EUR)"
// becomes "bedrag", "Naam / Omschrijving" "naam omschrijving".
func normalize(h string) string {
	h = strings.ToLower(strings.TrimSpace(h))
	if i := strings.Index(h, "("); i > 0 {
		h = h[:i]
	}
	h = strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return r
		}
		return ' '
	}, h)
	return strings.Join(strings.Fields(h), " ")
}

// synonyms are the column names of each role, in EN, NL, DE, FR and ES, most
// specific first. A name matches exactly; for date and amount roles a name
// that holds one of these as a whole word also matches, more weakly.
var synonyms = map[string][]string{
	"date": {"date", "datum", "transaction date", "booking date", "posting date", "completed date", "finished on",
		"buchungstag", "buchungsdatum", "transactiedatum", "boekdatum", "boekingsdatum", "fecha", "fecha operacion",
		"date operation", "date de l operation", "date comptable", "data", "trans date", "started date", "created on"},
	"amount": {"amount", "bedrag", "betrag", "montant", "importe", "importo", "transaction amount", "umsatz",
		"amount eur", "bedrag eur", "betrag eur"},
	"debit": {"debit", "debet", "af", "soll", "withdrawal", "withdrawals", "paid out", "money out", "debit amount",
		"uitgaven", "ausgang", "cargo", "débit", "debe"},
	"credit": {"credit", "bij", "haben", "deposit", "deposits", "paid in", "money in", "credit amount",
		"inkomsten", "eingang", "abono", "crédit", "haber"},
	"direction": {"af bij", "bij af", "debit credit", "credit debit", "d c", "c d", "dc", "cd", "direction",
		"soll haben", "credit debit indicator", "debit credit indicator", "s h"},
	"currency": {"currency", "munt", "währung", "waehrung", "devise", "moneda", "currency code", "ccy"},
	"counterparty": {"counterparty iban", "tegenrekening iban bban", "tegenrekening", "counterparty account",
		"iban tegenpartij", "kontonummer iban", "iban zahlungsbeteiligter", "payee account", "counterparty"},
	"name": {"naam tegenpartij", "name", "naam", "counterparty name", "payee", "beneficiary", "merchant",
		"beguenstigter zahlungspflichtiger", "begünstigter zahlungspflichtiger", "zahlungsbeteiligter",
		"name zahlungsbeteiligter", "empfänger", "auftraggeber", "naam omschrijving", "bénéficiaire", "beneficiario"},
	"account": {"iban bban", "rekening", "account", "auftragskonto", "own account", "rekeningnummer", "iban"},
	"description": {"description", "omschrijving", "omschrijving 1", "omschrijving 2", "omschrijving 3",
		"mededelingen", "verwendungszweck", "buchungstext", "memo", "reference", "details", "narrative",
		"libellé", "libelle", "concepto", "notes", "note", "remittance information"},
}

// DetectMapping assigns columns to roles by their names. It reports false
// when it is not sure: no date, no amount, or several equally good amount
// columns.
func DetectMapping(header []string) (Mapping, bool) {
	m := NewMapping()
	names := make([]string, len(header))
	for i, h := range header {
		names[i] = normalize(h)
	}
	claimed := map[int]bool{}
	sure := true
	// find returns the column whose name matches best: exact synonyms in
	// order of the list, then (if loose) a synonym as a whole word.
	find := func(role string, loose bool) int {
		for _, syn := range synonyms[role] {
			for i, n := range names {
				if !claimed[i] && n == syn {
					return i
				}
			}
		}
		if !loose {
			return -1
		}
		var hits []int
		for i, n := range names {
			if claimed[i] {
				continue
			}
			for _, syn := range synonyms[role] {
				if containsWord(n, syn) {
					hits = append(hits, i)
					break
				}
			}
		}
		switch len(hits) {
		case 0:
			return -1
		case 1:
			return hits[0]
		}
		// Several columns fit equally well: leave the choice to the user
		// rather than prefill a guess.
		sure = false
		return -1
	}
	take := func(i int) int {
		if i >= 0 {
			claimed[i] = true
		}
		return i
	}
	m.Date = take(find("date", true))
	m.Direction = take(find("direction", false))
	m.Amount = take(find("amount", true))
	if m.Amount < 0 {
		m.Debit = take(find("debit", false))
		m.Credit = take(find("credit", false))
	}
	m.Currency = take(find("currency", false))
	m.Counterparty = take(find("counterparty", false))
	m.Name = take(find("name", false))
	m.Account = take(find("account", false))
	for {
		i := find("description", false)
		if i < 0 {
			break
		}
		m.Description = append(m.Description, take(i))
	}
	return m, sure && m.Complete()
}

// containsWord reports whether the words of s include the words of w.
func containsWord(s, w string) bool {
	return s == w || strings.HasPrefix(s, w+" ") || strings.HasSuffix(s, " "+w) || strings.Contains(s, " "+w+" ")
}

// negative and positive are the values of a direction column.
var (
	negative = map[string]bool{"af": true, "debit": true, "debet": true, "d": true, "dbit": true, "db": true, "dr": true,
		"out": true, "uit": true, "soll": true, "s": true, "-": true, "withdrawal": true, "cargo": true, "débit": true}
	positive = map[string]bool{"bij": true, "credit": true, "c": true, "crdt": true, "cr": true, "in": true,
		"haben": true, "h": true, "+": true, "deposit": true, "abono": true, "crédit": true}
)

// Parse turns the rows into transactions with mapping m. Rows without a date
// (totals, balances) are skipped.
func (f *CSVFile) Parse(m Mapping) (Statement, error) {
	st := Statement{Format: "CSV"}
	if !m.Complete() {
		return st, fmt.Errorf("choose a date column and an amount (or debit/credit) column")
	}
	cell := func(r []string, i int) string {
		if i < 0 || i >= len(r) {
			return ""
		}
		return r[i]
	}
	var dates []string
	for k, r := range f.Rows {
		line := f.firstLine + k
		d := cell(r, m.Date)
		if !strings.ContainsAny(d, "0123456789") {
			continue
		}
		amt, err := rowAmount(r, m, cell)
		if err != nil {
			return st, fmt.Errorf("line %d: %w", line, err)
		}
		var desc []string
		for _, i := range m.Description {
			if v := cell(r, i); v != "" {
				desc = append(desc, v)
			}
		}
		dates = append(dates, d)
		st.Transactions = append(st.Transactions, Transaction{
			Line:         line,
			Amount:       amt,
			Currency:     currencyCode(cell(r, m.Currency)),
			Account:      cell(r, m.Account),
			Counterparty: cell(r, m.Counterparty),
			Name:         cell(r, m.Name),
			Description:  strings.Join(desc, " "),
		})
	}
	if len(dates) == 0 {
		return st, fmt.Errorf("no row has a date in the chosen date column")
	}
	df, parsed, ambiguous, err := pickDateFormat(dates, m.DateOrder)
	if err != nil {
		return st, err
	}
	st.DateFormat, st.Ambiguous = df.name, ambiguous && m.DateOrder == ""
	for i := range st.Transactions {
		st.Transactions[i].Date = parsed[i]
	}
	return st, st.finish()
}

func rowAmount(r []string, m Mapping, cell func([]string, int) string) (int64, error) {
	if m.Amount >= 0 {
		amt, err := ParseAmount(cell(r, m.Amount))
		if err != nil {
			return 0, err
		}
		if m.Direction >= 0 {
			dir := strings.ToLower(strings.TrimSpace(cell(r, m.Direction)))
			switch {
			case negative[dir]:
				amt = -abs(amt)
			case positive[dir]:
				amt = abs(amt)
			}
		}
		return amt, nil
	}
	debit, credit := cell(r, m.Debit), cell(r, m.Credit)
	switch {
	case strings.Trim(debit, " 0.,-") != "":
		amt, err := ParseAmount(debit)
		return -abs(amt), err
	case strings.Trim(credit, " 0.,-") != "":
		amt, err := ParseAmount(credit)
		return abs(amt), err
	}
	return 0, nil
}

func abs(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}
