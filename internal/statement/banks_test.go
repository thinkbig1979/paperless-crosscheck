package statement

import (
	"strings"
	"testing"
	"time"

	"golang.org/x/text/encoding/charmap"
)

func date(y, m, d int) time.Time { return time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC) }

// want checks the transactions of a statement on the fields that matter.
func want(t *testing.T, st Statement, err error, rows ...Transaction) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Transactions) != len(rows) {
		t.Fatalf("got %d transactions, want %d: %+v", len(st.Transactions), len(rows), st.Transactions)
	}
	for i, w := range rows {
		g := st.Transactions[i]
		if !g.Date.Equal(w.Date) || g.Amount != w.Amount || g.Currency != w.Currency || g.Name != w.Name ||
			g.Counterparty != w.Counterparty || !strings.Contains(g.Description, w.Description) {
			t.Errorf("row %d:\n got %+v\nwant %+v", i, g, w)
		}
	}
}

func TestINGNetherlands(t *testing.T) {
	// ING: YYYYMMDD dates, unsigned amounts with an "Af Bij" column.
	in := `"Datum","Naam / Omschrijving","Rekening","Tegenrekening","Code","Af Bij","Bedrag (EUR)","Mutatiesoort","Mededelingen"
"20261002","Landlord BV","NL00INGB0000000001","NL00ABNA0000000002","OV","Af","7.260,00","Overschrijving","Rent oktober"
"20261003","Client BV","NL00INGB0000000001","NL00RABO0000000003","OV","Bij","1.500,00","Overschrijving","Invoice 2026-12"
`
	st, err := ParseAuto([]byte(in))
	want(t, st, err,
		Transaction{Date: date(2026, 10, 2), Amount: -726000, Name: "Landlord BV", Counterparty: "NL00ABNA0000000002", Description: "Rent oktober"},
		Transaction{Date: date(2026, 10, 3), Amount: 150000, Name: "Client BV", Counterparty: "NL00RABO0000000003", Description: "Invoice 2026-12"},
	)
	if st.DateFormat != "YYYYMMDD" {
		t.Errorf("date format = %s", st.DateFormat)
	}
}

func TestRabobank(t *testing.T) {
	// Rabobank: signed amounts with a plus, currency column, three description columns.
	in := `"IBAN/BBAN","Munt","BIC","Volgnr","Datum","Rentedatum","Bedrag","Saldo na trn","Tegenrekening IBAN/BBAN","Naam tegenpartij","Naam uiteindelijke partij","Naam initiërende partij","BIC tegenpartij","Code","Batch ID","Transactiereferentie","Machtigingskenmerk","Incassant ID","Betalingskenmerk","Omschrijving-1","Omschrijving-2","Omschrijving-3"
"NL00RABO0000000001","EUR","RABONL2U","000000000000001","2026-10-02","2026-10-02","-14,05","+985,95","","Hostco GmbH","","","","bc","","","","","","Invoice 123456","Server","",
"NL00RABO0000000001","EUR","RABONL2U","000000000000002","2026-10-03","2026-10-03","+100,00","+1085,95","NL00INGB0000000009","J. Jansen","","","","cb","","","","","","Refund","",""
`
	st, err := ParseAuto([]byte(in))
	want(t, st, err,
		Transaction{Date: date(2026, 10, 2), Amount: -1405, Currency: "EUR", Name: "Hostco GmbH", Description: "Invoice 123456 Server"},
		Transaction{Date: date(2026, 10, 3), Amount: 10000, Currency: "EUR", Name: "J. Jansen", Counterparty: "NL00INGB0000000009", Description: "Refund"},
	)
}

func TestSparkasseWindows1252WithPreamble(t *testing.T) {
	// German export: lines above the header, Windows-1252 umlauts, DD.MM.YY dates.
	in := "Umsatzanzeige;Konto DE00 1234\n\n" +
		`"Auftragskonto";"Buchungstag";"Valutadatum";"Buchungstext";"Verwendungszweck";"Beguenstigter/Zahlungspflichtiger";"Kontonummer/IBAN";"BIC (SWIFT-Code)";"Betrag";"Waehrung";"Info"` + "\n" +
		`"DE00123";"30.10.26";"30.10.26";"FOLGELASTSCHRIFT";"Rechnung 4711 Müller";"Stadtwerke München";"DE00700000000000000001";"BYLADEM1";"-1.234,56";"EUR";"Umsatz gebucht"` + "\n"
	enc, err := charmap.Windows1252.NewEncoder().String(in)
	if err != nil {
		t.Fatal(err)
	}
	f, err := ReadCSV([]byte(enc))
	if err != nil {
		t.Fatal(err)
	}
	if f.Encoding != "Windows-1252" || !f.HasHeader {
		t.Errorf("encoding = %s, header = %v", f.Encoding, f.HasHeader)
	}
	st, err := ParseAuto([]byte(enc))
	want(t, st, err, Transaction{Date: date(2026, 10, 30), Amount: -123456, Currency: "EUR",
		Name: "Stadtwerke München", Counterparty: "DE00700000000000000001", Description: "Rechnung 4711 Müller"})
}

func TestUSBankMonthFirst(t *testing.T) {
	in := "Details,Posting Date,Description,Amount,Type,Balance,Check or Slip #\n" +
		"DEBIT,10/13/2026,\"AMAZON MKTPL, SEATTLE\",-45.10,ACH_DEBIT,954.90,\n" +
		"CREDIT,10/02/2026,PAYROLL,\"1,000.00\",ACH_CREDIT,1000.00,\n"
	st, err := ParseAuto([]byte(in))
	want(t, st, err,
		Transaction{Date: date(2026, 10, 13), Amount: -4510, Description: "AMAZON MKTPL, SEATTLE"},
		Transaction{Date: date(2026, 10, 2), Amount: 100000, Description: "PAYROLL"},
	)
	if st.DateFormat != "MM/DD/YYYY" {
		t.Errorf("date format = %s, want month first (13 cannot be a month)", st.DateFormat)
	}
}

func TestDebitCreditColumns(t *testing.T) {
	in := "Date,Description,Paid out,Paid in,Balance\n" +
		"02 Oct 2026,Coffee,3.20,,96.80\n" +
		"03 Oct 2026,Salary,,\"2,000.00\",2096.80\n" +
		",Closing balance,,,2096.80\n"
	st, err := ParseAuto([]byte(in))
	want(t, st, err,
		Transaction{Date: date(2026, 10, 2), Amount: -320, Description: "Coffee"},
		Transaction{Date: date(2026, 10, 3), Amount: 200000, Description: "Salary"},
	)
}

func TestUnsureAmountNeedsMapping(t *testing.T) {
	// Wise: several columns hold an amount, so the user must pick one.
	header := []string{"ID", "Status", "Direction", "Created on", "Finished on", "Source fee amount", "Source amount (after fees)", "Target amount (after fees)", "Target name", "Reference"}
	m, ok := DetectMapping(header)
	if ok {
		t.Errorf("want unsure with several amount columns, got %+v", m)
	}
	if m.Date != 4 || m.Direction != 2 || m.Amount != -1 {
		t.Errorf("date = %d (want Finished on), direction = %d, amount = %d (want none: the user picks)", m.Date, m.Direction, m.Amount)
	}
	in := strings.Join(header, ",") + "\n" +
		"T1,COMPLETED,OUT,2026-05-27 14:47:20,2026-05-27 14:47:38,0,25.50,25.50,Shop,Order 9\n"
	if _, err := ParseAuto([]byte(in)); err == nil {
		t.Error("ParseAuto must not guess the amount column")
	}
	f, _ := ReadCSV([]byte(in))
	m.Amount = 6
	m.Name = 8
	m.Description = []int{9}
	st, err := f.Parse(m)
	want(t, st, err, Transaction{Date: date(2026, 5, 27), Amount: -2550, Name: "Shop", Description: "Order 9"})
}

func TestNoHeaderAndDateOrder(t *testing.T) {
	// ABN AMRO TXT export: tab-separated, no header row.
	in := "123456789\tEUR\t20261002\t1000,00\t990,00\t20261002\t-10,00\tBEA NR:123 Bakker\n" +
		"123456789\tEUR\t20261005\t990,00\t1990,00\t20261005\t1000,00\tSalaris\n"
	f, err := ReadCSV([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	if f.HasHeader || len(f.Header) != 8 || f.Header[0] != "Column 1" || len(f.Rows) != 2 {
		t.Fatalf("header = %v (has %v), rows = %d", f.Header, f.HasHeader, len(f.Rows))
	}
	if !strings.HasPrefix(f.Signature(), "noheader:8:") {
		t.Errorf("signature = %s", f.Signature())
	}
	m := NewMapping()
	m.Date, m.Amount, m.Currency, m.Description = 2, 6, 1, []int{7}
	st, err := f.Parse(m)
	want(t, st, err,
		Transaction{Date: date(2026, 10, 2), Amount: -1000, Currency: "EUR", Description: "Bakker"},
		Transaction{Date: date(2026, 10, 5), Amount: 100000, Currency: "EUR", Description: "Salaris"},
	)

	// A file that cannot tell day from month follows the chosen order.
	g, _ := ReadCSV([]byte("Date,Amount\n01/02/2026,-1.00\n01/03/2026,-1.00\n"))
	m2, _ := DetectMapping(g.Header)
	m2.DateOrder = "MDY"
	st, err = g.Parse(m2)
	want(t, st, err, Transaction{Date: date(2026, 1, 2), Amount: -100}, Transaction{Date: date(2026, 1, 3), Amount: -100})
	if st.Ambiguous {
		t.Error("a chosen date order is not ambiguous")
	}
}

func TestSignatureIgnoresCase(t *testing.T) {
	a, _ := ReadCSV([]byte("Date;Amount\n2026-01-01;1\n"))
	b, _ := ReadCSV([]byte("\"DATE\",\"amount\"\n2026-01-01,1\n"))
	if a.Signature() != b.Signature() {
		t.Errorf("%s != %s", a.Signature(), b.Signature())
	}
}
