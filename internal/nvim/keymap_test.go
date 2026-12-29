package nvim

import (
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"flat9.dev/nvsql/internal/keymap"
)

func TestOtherKeys(t *testing.T) {
	bindings, problems := keymap.Change(keymap.Default, map[string][]string{
		"run statement": {"f5", "space r"}, "explain statement": {", p"}, "measure statement": {"alt+m"},
		"show history": {"ctrl+g"}, "show saved": {"\\ <"}, "close definition": {"backspace"},
	})
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	s := startSession(t, command, Setup{Width: 60, Height: 12, Keys: keymap.ForNeovim(bindings)}, slog.New(slog.DiscardHandler))
	s.Input("iselect 1;<CR>select 2;<Esc>gg0")
	for _, tt := range []struct{ keys, want string }{
		{"<F5>", "0 false select 1;\nselect 2;"},
		{"<Space>r", "0 false select 1;\nselect 2;"},
		{",p", "explain 0 false select 1;\nselect 2;"},
		{"<M-m>", "measure 0 false select 1;\nselect 2;"},
		{"v<Space>r", "0 true s"},
		{"<C-g>", "history"},
		{"\\<lt>", "saved queries"},
	} {
		s.Input(tt.keys)
		if got := s.asked(tt.keys); got != tt.want {
			t.Errorf("%s: %q, want %q", tt.keys, got, tt.want)
		}
	}
	// The old ones are Vim's again: Enter goes down a line, and gl does nothing.
	s.Input("gg<CR>glgK<F5>")
	if got := s.asked("the next line"); got != "10 false select 1;\nselect 2;" {
		t.Errorf("after the old keys: %q", got)
	}
	s.ShowDefinition("people", people)
	s.isReading(true)
	s.Input("<F5><BS>")
	s.isReading(false)
	s.waitFor("the report", func() bool { return s.closed == 1 })
}

// free are keys of Vim that nobody will miss: they do what others do as well, or
// next to nothing. The plug-ins that come with Neovim don't count either.
var free = strings.Fields(`backspace space enter shift+enter ctrl+g ctrl+h ctrl+n ctrl+p ctrl+tab f1 g_s g_l g_K g_enter
	ctrl+home ctrl+end ctrl+left ctrl+right shift+up shift+down shift+left shift+right`)

var (
	single   = regexp.MustCompile(`CTRL-(?:<\w+>|\S)|<[A-Z][\w-]*>|\S`)
	argument = regexp.MustCompile(`\["x\]|\[count\]|\{[^}]+\}`)
	// others are keys that a config can't name: the mouse, and keys few keyboards have.
	others = regexp.MustCompile(`Mouse|<Help>|<Undo>|<NL>|<S-NL>|<S-Plus>|<S-\+>|<S-->|<Plug>`)
	named  = map[string]string{"bs": "backspace", "cr": "enter", "del": "delete", "pageup": "pgup", "pagedown": "pgdown"}
)

// written translates a key from how Neovim's manual writes it.
func written(key string) string {
	if len(key) == 1 {
		return key
	}
	held := ""
	key = strings.ToLower(key)
	if rest, ok := strings.CutPrefix(key, "ctrl-"); ok {
		held, key = "ctrl+", rest
	}
	if len(key) > 1 {
		key = strings.Trim(key, "<>")
	}
	for prefix, modifier := range map[string]string{"c-": "ctrl+", "s-": "shift+"} {
		if rest, ok := strings.CutPrefix(key, prefix); ok {
			held, key = modifier, rest
		}
	}
	if name, ok := named[key]; ok {
		key = name
	}
	return held + key
}

// Whatever Neovim itself does with a key has to be refused, or be in the list above.
func TestVimsKeysAreRefused(t *testing.T) {
	s := start(t, builtIn)
	var runtime string
	s.lua(`return vim.env.VIMRUNTIME`, &runtime)
	index, err := os.ReadFile(filepath.Join(runtime, "doc", "index.txt"))
	if err != nil {
		t.Skipf("no manual: %v", err)
	}
	_, normal, _ := strings.Cut(string(index), "\n2. Normal mode")
	normal, _, _ = strings.Cut(normal, "\n3. Visual mode")

	var commands []string
	for line := range strings.SplitSeq(normal, "\n") {
		fields := strings.Split(line, "\t")
		if !strings.HasPrefix(line, "|") || strings.HasPrefix(line, "|v_") || strings.HasPrefix(line, "|o_") {
			continue
		}
		fields = slices.DeleteFunc(fields[1:], func(field string) bool { return field == "" })
		if len(fields) == 0 { // a tag too long for its column, with spaces after it
			continue
		}
		commands = append(commands, strings.TrimSpace(argument.ReplaceAllString(fields[0], "")))
	}
	var maps []string
	s.lua(`return vim.tbl_map(function(m) return m.lhs end, vim.api.nvim_get_keymap('n'))`, &maps)
	if len(commands) < 200 || len(maps) < 20 {
		t.Fatalf("only %d commands and %d mappings", len(commands), len(maps))
	}
	checked := 0
	for _, command := range append(commands, maps...) {
		if command == "" || others.MatchString(command) {
			continue
		}
		keys := single.FindAllString(command, 2)
		key := written(keys[0])
		if key == "g" && len(keys) > 1 {
			key += " " + written(keys[1])
		}
		if slices.Contains(free, strings.ReplaceAll(key, " ", "_")) {
			continue
		}
		checked++
		_, problems := keymap.Change(keymap.Default, map[string][]string{"show history": {key}})
		if !slices.ContainsFunc(problems, func(err error) bool {
			text := err.Error()
			return strings.Contains(text, "one of Vim's keys") || strings.Contains(text, "most terminals can't") || strings.Contains(text, `"cancel query"`)
		}) {
			t.Errorf("%q (%s) is not refused: %v", key, command, problems)
		}
	}
	if checked < 150 {
		t.Errorf("only %d keys checked", checked)
	}
}
