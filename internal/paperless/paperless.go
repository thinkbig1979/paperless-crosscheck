// Package paperless reads custom fields and documents from the Paperless-ngx REST API.
package paperless

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Client talks to one Paperless-ngx server with an API token.
type Client struct {
	BaseURL string // e.g. https://paperless.example.com
	Token   string
	HTTP    *http.Client
}

// CustomField is a field definition from /api/custom_fields/.
type CustomField struct {
	ID        int    `json:"id"`
	Name      string `json:"name"`
	DataType  string `json:"data_type"`
	ExtraData struct {
		DefaultCurrency *string `json:"default_currency"`
	} `json:"extra_data"`
}

// DefaultCurrency is the currency of a monetary field's values that name none.
func (f CustomField) DefaultCurrency() string {
	if f.ExtraData.DefaultCurrency == nil {
		return ""
	}
	return strings.ToUpper(*f.ExtraData.DefaultCurrency)
}

// Document is a document that carries an amount in the chosen field.
type Document struct {
	ID      int
	Title   string
	Created time.Time
	Amount  int64 // cents
	// Currency is the ISO code stored with the amount, or "" when the value
	// names none (then the field's default currency applies).
	Currency string
	// FileName is the name of the uploaded file, Content its OCR text.
	FileName string
	Content  string
}

type page[T any] struct {
	Next    *string `json:"next"`
	Results []T     `json:"results"`
}

type rawDoc struct {
	ID           int    `json:"id"`
	Title        string `json:"title"`
	Created      string `json:"created"`
	FileName     string `json:"original_file_name"`
	Content      string `json:"content"`
	CustomFields []struct {
		Field int             `json:"field"`
		Value json.RawMessage `json:"value"`
	} `json:"custom_fields"`
}

func (c *Client) get(ctx context.Context, path string, q url.Values, v any) error {
	base := strings.TrimRight(c.BaseURL, "/")
	if !strings.HasPrefix(base, "http://") && !strings.HasPrefix(base, "https://") {
		return fmt.Errorf("the Paperless URL must start with http:// or https://, as in https://%s", base)
	}
	u := base + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Token "+c.Token)
	req.Header.Set("Accept", "application/json")
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
		return fmt.Errorf("%s: %s %s", path, resp.Status, strings.TrimSpace(string(b)))
	}
	return json.NewDecoder(resp.Body).Decode(v)
}

// all follows the pages of a list endpoint by page number, so a proxy that
// rewrites the scheme or host of the "next" link does not matter.
func all[T any](ctx context.Context, c *Client, path string, q url.Values) ([]T, error) {
	var out []T
	q.Set("page_size", "100")
	for n := 1; ; n++ {
		q.Set("page", strconv.Itoa(n))
		var p page[T]
		if err := c.get(ctx, path, q, &p); err != nil {
			return nil, err
		}
		out = append(out, p.Results...)
		if p.Next == nil || len(p.Results) == 0 {
			return out, nil
		}
	}
}

// CustomFields lists the server's custom fields.
func (c *Client) CustomFields(ctx context.Context) ([]CustomField, error) {
	return all[CustomField](ctx, c, "/api/custom_fields/", url.Values{})
}

// DocumentSet is the documents of a date range, split by whether the chosen
// field holds an amount.
type DocumentSet struct {
	WithAmount []Document
	// EmptyAmount holds the documents that have the field but no value yet:
	// invoices waiting for an amount. NoField holds those without the field,
	// which are taken not to be invoices. Their Amount is zero.
	EmptyAmount []Document
	NoField     []Document
	// Unreadable holds the IDs of documents whose value could not be read
	// as an amount. They are also listed in EmptyAmount.
	Unreadable []int
}

// All returns every document of the set.
func (s DocumentSet) All() []Document {
	out := make([]Document, 0, len(s.WithAmount)+len(s.EmptyAmount)+len(s.NoField))
	out = append(out, s.WithAmount...)
	out = append(out, s.EmptyAmount...)
	return append(out, s.NoField...)
}

// fieldState says what a document holds in the chosen field.
type fieldState uint8

const (
	fieldAbsent fieldState = iota
	fieldEmpty
	fieldSet
)

// Documents returns the documents whose created date lies from from to to,
// both days included, split by whether field fieldID holds an amount. A zero
// from or to leaves that end open.
func (c *Client) Documents(ctx context.Context, fieldID int, from, to time.Time) (DocumentSet, error) {
	var set DocumentSet
	q := url.Values{}
	q.Set("fields", "id,title,created,custom_fields,original_file_name,content")
	// created__gte / created__lt work whether the server stores created as a
	// date (2.16+) or a timestamp; the exclusive upper bound keeps the whole
	// last day.
	if !from.IsZero() {
		q.Set("created__gte", from.Format("2006-01-02"))
	}
	if !to.IsZero() {
		q.Set("created__lt", to.AddDate(0, 0, 1).Format("2006-01-02"))
	}
	raws, err := all[rawDoc](ctx, c, "/api/documents/", q)
	if err != nil {
		return set, err
	}
	for _, r := range raws {
		created, err := ParseCreated(r.Created)
		if err != nil {
			return set, fmt.Errorf("document %d: %w", r.ID, err)
		}
		// The server may ignore an unknown filter, so check again here.
		if (!from.IsZero() && created.Before(from)) || (!to.IsZero() && created.After(to)) {
			continue
		}
		doc := Document{ID: r.ID, Title: r.Title, Created: created, FileName: r.FileName, Content: r.Content}
		amt, ccy, state, err := fieldAmount(r, fieldID)
		if err != nil {
			// One odd value should not stop the whole check: treat it as
			// empty, so it shows up as needing an amount.
			set.Unreadable = append(set.Unreadable, r.ID)
			state = fieldEmpty
		}
		switch state {
		case fieldAbsent:
			set.NoField = append(set.NoField, doc)
		case fieldEmpty:
			set.EmptyAmount = append(set.EmptyAmount, doc)
		default:
			doc.Amount, doc.Currency = amt, ccy
			set.WithAmount = append(set.WithAmount, doc)
		}
	}
	return set, nil
}

// fieldAmount returns the amount in field fieldID of r, and whether the
// field is absent, empty or set.
func fieldAmount(r rawDoc, fieldID int) (int64, string, fieldState, error) {
	for _, f := range r.CustomFields {
		if f.Field != fieldID {
			continue
		}
		var s *string
		if json.Unmarshal(f.Value, &s) != nil || s == nil || *s == "" {
			// Some versions send a bare number.
			var num *float64
			if json.Unmarshal(f.Value, &num) != nil || num == nil {
				return 0, "", fieldEmpty, nil
			}
			str := strconv.FormatFloat(*num, 'f', -1, 64)
			s = &str
		}
		amt, ccy, err := ParseMonetary(*s)
		if err != nil {
			return 0, "", fieldAbsent, err
		}
		return amt, ccy, fieldSet, nil
	}
	return 0, "", fieldAbsent, nil
}

// ParseCreated reads the created date, which is a plain date in recent
// versions and a timestamp in older ones. Only the date part is kept.
func ParseCreated(s string) (time.Time, error) {
	if len(s) < 10 {
		return time.Time{}, fmt.Errorf("unrecognised created date %q", s)
	}
	return time.Parse("2006-01-02", s[:10])
}

// ParseMonetary reads a monetary field value such as "EUR123.45" or
// "123.45" into cents and its currency code ("" when it names none).
func ParseMonetary(s string) (int64, string, error) {
	s = strings.TrimSpace(s)
	num := strings.TrimLeftFunc(s, func(r rune) bool { return r >= 'A' && r <= 'Z' })
	f, err := strconv.ParseFloat(num, 64)
	if err != nil {
		return 0, "", fmt.Errorf("unrecognised monetary value %q", s)
	}
	return int64(math.Round(f * 100)), s[:len(s)-len(num)], nil
}

// DocURL is the link to a document in the web UI.
func (c *Client) DocURL(id int) string {
	return fmt.Sprintf("%s/documents/%d/details", strings.TrimRight(c.BaseURL, "/"), id)
}
