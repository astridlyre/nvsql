package nvim

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPuttingText(t *testing.T) {
	const text = "select 7;\n-- é\ncommit;\n"
	dir := t.TempDir()
	path := filepath.Join(dir, "work.sql")
	other := filepath.Join(dir, "other.sql")
	for name, tt := range map[string]struct {
		before string // lua
		keys   string
		file   string // where it should end up
		want   string
	}{
		"empty":                 {"", "", path, "select 7;\n-- é\ncommit;\n"},
		"below the rest":        {"", "iselect 1;<CR><CR><CR><Esc>gg", path, "select 1;\n\nselect 7;\n-- é\ncommit;\n"},
		"while typing":          {"", "iselect 1;", path, "select 1;\n\nselect 7;\n-- é\ncommit;\n"},
		"while selecting":       {"", "iselect 1;<Esc>V", path, "select 1;\n\nselect 7;\n-- é\ncommit;\n"},
		"in the command line":   {"", "iselect 1;<Esc>:echo", path, "select 1;\n\nselect 7;\n-- é\ncommit;\n"},
		"in the command window": {"", "iselect 1;<Esc>q:", path, "select 1;\n\nselect 7;\n-- é\ncommit;\n"},
		"from a definition":     {"require('nvsql').show('t', 'create')", "", path, "select 7;\n-- é\ncommit;\n"},
		"from the help":         {"vim.cmd('help | only')", "", path, "select 7;\n-- é\ncommit;\n"},
		"in the user's file":    {"vim.cmd('edit " + other + "')", "", other, "mine\n\nselect 7;\n-- é\ncommit;\n"},
		"in a read-only file":   {"vim.cmd('view " + other + "')", "", path, "select 7;\n-- é\ncommit;\n"},
	} {
		t.Run(name, func(t *testing.T) {
			for file, text := range map[string]string{path: "", other: "mine\n"} {
				if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			s := start(t, command)
			s.OpenQueries(path, "mysql")
			s.waitForUnlocked("the queries", func() bool { return s.name() == path }, &[]string{})
			if tt.before != "" {
				s.lua(tt.before+" return 1", new(int))
			}
			s.Input(tt.keys)
			s.Put(path, "mysql", text)
			var got struct{ File, Text, Line, Mode string }
			s.waitForUnlocked("the text", func() bool {
				s.lua("return { File = vim.api.nvim_buf_get_name(0), Text = table.concat(vim.api.nvim_buf_get_lines(0, 0, -1, true), '\\n') .. '\\n', Line = vim.api.nvim_get_current_line(), Mode = vim.fn.mode() }", &got)
				return strings.Contains(got.Text, "select 7") && got.Mode == "n"
			}, &[]string{})
			if got.File != tt.file || got.Text != tt.want || got.Line != "select 7;" {
				t.Errorf("got %+v", got)
			}
			if tt.file == path && read(path) != tt.want {
				t.Errorf("saved %q", read(path))
			}
			s.Input("u") // one step takes it all back
			s.waitForUnlocked("the undo", func() bool { return !strings.Contains(s.text(), "7") && !strings.Contains(s.text(), "commit") }, &[]string{})
		})
	}
}

func TestKeyForTheHistory(t *testing.T) {
	s := start(t, command)
	s.Input("gl")
	if got := <-s.runs; got != "history" {
		t.Errorf("got %q", got)
	}
	s.ShowDefinition("people", people)
	s.isReading(true)
	s.Input("gl")
	if got := <-s.runs; got != "history" {
		t.Errorf("got %q", got)
	}
}

func TestSavingFromTheEditor(t *testing.T) {
	s := start(t, command)
	s.Input("iselect 1;<CR>select é from b;<CR>commit<Esc>2G0")
	for typed, want := range map[string]string{
		":NvsqlSave top 'two'<CR>": `save "top 'two'" 10 false select 1;|select é from b;|commit`,
		":NvsqlSave<CR>":           `save "" 10 false select 1;|select é from b;|commit`,
		"Vk:NvsqlSave a<CR>2G0":    `save "a" 0 true select 1;|select é from b;`,
		":%NvsqlSave all<CR>":      `save "all" 0 true select 1;|select é from b;|commit`,
		"gs":                       "saved queries",
	} {
		s.Input(typed)
		if got := strings.ReplaceAll(strings.ReplaceAll(<-s.runs, "\n  ", "\n"), "\n", "|"); got != want {
			t.Errorf("%s: %s, want %s", typed, got, want)
		}
	}
}

func (s *session) text() string {
	var text string
	s.lua("return table.concat(vim.api.nvim_buf_get_lines(0, 0, -1, true), '\\n')", &text)
	return text
}
