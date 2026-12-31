package nvim

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"flat9.dev/nvsql/internal/screen"
)

var builtIn = []string{"nvim", "--embed", "--clean", "-n", "-c", "lua require('nvsql.config')"}

// styleOf waits for text on the screen and returns the style of its first cell,
// as it is with palette colours on or off.
func (s *session) styleOf(text string) screen.Style {
	s.t.Helper()
	var style screen.Style
	s.waitFor(text, func() bool {
		for y, row := range rows(s.screen) {
			if x := strings.Index(row, text); x >= 0 {
				id := s.screen.Rows[y][x].Style
				style = s.screen.Styles[id]
				if s.palette {
					style = s.screen.PaletteStyles[id]
				}
				return id != 0
			}
		}
		return false
	})
	return style
}

var groups = map[string]map[string]any{
	"Statement": {"ctermfg": 5}, "String": {"fg": "#a6e3a1", "italic": true}, "Quote": {"fg": "#a6e3a1", "italic": true}, "Comment": {"dim": true},
}

func TestBuiltInConfig(t *testing.T) {
	s := startWith(t, builtIn, groups)
	s.waitFor("palette colours", func() bool { return s.palette })
	s.mu.Lock()
	first := strings.Join(rows(s.screen), "\n")
	s.mu.Unlock()
	if strings.Contains(first, "[No Name]") || strings.Contains(first, "~") || strings.Contains(first, "NVIM") {
		t.Errorf("status line, tildes or intro still there:\n%s", first)
	}

	s.OpenQueries(filepath.Join(t.TempDir(), "x.sql"), "mysql")
	s.Input("iselect 'abc' -- note<Esc>")
	for text, want := range map[string]screen.Style{
		"select": {Foreground: screen.Color{Set: true, Palette: true, Index: 5}},
		"'abc'":  {Foreground: screen.Color{Set: true, RGB: 0xa6e3a1}, Italic: true},
		"-- no":  {Dim: true},
	} {
		if got := s.styleOf(text); got != want {
			t.Errorf("%s: %+v, want %+v", text, got, want)
		}
	}

	// A mistyped command must not stop everything with "Press ENTER".
	s.Input(":" + strings.Repeat("x", 27) + "<CR>") // fills most of the line
	s.waitFor("the error", func() bool { return strings.Contains(strings.Join(rows(s.screen), "\n"), "E492") })
	s.mu.Lock()
	if screen := strings.Join(rows(s.screen), "\n"); strings.Contains(screen, "Press ENTER") {
		t.Errorf("a prompt after a small mistake:\n%s", screen)
	}
	s.mu.Unlock()

	// With several windows, their status lines tell them apart.
	s.Input(":split<CR>")
	s.waitFor("a status line", func() bool { return strings.Contains(strings.Join(rows(s.screen), "\n"), "x.sql") })

	// A colour scheme of the user's choice brings its own exact colours.
	s.Input(":only<CR>:colorscheme habamax<CR>")
	s.waitFor("exact colours", func() bool { return !s.palette })
}

// No group may keep a fixed colour that suits only dark, or light, terminals.
func TestNoFixedColoursAreLeft(t *testing.T) {
	s := startWith(t, builtIn, map[string]map[string]any{"Statement": {"ctermfg": 5}})
	s.waitFor("palette colours", func() bool { return s.palette })
	var left []string
	s.lua(`
		local left = {}
		for name, hl in pairs(vim.api.nvim_get_hl(0, {})) do
			if hl.fg or hl.bg or hl.sp then table.insert(left, name) end
		end
		return left`, &left)
	if len(left) > 0 {
		t.Errorf("fixed colours in %q", left)
	}
}

func TestOwnConfig(t *testing.T) {
	file := filepath.Join(t.TempDir(), "init.lua")
	write := func(text string) []string {
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return []string{"nvim", "--embed", "-n", "-u", file}
	}

	// It decides about everything, and can tell where it runs.
	s := startWith(t, write("vim.o.statusline = 'MINE ' .. tostring(vim.g.nvsql)"), groups)
	s.waitFor("the user's status line", func() bool { return strings.Contains(strings.Join(rows(s.screen), "\n"), "MINE true") })
	time.Sleep(50 * time.Millisecond)
	s.mu.Lock()
	if s.palette {
		t.Error("nvsql changed the colours")
	}
	s.mu.Unlock()
	if err := s.Close(); err != nil {
		t.Error(err)
	}

	// The documented way to get nvsql's colours.
	s = startWith(t, write("if vim.g.nvsql then require('nvsql.theme').apply() end"), groups)
	s.waitFor("palette colours", func() bool { return s.palette })
	s.Input(":set ft=sql<CR>iselect<Esc>")
	if got := s.styleOf("select"); got.Foreground.Index != 5 {
		t.Errorf("select: %+v", got)
	}
}

func TestDocumentation(t *testing.T) {
	text, err := os.ReadFile("../../docs/neovim.md")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(text), "```lua\n"+builtInConfig+"```") {
		t.Error("docs/neovim.md does not show the current config.lua")
	}
}

func startWith(t *testing.T, command []string, groups map[string]map[string]any) *session {
	t.Helper()
	return startSession(t, command, Setup{Width: 60, Height: 12, Groups: groups}, slog.New(slog.DiscardHandler))
}

// Undo reaches back beyond a restart, and beyond another connection.
func TestUndoOutlivesNeovim(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.sql")
	saved := func(s *session, want string) {
		t.Helper()
		s.waitForUnlocked(want, func() bool { return read(path) == want }, &[]string{})
	}
	first := start(t, builtIn)
	first.OpenQueries(path, "mysql")
	first.Input("iselect 1;<Esc>")
	saved(first, "select 1;\n")
	first.Input("oselect 2;<Esc>")
	saved(first, "select 1;\nselect 2;\n")
	if !first.quits() {
		t.Fatal("does not quit")
	}

	second := start(t, builtIn)
	second.OpenQueries(path, "mysql")
	second.Input("u")
	saved(second, "select 1;\n")
	second.OpenQueries(filepath.Join(t.TempDir(), "other.sql"), "mysql")
	second.OpenQueries(path, "mysql")
	second.Input("<C-r>")
	saved(second, "select 1;\nselect 2;\n")
}

// ctrl+j and ctrl+k go through the fields of a snippet, also while the menu is
// open. Elsewhere they are Vim's own keys.
func TestKeysForFields(t *testing.T) {
	s := typing(t, builtIn, func(text string) (int, []Suggestion) {
		before, _, _ := strings.Cut(text, "|")
		word := before[strings.LastIndexAny(before, " (<\n")+1:]
		switch {
		case word != "" && strings.HasPrefix("users", word):
			return len(word), []Suggestion{{Label: "users …", Match: "users", Insert: "users (${1:<a>}, ${2:<b>});$0", Kind: "snippet"}}
		case word == "n":
			return 1, []Suggestion{{Label: "now", Match: "now", Insert: "now", Kind: "function"}}
		}
		return 0, nil
	})
	press := func(keys ...string) {
		for _, key := range keys {
			s.Input(key)
			time.Sleep(100 * time.Millisecond)
		}
	}
	s.Input("insert into u")
	s.sees("snippet")
	press("<C-y>")
	s.hasText("insert into users (<a>, <b>);")
	press("1", "<C-k>", "0")              // there is nothing before the first field
	press("<C-j>", "<C-k>", "<C-j>", "2") // through fields that stay as they are
	s.hasText("insert into users (10, 2);")
	press("<C-k>", "n")
	s.sees("function")
	press("<C-j>", "3", "<C-j>", " -- done")
	s.hasText("insert into users (n, 3); -- done")
	press("<C-j>", "<C-k>e:")
	s.hasText("insert into users (n, 3); -- done\në")
}
