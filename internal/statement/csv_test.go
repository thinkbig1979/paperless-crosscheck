package statement

import (
	"testing"
	"time"
)

func TestParse(t *testing.T) {
	in := "\uFEFFDate;Interest Date;Amount;Account;Counterparty;Name;Description;\n" +
		"03/04/2023;01/05/2023;-69,36;NL00BUNQ0000000001;;Shop;\"Order 1; ref\";\n" +
		"01/04/2023;01/04/2023;1.234,5;NL00BUNQ0000000001;NL00ABNA0000000002;Client B.V.;Invoice 7;\n"
	st, err := ParseAuto([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	txs := st.Transactions
	if len(txs) != 2 {
		t.Fatalf("got %d transactions, want 2", len(txs))
	}
	if want := time.Date(2023, 4, 3, 0, 0, 0, 0, time.UTC); !txs[0].Date.Equal(want) {
		t.Errorf("date = %v, want %v (day first)", txs[0].Date, want)
	}
	if txs[0].Amount != -6936 || txs[1].Amount != 123450 {
		t.Errorf("amounts = %d, %d", txs[0].Amount, txs[1].Amount)
	}
	if txs[0].Description != "Order 1; ref" || txs[1].Name != "Client B.V." {
		t.Errorf("fields = %+v", txs)
	}
}

func TestParseCommaSeparated(t *testing.T) {
	in := `"Date","Interest Date","Amount","Account","Counterparty","Name","Description"
"2026-10-02","2026-10-02","-7.260,00","NL00BUNQ0000000001","NL00ABNA0000000002","Landlord","Rent 2026-09"
"2026-10-13","2026-11-01","-14,05","NL00BUNQ0000000001","","Shop* X","Shop* X, DE"
`
	st, err := ParseAuto([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	txs := st.Transactions
	if len(txs) != 2 || txs[0].Amount != -726000 || txs[1].Amount != -1405 {
		t.Fatalf("txs = %+v", txs)
	}
	if txs[1].Description != "Shop* X, DE" || st.DateFormat != "YYYY-MM-DD" {
		t.Errorf("description = %q, format = %s", txs[1].Description, st.DateFormat)
	}
}

func TestParseTabSeparated(t *testing.T) {
	st, err := ParseAuto([]byte("Date\tAmount\tName\n2026-10-02\t-1,50\tA, B\n"))
	if err != nil || len(st.Transactions) != 1 || st.Transactions[0].Amount != -150 || st.Transactions[0].Name != "A, B" {
		t.Fatalf("st = %+v, err = %v", st, err)
	}
}

func TestParseAmount(t *testing.T) {
	for in, want := range map[string]int64{
		"-133,1": -13310, "12.50": 1250, "-1.234,56": -123456, "0,01": 1,
		"-7.260,00": -726000, "-7,260.00": -726000, "1,234": 123400, "1.234": 123400, "1,23": 123, "-0.5": -50,
		"1.234.567,89": 123456789, "1,234,567.89": 123456789,
		"+1,23": 123, "€ -14,38": -1438, "-14.38 EUR": -1438, "(12.50)": -1250, "12,50-": -1250,
		"1 234,56": 123456, "1\u00a0234,56": 123456, "1'234.56": 123456, "$1,234.56": 123456,
	} {
		got, err := ParseAmount(in)
		if err != nil || got != want {
			t.Errorf("ParseAmount(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
}

func stmt(dates ...string) string {
	s := "Date;Interest Date;Amount;Account;Counterparty;Name;Description\n"
	for _, d := range dates {
		s += d + ";" + d + ";-1,00;NL00;;N;D\n"
	}
	return s
}

func d(y, m, day int) time.Time { return time.Date(y, time.Month(m), day, 0, 0, 0, 0, time.UTC) }

func TestDateFormatChosenPerFile(t *testing.T) {
	cases := []struct {
		name      string
		dates     []string
		format    string
		ambiguous bool
		from, to  time.Time
	}{
		{"day above 12 forces day-first", []string{"05/03/2023", "25/03/2023"}, "DD/MM/YYYY", false, d(2023, 3, 5), d(2023, 3, 25)},
		{"day above 12 forces month-first", []string{"03/05/2023", "03/25/2023"}, "MM/DD/YYYY", false, d(2023, 3, 5), d(2023, 3, 25)},
		{"order picks day-first", []string{"02/01/2023", "01/02/2023", "03/02/2023"}, "DD/MM/YYYY", false, d(2023, 1, 2), d(2023, 2, 3)},
		{"order picks month-first", []string{"01/02/2023", "02/01/2023", "02/03/2023"}, "MM/DD/YYYY", false, d(2023, 1, 2), d(2023, 2, 3)},
		{"newest first still in order", []string{"03/02/2023", "01/02/2023", "02/01/2023"}, "DD/MM/YYYY", false, d(2023, 1, 2), d(2023, 2, 3)},
		{"tie falls back to day-first, flagged", []string{"01/02/2023", "01/03/2023"}, "DD/MM/YYYY", true, d(2023, 2, 1), d(2023, 3, 1)},
		{"ISO dates", []string{"2023-04-01", "2023-04-24"}, "YYYY-MM-DD", false, d(2023, 4, 1), d(2023, 4, 24)},
		{"unpadded day-first", []string{"3/4/2023", "24/4/2023"}, "DD/MM/YYYY", false, d(2023, 4, 3), d(2023, 4, 24)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			st, err := ParseAuto([]byte(stmt(c.dates...)))
			if err != nil {
				t.Fatal(err)
			}
			if st.DateFormat != c.format || st.Ambiguous != c.ambiguous {
				t.Errorf("format = %s ambiguous = %v, want %s %v", st.DateFormat, st.Ambiguous, c.format, c.ambiguous)
			}
			if !st.From.Equal(c.from) || !st.To.Equal(c.to) {
				t.Errorf("range = %v .. %v, want %v .. %v", st.From, st.To, c.from, c.to)
			}
		})
	}
}

func TestMixedDateFormatsRejected(t *testing.T) {
	if _, err := ParseAuto([]byte(stmt("2023-01-05", "05/01/2023"))); err == nil {
		t.Fatal("want error when no single date format fits the whole file")
	}
}
