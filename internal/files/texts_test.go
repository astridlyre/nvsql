package files

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestTexts(t *testing.T) {
	folder := t.TempDir()
	if texts, err := Texts(filepath.Join(folder, "none"), ".sql", 10); err != nil || texts != nil {
		t.Errorf("no folder: %v, %v", texts, err)
	}
	for name, text := range map[string]string{"b é.sql": "select 1", "a.sql": "", "big.sql": strings.Repeat("x", 11), ".hidden.sql": "x", "notes.txt": "x"} {
		if err := os.WriteFile(filepath.Join(folder, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, err := range []error{
		os.Mkdir(filepath.Join(folder, "folder.sql"), 0o700), syscall.Mkfifo(filepath.Join(folder, "pipe.sql"), 0o600),
		os.Symlink("nowhere", filepath.Join(folder, "gone.sql")), os.Symlink("b é.sql", filepath.Join(folder, "link.sql")),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	texts, err := Texts(folder, ".sql", 10)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, text := range texts {
		line := text.Name + "=" + text.Text
		if text.Err != nil {
			line = text.Name + ": " + text.Err.Error()
		}
		got = append(got, line)
	}
	want := "a.sql= | b é.sql=select 1 | big.sql: too big | folder.sql: not an ordinary file | gone.sql: no such file or directory | link.sql=select 1 | pipe.sql: not an ordinary file"
	if strings.Join(got, " | ") != want {
		t.Errorf("got  %s\nwant %s", strings.Join(got, " | "), want)
	}
	if err := Remove(filepath.Join(folder, "a.sql")); err != nil {
		t.Error(err)
	}
	if err := Remove(filepath.Join(folder, "a.sql")); err != nil {
		t.Errorf("again: %v", err)
	}
	if err := Remove(filepath.Join(folder, "a.sql", "x")); err != nil {
		t.Errorf("in a folder that isn't there: %v", err)
	}
}
