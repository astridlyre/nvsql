package nvim

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// asked waits for what Neovim wants to run.
func (s *session) asked(what string) string {
	s.t.Helper()
	select {
	case got := <-s.runs:
		return got
	case <-time.After(3 * time.Second):
		s.t.Fatalf("%s: nothing was run", what)
		return ""
	}
}

func (s *session) buffer() string {
	var text string
	s.lua(`return table.concat(vim.api.nvim_buf_get_lines(0, 0, -1, true), "\n")`, &text)
	return text
}

func TestEnterRuns(t *testing.T) {
	s := start(t, command)
	s.Input("iselect 'é';<CR>select 2;<CR>third<Esc>")
	for _, step := range []struct{ name, keys, want string }{
		{"last line", "<CR>", "27 false select 'é';\nselect 2;\nthird"}, // on the final d
		{"start of the second", "2G0<CR>", "13 false select 'é';\nselect 2;\nthird"},
		{"characters", "1G0wvi'<CR>", "0 true é"},
		{"lines", "1GVj<CR>", "0 true select 'é';\nselect 2;"},
		{"backwards", "2G$v0<CR>", "0 true select 2;"},
		{"a block", "1G0<C-v>jll<CR>", "0 true sel\nsel"},
	} {
		s.Input(step.keys)
		got := s.asked(step.name)
		if got != step.want {
			t.Errorf("%s: got %q, want %q", step.name, got, step.want)
		}
		s.waitFor("normal mode after "+step.name, func() bool { return s.screen.Mode == "normal" })
	}
}

// Enter has other jobs, which must keep working.
func TestEnterElsewhere(t *testing.T) {
	s := start(t, command)
	s.Input("ione<CR>two<Esc>")
	s.Input("q:iput ='from the command window'<Esc><CR>")
	// Neovim runs that only after any keys typed ahead, so wait for it.
	s.waitForUnlocked("the command", func() bool { return s.buffer() == "one\ntwo\nfrom the command window" }, &[]string{})
	s.Input("gg0r<CR>")
	s.waitForUnlocked("the replaced letter", func() bool { return s.buffer() == "\nne\ntwo\nfrom the command window" }, &[]string{})
	select {
	case got := <-s.runs:
		t.Errorf("ran %q", got)
	case <-time.After(100 * time.Millisecond):
	}
}

func read(path string) string {
	text, _ := os.ReadFile(path)
	return string(text)
}

func TestQueriesAreSaved(t *testing.T) {
	s := start(t, command)
	dir := filepath.Join(t.TempDir(), "new", "queries")
	first, second := filepath.Join(dir, "a%2Fb #1.sql"), filepath.Join(dir, "second.sql")
	saved := func(path, want string) {
		t.Helper()
		s.waitForUnlocked(fmt.Sprintf("%q in %s", want, filepath.Base(path)), func() bool { return read(path) == want }, &[]string{})
	}

	// What was typed before connecting is not lost.
	s.Input("iselect 0;<Esc>")
	s.OpenQueries(first)
	saved(first, "select 0;\n")
	s.Input("Goselect 1;<Esc>")
	saved(first, "select 0;\nselect 1;\n")
	s.Input("ggdd")
	saved(first, "select 1;\n")
	if info, err := os.Stat(dir); err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("directory: %v, %v", info, err)
	}

	s.OpenQueries(second)
	s.waitForUnlocked("an empty file", func() bool { return s.buffer() == "" }, &[]string{})
	s.OpenQueries(first)
	s.waitForUnlocked("the first file again", func() bool { return s.buffer() == "select 1;" }, &[]string{})
	var filetype string
	if s.lua("return vim.bo.filetype", &filetype); filetype != "sql" {
		t.Errorf("filetype = %q", filetype)
	}

	// Another nvsql may have the same file open. Don't overwrite its work.
	if err := os.WriteFile(first, []byte("from elsewhere\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s.Input("onew<Esc>")
	s.waitFor("a warning", func() bool { return strings.Contains(strings.Join(rows(s.screen), "\n"), "changed") })
	if got := read(first); got != "from elsewhere\n" {
		t.Errorf("overwritten with %q", got)
	}
}

func TestSavedQueriesDoNotHoldUpQuitting(t *testing.T) {
	s := start(t, command)
	path := filepath.Join(t.TempDir(), "x.sql")
	s.OpenQueries(path)
	s.Input(`iselect 1;<C-\><C-n>:qa<CR>`)
	select {
	case err := <-s.exited:
		if err != nil || read(path) != "select 1;\n" {
			t.Errorf("error %v, saved %q", err, read(path))
		}
	case <-time.After(3 * time.Second):
		t.Fatal("still running")
	}
}

// The user's own files stay where they are, and are only saved with :w.
func TestOtherFilesAreLeftAlone(t *testing.T) {
	s := start(t, command)
	dir := t.TempDir()
	mine := filepath.Join(dir, "mine.sql")
	s.Input(":e " + mine + "<CR>imine<Esc>")
	s.OpenQueries(filepath.Join(dir, "work.sql"))
	s.Input("A!<Esc>")
	s.waitForUnlocked("the edit", func() bool { return s.buffer() == "mine!" }, &[]string{})
	if read(mine) != "" {
		t.Error("saved without being asked")
	}
}
