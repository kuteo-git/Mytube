// Package cachesettings is the household's choices about the cache under
// MEDIA_ROOT. The gateway writes them from the Storage page and the catalog's
// sweep reads them, each time it needs them, so a change needs no restart.
package cachesettings

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

const (
	FileName = "cache.json"

	GiB                 int64 = 1 << 30
	DefaultBudgetBytes        = 20 * GiB
	SmallestBudgetBytes       = GiB
)

type Settings struct {
	// CacheDisabled stops new videos being kept.
	CacheDisabled bool `json:"cacheDisabled"`
	// BudgetBytes is the most the whole cache may hold.
	BudgetBytes int64 `json:"budgetBytes"`
}

// Load reads the settings, or the defaults when none were ever saved. A file
// that cannot be read is an error: taken for the default, it would have the
// sweep delete down to 20 GiB for somebody who had asked for 300.
func Load(configDir string) (Settings, error) {
	s := Settings{BudgetBytes: DefaultBudgetBytes}
	raw, err := os.ReadFile(filepath.Join(configDir, FileName))
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	if err := json.Unmarshal(raw, &s); err != nil {
		return Settings{BudgetBytes: DefaultBudgetBytes}, err
	}
	if s.BudgetBytes < SmallestBudgetBytes {
		s.BudgetBytes = DefaultBudgetBytes
	}
	return s, nil
}

// Save replaces the file whole: the sweep may be reading it.
func Save(configDir string, s Settings) error {
	raw, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(configDir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(configDir, FileName+".*.tmp")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	_, err = tmp.Write(raw)
	if err := errors.Join(err, tmp.Chmod(0o644), tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(configDir, FileName))
}
