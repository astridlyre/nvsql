package nvim

import (
	"os"
	"path/filepath"
	"testing"
)

// The folder may be a link, for example into a repository of dotfiles. Neovim then calls
// the files by their real names.
func TestQueriesBehindALink(t *testing.T) {
	s := start(t, command)
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(t.TempDir(), link); err != nil {
		t.Fatal(err)
	}
	first, second := filepath.Join(link, "first.sql"), filepath.Join(link, "second.sql")
	s.OpenQueries(first, "mysql")
	s.Input("ione<CR>two<CR>three<Esc>kl")
	s.waitForUnlocked("the query", func() bool { return read(first) == "one\ntwo\nthree\n" }, &[]string{})
	s.OpenQueries(second, "mysql")
	s.waitForUnlocked("the second file", func() bool { return s.buffers() == "second.sql" }, &[]string{})
	s.OpenQueries(first, "mysql")
	s.waitForUnlocked("the first file, at the same line", func() bool {
		var line int
		s.lua("return vim.fn.line('.')", &line)
		return s.buffer() == "one\ntwo\nthree" && line == 2
	}, &[]string{})

	// While the user is in a file of their own, the queries stay open behind it.
	s.Input(":e " + filepath.Join(t.TempDir(), "own.sql") + "<CR>")
	s.OpenQueries(first, "mysql") // the same connection, after it was lost
	s.waitForUnlocked("both files", func() bool { return s.buffers() == "first.sql own.sql" }, &[]string{})
}

// What somebody else wrote into a file must not change how the editor works.
func TestFilesSetNoOptions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.sql")
	if err := os.WriteFile(path, []byte("-- vim: set tabstop=3 :\nselect 1;\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := start(t, builtIn)
	s.OpenQueries(path, "mysql")
	s.waitForUnlocked("the file", func() bool { return s.name() == path }, &[]string{})
	var width int
	if s.lua("return vim.bo.tabstop", &width); width == 3 {
		t.Error("the file has set an option")
	}
}
