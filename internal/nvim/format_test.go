package nvim

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// onlyWith makes Neovim find nothing but itself and the given formatter.
func onlyWith(t *testing.T, formatter string) {
	t.Helper()
	dir := t.TempDir()
	nvim, err := exec.LookPath("nvim")
	if err == nil {
		err = os.Symlink(nvim, filepath.Join(dir, "nvim"))
	}
	if err == nil && formatter != "" {
		err = os.WriteFile(filepath.Join(dir, "sql-formatter"), []byte(formatter), 0o700) //nolint:gosec // has to run
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	settings(t, "", "")
}

// settings writes files for sql-formatter, unless they are empty: one for nvsql,
// and one above the current folder. The user's own must not matter here.
func settings(t *testing.T, own, project string) {
	t.Helper()
	home, folder := t.TempDir(), t.TempDir()
	for path, text := range map[string]string{
		filepath.Join(home, "nvsql", "sql-formatter.json"): own,
		filepath.Join(folder, ".sql-formatter.json"):       project,
		filepath.Join(folder, "a", "x"):                    "x",
	} {
		if text == "" {
			continue
		}
		if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o700), os.WriteFile(path, []byte(text), 0o600)); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("SHELL", "/bin/sh")
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Chdir(filepath.Join(folder, "a"))
}

// It puts every word on a line of its own, and its arguments in front.
const fakeFormatter = `#!/bin/sh
PATH=/usr/bin:/bin
text=$(cat)
case $text in
*bad*) printf 'x.js:3\n   throw\nError: Parse error at line 1 column 3\nand\nmuch\nmore\n' >&2; echo half; exit 1;;
*long*) printf 'Error: \t日本語日本語日本語日本語日本語 and much more than fits on a line\n' >&2; exit 1;;
*nothing*) exit 0;;
*slow*) sleep 30;;
esac
echo "-- $*"
echo "$text" | tr ' ' '\n'
`

func TestFormatting(t *testing.T) {
	onlyWith(t, fakeFormatter)
	s := start(t, builtIn)
	tests := []struct{ name, adapter, text, keys, want, message string }{
		{"a paragraph", "mysql", "select 1\n\nselect 2;\n\nselect 3", "3Ggqip", "select 1\n\n-- -l mysql\nselect\n2;\n\nselect 3", ""},
		{"a third one", "postgres", "select 1", "gqip", "-- -l postgresql\nselect\n1", ""},
		{"another database", "sqlite", "select 1", "gqip", "-- -l sqlite\nselect\n1", ""},
		{"one we don't know", "other", "select 1", "gqip", "-- -l sql\nselect\n1", ""},
		{"a selection", "mysql", "a b\nc d\ne f", "ggVjgq", "-- -l mysql\na\nb\nc\nd\ne f", ""},
		{"one undo", "mysql", "a b\nc d", "gqipu", "a b\nc d", ""},
		{"a mistake in the SQL", "mysql", "select bad\nfrom", "gqip", "select bad\nfrom", "Not formatted: Parse error at line 1 column 3"},
		{"no answer", "mysql", "select nothing", "gqip", "select nothing", "Not formatted"},
		{"a delimiter", "mysql", "delimiter $$\nselect 1 $$", "gqip", "delimiter $$\nselect 1 $$", "Not formatted: "},
		{"a delimiter line alone", "mysql", "Delimiter ;\nselect 1", "gqip", "Delimiter ;\nselect 1", "Not formatted: "},
		{"a long message", "mysql", "select long", "gqip", "select long", "Not formatted: "},
		{"the end of a procedure", "mysql", "begin end //", "gqip", "begin end //", "Not formatted: "},
		{"slashes elsewhere", "mysql", "select 'a//b' x", "gqip", "-- -l mysql\nselect\n'a//b'\nx", ""},
	}
	for _, tt := range tests {
		path := filepath.Join(t.TempDir(), "x.sql")
		if err := os.WriteFile(path, []byte(tt.text+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		s.OpenQueries(path, tt.adapter)
		s.hasText(tt.text)
		s.Input(":echo ''<CR>" + tt.keys)
		time.Sleep(150 * time.Millisecond)
		s.mu.Lock()
		screen := strings.Join(rows(s.screen), "\n")
		s.mu.Unlock()
		if got := s.buffer(); got != tt.want {
			t.Errorf("%s: %q\ngot  %q\nwant %q", tt.name, tt.text, got, tt.want)
		}
		if !strings.Contains(screen, tt.message) || tt.message == "" && strings.Contains(screen, "Not formatted") || strings.Contains(screen, "Press ENTER") {
			t.Errorf("%s: want the message %q\n%s", tt.name, tt.message, screen)
		}
	}
}

// A program that hangs must not take the editor with it.
func TestSlowFormatter(t *testing.T) {
	onlyWith(t, fakeFormatter)
	s := start(t, builtIn)
	s.OpenQueries(filepath.Join(t.TempDir(), "x.sql"), "mysql")
	s.Input("islow<Esc>gqip")
	time.Sleep(3 * time.Second)
	s.sees("Not formatted: it takes too long")
	s.Input("Ax")
	s.hasText("slowx")
}

func TestWithoutAFormatter(t *testing.T) {
	onlyWith(t, "")
	s := start(t, builtIn)
	s.OpenQueries(filepath.Join(t.TempDir(), "x.sql"), "mysql")
	s.Input("iselect<CR>1<Esc>")
	s.hasText("select\n1")
	s.Input("gqip") // what Vim does by itself
	s.hasText("select 1")
}

// The real program has to know our languages and flags.
func TestRealFormatter(t *testing.T) {
	if _, err := exec.LookPath("sql-formatter"); err != nil {
		t.Skip("sql-formatter is not installed")
	}
	settings(t, "", "")
	for _, adapter := range []string{"mysql", "sqlite", "other"} {
		s := start(t, builtIn)
		s.OpenQueries(filepath.Join(t.TempDir(), "x.sql"), adapter)
		s.Input("iselect a from t;<Esc>gqip")
		s.hasText("select\n  a\nfrom\n  t;")
		s.Input("cc)<Esc>gqip")
		s.sees("Not formatted: Parse error at")
	}
}

// The connection knows the language best. Everything else is up to the user.
func TestFormatterSettings(t *testing.T) {
	for _, tt := range []struct{ name, own, project, adapter, want string }{
		{"our own", `{"language": "tsql"}`, "", "mysql", `-- -l mysql -c {"language":"mysql"}`},
		{"the project's", "", `{"language": "tsql"}`, "sqlite", `-- -l sqlite -c {"language":"sqlite"}`},
		{"both", `{}`, `{"language": "tsql", "x": 1}`, "mysql", `-- -l mysql -c {"language":"mysql"}`},
		{"a database we don't know", `{"language": "it's"}`, "", "other", `-- -l sql -c {"language":"it's"}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			onlyWith(t, fakeFormatter)
			settings(t, tt.own, tt.project)
			s := start(t, builtIn)
			s.OpenQueries(filepath.Join(t.TempDir(), "x.sql"), tt.adapter)
			s.Input("iselect<Esc>gqip")
			s.hasText(tt.want + "\nselect")
		})
	}
}

func TestRealFormatterWithSettings(t *testing.T) {
	if _, err := exec.LookPath("sql-formatter"); err != nil {
		t.Skip("sql-formatter is not installed")
	}
	for name, tt := range map[string]struct{ settings, message, want string }{
		"good":   {`{"language": "mysql", "tabWidth": 4, "keywordCase": "lower"}`, "", "select\n    [a b]\nfrom\n    t;"},
		"broken": {`{"tabWidth": `, "Not formatted: unable to parse", "SELECT [a b] FROM t;"},
	} {
		t.Run(name, func(t *testing.T) {
			settings(t, tt.settings, "")
			s := start(t, builtIn)
			s.OpenQueries(filepath.Join(t.TempDir(), "x.sql"), "sqlite")
			s.Input(":imapclear<CR>iSELECT [a b] FROM t;<Esc>gqip")
			s.sees(tt.message)
			s.hasText(tt.want)
		})
	}
}
