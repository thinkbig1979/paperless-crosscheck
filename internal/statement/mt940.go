package statement

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

var (
	mt940Tag  = regexp.MustCompile(`^:(\d{2}[A-Z]?):`)
	mt940Line = regexp.MustCompile(`^(\d{6})(\d{4})?(RC|RD|C|D)[A-Z]?(\d+,\d*)`)
	// Structured :86: fields of Dutch banks, such as /NAME/Shop BV/REMI/Order 1/.
	mt940Sub = regexp.MustCompile(`/(CNTP|NAME|REMI|EREF|IBAN|BIC|ADDR|ORDP|BENM|TRTP|MARF|CSID|USTD|STRD|ISSR|CUR|ULTD|ULTC|ULTB|PURP|SVCL|RTRN|PREF|CDTRREF|CDTRREFTP|CODE|ID)/`)
	// German :86: fields, ?20 to ?29 the purpose, ?31 IBAN, ?32 and ?33 name.
	// Such a field opens with a three-digit transaction code, as in 005?00.
	mt940Q       = regexp.MustCompile(`\?(\d{2})`)
	mt940QStruct = regexp.MustCompile(`^\s*\d{3}\?\d{2}`)
)

type mt940Field struct{ tag, value string }

// ParseMT940 reads a SWIFT MT940 statement. The name, counterparty account
// and description come from the :86: field in the Dutch (/NAME/, /REMI/) or
// German (?20, ?32) structure, or as plain text.
func ParseMT940(data []byte) (Statement, error) {
	st := Statement{Format: "MT940"}
	text, _ := decode(data)
	var fields []mt940Field
	for _, l := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		if m := mt940Tag.FindStringSubmatch(l); m != nil {
			fields = append(fields, mt940Field{m[1], l[len(m[0]):]})
		} else if len(fields) > 0 && l != "-" && !strings.HasPrefix(l, "-}") {
			fields[len(fields)-1].value += "\n" + l
		}
	}
	account, currency := "", ""
	n := 0
	for i, f := range fields {
		switch f.tag {
		case "25":
			account = strings.TrimSpace(f.value)
		case "60F", "60M":
			if v := strings.TrimSpace(f.value); len(v) >= 10 {
				currency = currencyCode(v[7:10])
			}
		case "61":
			n++
			m := mt940Line.FindStringSubmatch(strings.TrimSpace(f.value))
			if m == nil {
				return st, fmt.Errorf("transaction %d: unreadable :61: line %q", n, f.value)
			}
			date, err := time.Parse("060102", m[1])
			if err != nil {
				return st, fmt.Errorf("transaction %d: %w", n, err)
			}
			cents, err := parseDecimal(m[4])
			if err != nil {
				return st, fmt.Errorf("transaction %d: %w", n, err)
			}
			if m[3] == "D" || m[3] == "RC" {
				cents = -cents
			}
			t := Transaction{Line: n, Date: date, Amount: cents, Currency: currency, Account: account}
			if i+1 < len(fields) && fields[i+1].tag == "86" {
				t.Name, t.Counterparty, t.Description = parse86(fields[i+1].value)
			}
			st.Transactions = append(st.Transactions, t)
		}
	}
	return st, st.finish()
}

// parse86 splits the information field of a transaction.
func parse86(v string) (name, iban, desc string) {
	flat := strings.ReplaceAll(v, "\n", "")
	switch {
	case mt940QStruct.MatchString(flat):
		var purpose []string
		locs := mt940Q.FindAllStringSubmatchIndex(flat, -1)
		for k, loc := range locs {
			end := len(flat)
			if k+1 < len(locs) {
				end = locs[k+1][0]
			}
			code, val := flat[loc[2]:loc[3]], strings.TrimSpace(flat[loc[1]:end])
			switch {
			case code >= "20" && code <= "29", code >= "60" && code <= "63":
				purpose = append(purpose, val)
			case code == "31":
				iban = val
			case code == "32", code == "33":
				name = strings.TrimSpace(name + " " + val)
			}
		}
		return name, iban, strings.Join(purpose, " ")
	case mt940Sub.MatchString(flat):
		sub := map[string]string{}
		locs := mt940Sub.FindAllStringSubmatchIndex(flat, -1)
		for k, loc := range locs {
			end := len(flat)
			if k+1 < len(locs) {
				end = locs[k+1][0]
			}
			tag, val := flat[loc[2]:loc[3]], strings.Trim(flat[loc[1]:end], "/ ")
			if _, seen := sub[tag]; !seen {
				sub[tag] = val
			}
		}
		name, iban = sub["NAME"], sub["IBAN"]
		if c, ok := sub["CNTP"]; ok { // /CNTP/iban/bic/name/city/
			p := strings.Split(c, "/")
			if len(p) > 0 && iban == "" {
				iban = p[0]
			}
			if len(p) > 2 && name == "" {
				name = p[2]
			}
		}
		desc = strings.TrimPrefix(strings.TrimPrefix(sub["REMI"], "USTD//"), "USTD/")
		if desc == "" {
			desc = sub["USTD"]
		}
		if desc == "" {
			desc = flat
		}
		return strings.TrimSpace(name), strings.TrimSpace(iban), strings.TrimSpace(desc)
	}
	return "", "", strings.TrimSpace(strings.ReplaceAll(v, "\n", " "))
}
