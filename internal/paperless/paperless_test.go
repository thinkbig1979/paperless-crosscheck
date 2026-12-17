package paperless

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDocumentsPaginatesAndParses(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Token secret" {
			t.Errorf("auth header = %q", got)
		}
		switch r.URL.Query().Get("page") {
		case "1":
			fmt.Fprint(w, `{"next":"http://wrong-host/api/documents/?page=2","results":[
				{"id":1,"title":"Invoice A","created":"2023-04-01","custom_fields":[{"field":3,"value":"EUR133.10"},{"field":9,"value":"x"}]},
				{"id":2,"title":"Empty","created":"2023-04-02","custom_fields":[{"field":3,"value":null}]}]}`)
		case "2":
			fmt.Fprint(w, `{"next":null,"results":[
				{"id":3,"title":"Old style","created":"2023-04-03T00:00:00+02:00","custom_fields":[{"field":3,"value":"69.36"}]}]}`)
		default:
			t.Errorf("unexpected page %q", r.URL.Query().Get("page"))
		}
	}))
	defer srv.Close()

	c := &Client{BaseURL: srv.URL + "/", Token: "secret"}
	set, err := c.Documents(context.Background(), 3, time.Time{}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	docs := set.WithAmount
	if len(docs) != 2 {
		t.Fatalf("got %d docs, want 2 (empty value set aside): %+v", len(docs), docs)
	}
	if len(set.EmptyAmount) != 1 || set.EmptyAmount[0].ID != 2 || set.EmptyAmount[0].Title != "Empty" || len(set.NoField) != 0 {
		t.Errorf("empty = %+v, no field = %+v; want doc 2 as empty", set.EmptyAmount, set.NoField)
	}
	if docs[0].Amount != 13310 || docs[1].Amount != 6936 || docs[0].Currency != "EUR" || docs[1].Currency != "" {
		t.Errorf("amounts = %d, %d", docs[0].Amount, docs[1].Amount)
	}
	if docs[1].Created.Format("2006-01-02") != "2023-04-03" {
		t.Errorf("created = %v", docs[1].Created)
	}
}

func TestDocumentsReportsHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"detail":"Invalid token."}`, http.StatusUnauthorized)
	}))
	defer srv.Close()
	_, err := (&Client{BaseURL: srv.URL, Token: "bad"}).Documents(context.Background(), 1, time.Time{}, time.Time{})
	if err == nil {
		t.Fatal("want error on 401")
	}
}

func TestParseMonetary(t *testing.T) {
	for in, want := range map[string]struct {
		cents int64
		ccy   string
	}{"EUR123.45": {12345, "EUR"}, "123.4": {12340, ""}, "USD-5.00": {-500, "USD"}, "0.01": {1, ""}} {
		got, ccy, err := ParseMonetary(in)
		if err != nil || got != want.cents || ccy != want.ccy {
			t.Errorf("ParseMonetary(%q) = %d %q, %v; want %d %q", in, got, ccy, err, want.cents, want.ccy)
		}
	}
}

func TestDocumentsDateRange(t *testing.T) {
	var gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		// A server that ignores the filter returns everything; the client must still trim.
		fmt.Fprint(w, `{"next":null,"results":[
			{"id":1,"title":"before","created":"2023-03-31","custom_fields":[{"field":3,"value":"EUR1.00"}]},
			{"id":2,"title":"first day","created":"2023-04-01","custom_fields":[{"field":3,"value":"EUR1.00"}]},
			{"id":3,"title":"last day","created":"2023-06-30T23:30:00+02:00","custom_fields":[{"field":3,"value":"EUR1.00"}]},
			{"id":4,"title":"after","created":"2023-07-01","custom_fields":[{"field":3,"value":"EUR1.00"}]}]}`)
	}))
	defer srv.Close()
	from := time.Date(2023, 4, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(2023, 6, 30, 0, 0, 0, 0, time.UTC)
	set, err := (&Client{BaseURL: srv.URL, Token: "t"}).Documents(context.Background(), 3, from, to)
	if err != nil {
		t.Fatal(err)
	}
	docs := set.WithAmount
	for _, want := range []string{"created__gte=2023-04-01", "created__lt=2023-07-01"} {
		if !strings.Contains(gotQuery, want) {
			t.Errorf("query %q lacks %q", gotQuery, want)
		}
	}
	if len(docs) != 2 || docs[0].ID != 2 || docs[1].ID != 3 {
		t.Errorf("docs = %+v, want ids 2 and 3", docs)
	}
}

func TestDocumentsWithoutTheField(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"next":null,"results":[
			{"id":7,"title":"No field","created":"2023-04-01","custom_fields":[]},
			{"id":8,"title":"Other field only","created":"2023-04-01","custom_fields":[{"field":9,"value":"EUR1.00"}]},
			{"id":9,"title":"Has it","created":"2023-04-01","original_file_name":"inv-9.pdf","content":"Invoice 12345","custom_fields":[{"field":3,"value":"EUR2.00"}]}]}`)
	}))
	defer srv.Close()
	set, err := (&Client{BaseURL: srv.URL, Token: "t"}).Documents(context.Background(), 3, time.Time{}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if len(set.WithAmount) != 1 || set.WithAmount[0].ID != 9 || set.WithAmount[0].FileName != "inv-9.pdf" || set.WithAmount[0].Content != "Invoice 12345" {
		t.Errorf("with amount = %+v", set.WithAmount)
	}
	if len(set.NoField) != 2 || set.NoField[0].ID != 7 || set.NoField[1].ID != 8 || len(set.EmptyAmount) != 0 {
		t.Errorf("no field = %+v, empty = %+v; want 7 and 8 without the field", set.NoField, set.EmptyAmount)
	}
}

func TestCustomFieldDefaultCurrency(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"next":null,"results":[{"id":1,"name":"Total","data_type":"monetary","extra_data":{"default_currency":"EUR"}},{"id":2,"name":"Notes","data_type":"string","extra_data":{}}]}`)
	}))
	defer srv.Close()
	fs, err := (&Client{BaseURL: srv.URL, Token: "t"}).CustomFields(context.Background())
	if err != nil || len(fs) != 2 || fs[0].DefaultCurrency() != "EUR" || fs[1].DefaultCurrency() != "" {
		t.Fatalf("fields = %+v, %v", fs, err)
	}
}

func TestURLWithoutSchemeSaysSo(t *testing.T) {
	c := &Client{BaseURL: "paperless.local:8000", Token: "x"}
	_, err := c.CustomFields(context.Background())
	if err == nil || !strings.Contains(err.Error(), "http://") {
		t.Errorf("err = %v, want one that asks for http:// or https://", err)
	}
}

func TestDocumentsSetsAsideUnreadableAmount(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"next":null,"results":[
			{"id":1,"title":"Good","created":"2023-04-01","custom_fields":[{"field":3,"value":"EUR10.00"}]},
			{"id":2,"title":"Odd","created":"2023-04-02","custom_fields":[{"field":3,"value":"ten euro"}]}]}`)
	}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL, Token: "x"}
	set, err := c.Documents(context.Background(), 3, time.Time{}, time.Time{})
	if err != nil {
		t.Fatalf("one unreadable amount must not stop the check: %v", err)
	}
	if len(set.WithAmount) != 1 || set.WithAmount[0].ID != 1 {
		t.Errorf("with amount = %+v, want #1", set.WithAmount)
	}
	if len(set.EmptyAmount) != 1 || set.EmptyAmount[0].ID != 2 {
		t.Errorf("empty amount = %+v, want #2 listed there", set.EmptyAmount)
	}
	if len(set.Unreadable) != 1 || set.Unreadable[0] != 2 {
		t.Errorf("unreadable = %v, want [2]", set.Unreadable)
	}
}
