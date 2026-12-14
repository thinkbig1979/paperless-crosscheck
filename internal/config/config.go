// Package config keeps the app settings in the user's config directory.
package config

import (
	"encoding/json"

	"errors"
	"github.com/thinkbig1979/paperless-crosscheck/internal/statement"
	"io/fs"
	"os"
	"path/filepath"
)

// Config is what the app remembers between runs. The file holds the API
// token, so it is written readable by the owner only.
type Config struct {
	URL            string `json:"url"`
	Token          string `json:"token"`
	FieldID        int    `json:"field_id"`
	WindowDays     int    `json:"window_days"`
	ToleranceCents int64  `json:"tolerance_cents"`
	OnlyOutgoing   bool   `json:"only_outgoing"`
	LastFolder     string `json:"last_folder"`
	// Mappings holds the CSV column mapping of each bank layout, keyed by
	// statement.CSVFile.Signature.
	Mappings map[string]statement.Mapping `json:"mappings,omitempty"`
}

// Default is the starting config.
func Default() Config { return Config{WindowDays: 30, ToleranceCents: 1} }

// Path is where the config lives.
func Path() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "paperless-crosscheck", "config.json"), nil
}

// Load reads the config, or returns Default when there is none yet.
func Load(path string) (Config, error) {
	c := Default()
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	return c, json.Unmarshal(b, &c)
}

// Save writes the config atomically with mode 0600.
func Save(path string, c Config) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".config-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
