package cachesettings

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNothingSavedIsTwentyGigabytes(t *testing.T) {
	s, err := Load(t.TempDir())
	if err != nil || s.BudgetBytes != 20*GiB || s.CacheDisabled {
		t.Fatalf("got %+v, %v", s, err)
	}
}

func TestAFileFromBeforeTheBudgetKeepsItsSwitch(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte(`{"cacheDisabled": true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := Load(dir)
	if err != nil || !s.CacheDisabled || s.BudgetBytes != 20*GiB {
		t.Fatalf("got %+v, %v", s, err)
	}
}

func TestSavedSettingsComeBack(t *testing.T) {
	dir, want := t.TempDir(), Settings{CacheDisabled: true, BudgetBytes: 50 * GiB}
	if err := Save(dir, want); err != nil {
		t.Fatal(err)
	}
	if got, err := Load(dir); err != nil || got != want {
		t.Fatalf("got %+v, %v, want %+v", got, err, want)
	}
}

func TestAnUnreadableFileIsAnErrorNotADefault(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte("{ not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(dir); err == nil {
		t.Fatal("no error: the sweep would delete down to the default")
	}
}
