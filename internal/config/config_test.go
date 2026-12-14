package config

import (
	"os"
	"reflect"

	"github.com/thinkbig1979/paperless-crosscheck/internal/statement"
	"path/filepath"
	"testing"
)

func TestSaveLoadRoundTripAndMode(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sub", "config.json")
	c, err := Load(p)
	if err != nil || !reflect.DeepEqual(c, Default()) {
		t.Fatalf("Load missing = %+v, %v", c, err)
	}
	if c.WindowDays != 30 {
		t.Errorf("default window = %d, want 30", c.WindowDays)
	}
	c.URL, c.Token, c.FieldID = "https://p.example", "tok", 4
	m := statement.NewMapping()
	m.Date, m.Amount, m.Description, m.DateOrder = 0, 3, []int{5, 6}, "MDY"
	c.Mappings = map[string]statement.Mapping{"header:date|x|y|amount": m}
	if err := Save(p, c); err != nil {
		t.Fatal(err)
	}
	got, err := Load(p)
	if err != nil || !reflect.DeepEqual(got, c) {
		t.Fatalf("round trip = %+v, %v", got, err)
	}
	st, _ := os.Stat(p)
	if st.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, want 0600", st.Mode().Perm())
	}
}
