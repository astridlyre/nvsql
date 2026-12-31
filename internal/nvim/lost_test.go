package nvim

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// If there is no room for the text anywhere, the user has to hear about it, though the
// screen is gone by then.
func TestTextThatGoesNowhere(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root may write anything")
	}
	folder := t.TempDir()
	path := filepath.Join(folder, "x.sql")
	s := start(t, command)
	s.OpenQueries(path, "mysql")
	s.Input("iselect 1;<Esc>")
	s.waitForUnlocked("the text in the file", func() bool { return read(path) == "select 1;\n" }, &[]string{})
	s.lua("return 1", new(int)) // it answers once it has finished saving
	for file, mode := range map[string]os.FileMode{path: 0o400, folder: 0o500} {
		if err := os.Chmod(file, mode); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { _ = os.Chmod(folder, 0o700) }) // or it can't be removed
	s.Input("oselect 2;")
	if err := s.Close(); err == nil || !strings.Contains(err.Error(), path) || strings.Contains(err.Error(), "select") {
		t.Errorf("says %v", err)
	}
	if got := read(path); got != "select 1;\n" {
		t.Errorf("%q", got)
	}
}

func TestClosingSaysNothingIfAllIsSaved(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.sql")
	s := start(t, command)
	s.OpenQueries(path, "mysql")
	s.Input("iselect 1;")
	if err := s.Close(); err != nil || read(path) != "select 1;\n" {
		t.Errorf("%v, %q", err, read(path))
	}
}
