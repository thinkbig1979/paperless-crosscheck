package statement

import "testing"

func TestSniff(t *testing.T) {
	cases := map[string]Kind{
		"Date,Amount\n": KindCSV,
		`<?xml version="1.0"?><Document xmlns="urn:iso:std:iso:20022:tech:xsd:camt.053.001.02"><BkToCstmrStmt>`: KindCAMT,
		"OFXHEADER:100\nDATA:OFXSGML\n<OFX>":             KindOFX,
		":20:STARTUMS\n:25:NL00INGB0000000001\n:28C:1\n": KindMT940,
	}
	for in, w := range cases {
		if got := Sniff([]byte(in)); got != w {
			t.Errorf("Sniff(%.30q) = %d, want %d", in, got, w)
		}
	}
}

func TestCAMT053(t *testing.T) {
	in := `<?xml version="1.0" encoding="UTF-8"?>
<Document xmlns="urn:iso:std:iso:20022:tech:xsd:camt.053.001.02">
 <BkToCstmrStmt><Stmt>
  <Acct><Id><IBAN>NL00BANK0000000001</IBAN></Id><Ccy>EUR</Ccy></Acct>
  <Ntry>
   <Amt Ccy="EUR">205.67</Amt><CdtDbtInd>DBIT</CdtDbtInd>
   <BookgDt><Dt>2026-10-26</Dt></BookgDt><ValDt><Dt>2026-10-27</Dt></ValDt>
   <NtryDtls><TxDtls>
    <RltdPties><Cdtr><Nm>ACME Group B.V.</Nm></Cdtr><CdtrAcct><Id><IBAN>NL00ABNA0000000002</IBAN></Id></CdtrAcct></RltdPties>
    <RmtInf><Ustrd>10001/700001 Periode 11/1/2026</Ustrd></RmtInf>
   </TxDtls></NtryDtls>
  </Ntry>
  <Ntry>
   <Amt Ccy="USD">3412.5</Amt><CdtDbtInd>CRDT</CdtDbtInd>
   <BookgDt><DtTm>2026-10-28T09:00:00+01:00</DtTm></BookgDt>
   <NtryDtls><TxDtls>
    <RltdPties><Dbtr><Pty><Nm>Globex Inc</Nm></Pty></Dbtr><DbtrAcct><Id><IBAN>US00000000000000000009</IBAN></Id></DbtrAcct></RltdPties>
    <RmtInf><Strd><CdtrRefInf><Ref>Invoice 20269999</Ref></CdtrRefInf></Strd></RmtInf>
   </TxDtls></NtryDtls>
  </Ntry>
  <Ntry>
   <Amt Ccy="EUR">30.00</Amt><CdtDbtInd>DBIT</CdtDbtInd><BookgDt><Dt>2026-10-29</Dt></BookgDt>
   <NtryDtls>
    <TxDtls><Amt Ccy="EUR">10.00</Amt><RltdPties><Cdtr><Nm>A</Nm></Cdtr></RltdPties><RmtInf><Ustrd>part a</Ustrd></RmtInf></TxDtls>
    <TxDtls><AmtDtls><TxAmt><Amt Ccy="EUR">20.00</Amt></TxAmt></AmtDtls><RltdPties><Cdtr><Nm>B</Nm></Cdtr></RltdPties><RmtInf><Ustrd>part b</Ustrd></RmtInf></TxDtls>
   </NtryDtls>
  </Ntry>
 </Stmt></BkToCstmrStmt>
</Document>`
	st, err := ParseAuto([]byte(in))
	want(t, st, err,
		Transaction{Date: date(2026, 10, 26), Amount: -20567, Currency: "EUR", Name: "ACME Group B.V.", Counterparty: "NL00ABNA0000000002", Description: "10001/700001"},
		Transaction{Date: date(2026, 10, 28), Amount: 341250, Currency: "USD", Name: "Globex Inc", Counterparty: "US00000000000000000009", Description: "Invoice 20269999"},
		Transaction{Date: date(2026, 10, 29), Amount: -1000, Currency: "EUR", Name: "A", Description: "part a"},
		Transaction{Date: date(2026, 10, 29), Amount: -2000, Currency: "EUR", Name: "B", Description: "part b"},
	)
	if st.Format != "CAMT.053" {
		t.Errorf("format = %s", st.Format)
	}
}

func TestMT940Dutch(t *testing.T) {
	in := ":20:P140220000000001\r\n:25:NL00INGB0000000001EUR\r\n:28C:00000\r\n:60F:C261001EUR1000,00\r\n" +
		":61:2610021002D14,05NDDTNONREF//00000001\r\n" +
		":86:/EREF/123//CNTP/NL00ABNA0000000002/ABNANL2A/Hostco GmbH/Muenchen/REMI/USTD//Invoice 90000001\r\n/PURP/OTHR\r\n" +
		":61:261003C100,NTRFNONREF\r\n" +
		":86:/NAME/J. Jansen/IBAN/NL00RABO0000000003/REMI/Refund order 9/\r\n" +
		":62F:C261003EUR1085,95\r\n-\r\n"
	st, err := ParseAuto([]byte(in))
	want(t, st, err,
		Transaction{Date: date(2026, 10, 2), Amount: -1405, Currency: "EUR", Name: "Hostco GmbH", Counterparty: "NL00ABNA0000000002", Description: "Invoice 90000001"},
		Transaction{Date: date(2026, 10, 3), Amount: 10000, Currency: "EUR", Name: "J. Jansen", Counterparty: "NL00RABO0000000003", Description: "Refund order 9"},
	)
}

func TestMT940German(t *testing.T) {
	in := ":20:STARTUMS\n:25:10020030/1234567\n:28C:0\n:60F:C261001EUR500,00\n" +
		":61:2610301030DR1234,56N005NONREF\n" +
		":86:005?00FOLGELASTSCHRIFT?10931?20Rechnung 4711?21Kunde 99?30BYLADEM1?31DE00700000000000000001?32Stadtwerke?33Muenchen\n" +
		":62F:D261030EUR734,56\n-\n"
	st, err := ParseAuto([]byte(in))
	want(t, st, err, Transaction{Date: date(2026, 10, 30), Amount: -123456, Currency: "EUR",
		Name: "Stadtwerke Muenchen", Counterparty: "DE00700000000000000001", Description: "Rechnung 4711 Kunde 99"})
}

func TestOFX1SGML(t *testing.T) {
	in := "OFXHEADER:100\nDATA:OFXSGML\nVERSION:102\nCHARSET:1252\n\n<OFX><BANKMSGSRSV1><STMTTRNRS><STMTRS><CURDEF>USD\n" +
		"<BANKACCTFROM><BANKID>123<ACCTID>987654321<ACCTTYPE>CHECKING</BANKACCTFROM><BANKTRANLIST>\n" +
		"<STMTTRN><TRNTYPE>DEBIT<DTPOSTED>20261013120000[-5:EST]<TRNAMT>-45.10<FITID>1<NAME>AMAZON MKTPL<MEMO>Order 111-222 &amp; more</STMTTRN>\n" +
		"<STMTTRN><TRNTYPE>CREDIT<DTPOSTED>20261002<TRNAMT>1000.00<FITID>2<NAME>PAYROLL</STMTTRN>\n" +
		"</BANKTRANLIST></STMTRS></STMTTRNRS></BANKMSGSRSV1></OFX>"
	st, err := ParseAuto([]byte(in))
	want(t, st, err,
		Transaction{Date: date(2026, 10, 13), Amount: -4510, Currency: "USD", Name: "AMAZON MKTPL", Description: "Order 111-222 & more"},
		Transaction{Date: date(2026, 10, 2), Amount: 100000, Currency: "USD", Name: "PAYROLL", Description: "PAYROLL"},
	)
}

func TestOFX2XML(t *testing.T) {
	in := `<?xml version="1.0" encoding="UTF-8"?><?OFX OFXHEADER="200" VERSION="220"?>
<OFX><BANKMSGSRSV1><STMTTRNRS><STMTRS><CURDEF>GBP</CURDEF><BANKTRANLIST>
<STMTTRN><TRNTYPE>DEBIT</TRNTYPE><DTPOSTED>20261102</DTPOSTED><TRNAMT>-9.99</TRNAMT><FITID>a</FITID><NAME>Netflix</NAME><MEMO>Subscription</MEMO></STMTTRN>
</BANKTRANLIST></STMTRS></STMTTRNRS></BANKMSGSRSV1></OFX>`
	st, err := ParseAuto([]byte(in))
	want(t, st, err, Transaction{Date: date(2026, 11, 2), Amount: -999, Currency: "GBP", Name: "Netflix", Description: "Subscription"})
}

func TestMT940DutchWithQuestionMark(t *testing.T) {
	in := ":20:X\n:25:NL00INGB0000000001\n:60F:C261001EUR1000,00\n" +
		":61:2610021002D14,05NTRFNONREF\n" +
		":86:/NAME/Shop BV/REMI/Why ?12 apples/\n" +
		":62F:C261002EUR985,95\n-\n"
	st, err := ParseAuto([]byte(in))
	want(t, st, err, Transaction{Date: date(2026, 10, 2), Amount: -1405, Currency: "EUR", Name: "Shop BV", Description: "Why ?12 apples"})
}
