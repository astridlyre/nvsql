package nvim

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// usualMask lets others read new files, as on most systems. Neovim inherits it.
func usualMask(t *testing.T) {
	before := syscall.Umask(0o022)
	t.Cleanup(func() { syscall.Umask(before) })
}

// Queries can hold anything, so nobody else may read them, nor what Neovim keeps to undo
// them, which takes over the permissions of the file.
func TestQueriesArePrivate(t *testing.T) {
	usualMask(t)
	for name, before := range map[string]os.FileMode{"new": 0, "from an older version": 0o644, "read by nobody": 0o600} {
		t.Run(name, func(t *testing.T) {
			folder := t.TempDir()
			undo, path, other := filepath.Join(folder, "undo"), filepath.Join(folder, "x.sql"), filepath.Join(folder, "mine.sql")
			if err := os.Mkdir(undo, 0o700); err != nil {
				t.Fatal(err)
			}
			for file, mode := range map[string]os.FileMode{path: before, other: 0o644} {
				if mode != 0 {
					if err := os.WriteFile(file, nil, mode); err != nil {
						t.Fatal(err)
					}
				}
			}
			s := start(t, command)
			s.lua("vim.o.undofile, vim.o.undodir = true, '"+undo+"'", nil)
			s.OpenQueries(path, "mysql")
			s.Input("iselect 1;<Esc>")
			s.waitForUnlocked("the text in the file", func() bool { return read(path) == "select 1;\n" }, &[]string{})
			s.Input(":split " + other + "<CR>ihello<Esc>:w<CR>")
			s.waitForUnlocked("the other file", func() bool { return read(other) == "hello\n" }, &[]string{})
			kept, err := filepath.Glob(filepath.Join(undo, "*x.sql"))
			if err != nil || len(kept) != 1 {
				t.Fatalf("undo files: %v, %v", kept, err)
			}
			for file, want := range map[string]os.FileMode{path: 0o600, kept[0]: 0o600, other: 0o644} {
				if info, err := os.Stat(file); err != nil || info.Mode().Perm() != want {
					t.Errorf("%s: %v, %v", filepath.Base(file), info.Mode(), err)
				}
			}
		})
	}
}

// The same goes for a copy of what can't be saved.
func TestCopiesArePrivate(t *testing.T) {
	usualMask(t)
	path := filepath.Join(t.TempDir(), "x.sql")
	s := start(t, command)
	s.OpenQueries(path, "mysql")
	s.Input("iselect 1;<Esc>")
	s.waitForUnlocked("the text in the file", func() bool { return read(path) == "select 1;\n" }, &[]string{})
	s.lua("return 1", new(int)) // it answers once it has finished saving
	if err := os.WriteFile(path, []byte("theirs"), 0o600); err != nil {
		t.Fatal(err)
	}
	s.Input("oselect 2;<Esc>")
	if err := s.Close(); err != nil {
		t.Error(err)
	}
	copies, err := filepath.Glob(filepath.Join(filepath.Dir(path), "*unsaved*"))
	if err != nil || len(copies) != 1 {
		t.Fatalf("%v, %v", copies, err)
	}
	if info, err := os.Stat(copies[0]); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("%v, %v", info.Mode(), err)
	}
}
