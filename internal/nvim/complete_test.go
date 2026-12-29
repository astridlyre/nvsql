package nvim

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// typing opens a file of queries in insert mode, answering requests with
// whatever answer gives.
func typing(t *testing.T, command []string, answer func(text string) (int, []Suggestion)) *session {
	t.Helper()
	s := startWith(t, command, map[string]map[string]any{"Pmenu": {"ctermfg": 7, "ctermbg": 0}})
	done := make(chan struct{})
	t.Cleanup(func() { close(done) })
	go func() {
		for {
			select {
			case ask := <-s.asks:
				replace, suggestions := answer(ask[1].(string))
				s.Complete(ask[0].(int), replace, suggestions)
			case <-done:
				return
			}
		}
	}()
	s.OpenQueries(filepath.Join(t.TempDir(), "x.sql"), "mysql")
	// Keys that arrive before the server is attached open no menu.
	attached := func() bool {
		var clients string
		s.lua("return tostring(#vim.lsp.get_clients({ bufnr = 0 }))", &clients)
		return clients == "1"
	}
	s.waitForUnlocked("the language server", attached, &[]string{})
	s.Input("i")
	return s
}

func (s *session) sees(text string) {
	s.t.Helper()
	s.waitFor(text, func() bool { return strings.Contains(strings.Join(rows(s.screen), "\n"), text) })
}

// seesNoMenu makes sure that a later look doesn't find the menu of before.
func (s *session) seesNoMenu() {
	s.t.Helper()
	s.waitFor("no menu", func() bool { return !strings.Contains(strings.Join(rows(s.screen), "\n"), "table") })
}

func (s *session) hasText(want string) {
	s.t.Helper()
	s.waitForUnlocked(want, func() bool { return s.buffer() == want }, &[]string{})
}

func names(text string) (int, []Suggestion) {
	before, _, _ := strings.Cut(text, "|")
	word := before[strings.LastIndexAny(before, " .\n")+1:]
	if word == "" && !strings.HasSuffix(before, ".") {
		return 0, nil
	}
	return len(word), []Suggestion{
		{Label: "users", Match: "users", Insert: "users", Kind: "table"},
		{Label: "user_id", Match: "user_id", Insert: "user_id", Kind: "column", Detail: "int · orders"},
		{Label: "u.id", Match: "uid", Insert: "u.id", Kind: "column"},
	}
}

func TestMenuOpensByItself(t *testing.T) {
	s := typing(t, builtIn, names)
	s.Input("select * from us")
	s.sees("user_id column int · orders")
	s.sees("users   table")

	// The first one is selected, but Enter is still just Enter.
	s.Input("<CR>")
	s.hasText("select * from us\n")
	s.seesNoMenu()

	s.Input("us")
	s.sees("users   table")
	s.Input("<C-n><C-y> ")
	s.hasText("select * from us\nuser_id ")
	s.seesNoMenu()

	// After a dot there is nothing typed to go by.
	s.Input("x.")
	s.sees("users   table")
	s.Input("<C-y>")
	s.hasText("select * from us\nuser_id x.users")
	s.seesNoMenu()

	// Enter keeps a name that was chosen with ctrl+n.
	s.Input(" us")
	s.sees("users   table")
	s.Input("<C-n><CR>")
	s.hasText("select * from us\nuser_id x.users user_id\n")
}

// At a human pace the menu for no letters is open when the first one arrives.
// What fits then may not have been in it.
func TestMenuKeepsUpWithTyping(t *testing.T) {
	menus := map[string][]Suggestion{
		"":   {{Label: "id", Match: "id", Insert: "id", Kind: "column"}, {Label: "full name", Match: "full name", Insert: "`full name`", Kind: "column"}},
		"f":  {{Label: "full name", Match: "full name", Insert: "`full name`", Kind: "column"}, {Label: "from", Match: "from", Insert: "from", Kind: "keyword"}},
		"fr": {{Label: "from", Match: "from", Insert: "from", Kind: "keyword"}, {Label: "from_unixtime", Match: "from_unixtime", Insert: "from_unixtime", Kind: "function"}},
	}
	s := typing(t, builtIn, func(text string) (int, []Suggestion) {
		before, _, _ := strings.Cut(text, "|")
		word, found := strings.CutPrefix(before, "select ")
		if !found {
			return 0, nil
		}
		return len(word), menus[word]
	})
	s.Input("select ")
	s.sees("id        column")
	s.Input("f")
	s.sees("from      keyword")
	s.sees("full name column")
	s.Input("r")
	s.sees("from_unixtime function")
	s.Input("<BS>")
	s.sees("full name column")
	s.Input("<C-y>")
	s.hasText("select `full name`")
}

// The order is ours: the most likely ones come first.
func TestMenuKeepsTheOrder(t *testing.T) {
	s := typing(t, builtIn, names)
	s.Input("us")
	s.sees("user_id")
	s.mu.Lock()
	defer s.mu.Unlock()
	screen := strings.Join(rows(s.screen), "\n")
	if strings.Index(screen, "users") > strings.Index(screen, "user_id") {
		t.Errorf("wrong order:\n%s", screen)
	}
}

// What gets inserted can differ from what was typed to find it.
func TestInsertingSomethingElse(t *testing.T) {
	s := typing(t, builtIn, func(text string) (int, []Suggestion) {
		if !strings.Contains(text, "`od|`") { // the second one came with the first
			return 0, nil
		}
		return 3, []Suggestion{{Label: "odd name", Match: "`odd name", Insert: "`odd name", Kind: "column"}}
	})
	s.Input("select `od")
	s.sees("odd name")
	s.Input("<C-y>")
	s.hasText("select `odd name`")
}

// However slow the answers are, typing goes on.
func TestSlowAnswersDoNotHoldUpTyping(t *testing.T) {
	s := typing(t, builtIn, func(text string) (int, []Suggestion) {
		time.Sleep(300 * time.Millisecond)
		return names(text)
	})
	begin := time.Now()
	for _, key := range strings.Split("select user where 1", "") {
		s.Input(strings.ReplaceAll(key, " ", "<Space>"))
	}
	s.hasText("select user where 1")
	if took := time.Since(begin); took > time.Second {
		t.Errorf("took %v", took)
	}
}

// ctrl+c must leave insert mode at once. Vim's own SQL completion makes it the
// start of longer mappings, and waits a second for the next key.
func TestCtrlCIsImmediate(t *testing.T) {
	s := typing(t, builtIn, names)
	s.waitFor("insert mode", func() bool { return s.screen.Mode == "insert" })
	begin := time.Now()
	s.Input("<C-c>")
	s.waitFor("normal mode", func() bool { return s.screen.Mode == "normal" })
	if took := time.Since(begin); took > 300*time.Millisecond {
		t.Errorf("took %v", took)
	}
}

// With their own config, users decide when the menu opens.
func TestCompletionInOwnConfig(t *testing.T) {
	file := filepath.Join(t.TempDir(), "init.lua")
	if err := os.WriteFile(file, []byte("vim.cmd('filetype plugin on')"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := typing(t, []string{"nvim", "--embed", "-n", "-u", file}, names)
	s.Input("select x.us")
	s.hasText("select x.us")
	s.Input("<Esc>A x.")
	s.hasText("select x.us x.")
	time.Sleep(100 * time.Millisecond)
	s.mu.Lock()
	if strings.Contains(strings.Join(rows(s.screen), "\n"), "user_id") {
		t.Error("the menu opened by itself")
	}
	s.mu.Unlock()
	s.Input("<C-x><C-o>")
	s.sees("user_id")
}

func TestOnlyTheTextNearbyIsSent(t *testing.T) {
	texts := make(chan string, 100)
	s := typing(t, builtIn, func(text string) (int, []Suggestion) { texts <- text; return 0, nil })
	s.Input("<Esc>:call setline(1, map(range(5000), {_, i -> 'line ' .. i}))<CR>2500Gonear<Space>h")
	deadline := time.After(3 * time.Second)
	for {
		select {
		case text := <-texts:
			if !strings.Contains(text, "near h|") {
				continue
			}
			if !strings.Contains(text, "line 2400\n") || !strings.Contains(text, "line 2600\n") || strings.Contains(text, "line 100\n") {
				t.Errorf("sent %d bytes: %.60q", len(text), text)
			}
			return
		case <-deadline:
			t.Fatal("never asked")
		}
	}
}

// Neovim maps K itself, in anyone's config, once a language server offers it.
func TestDescriptionOnK(t *testing.T) {
	for name, command := range map[string][]string{"built-in": builtIn, "clean": command} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := typing(t, command, names)
			s.Input("select * from users;<CR>select 1<Esc>gg0fuK")
			next := func() [2]any {
				t.Helper()
				select {
				case ask := <-s.hovers:
					return ask
				case <-time.After(3 * time.Second):
					t.Fatal("K asks nothing")
				}
				return [2]any{}
			}
			ask := next()
			if ask[1] != "select * from |users;\nselect 1" {
				t.Errorf("asked about %q", ask[1])
			}
			s.Describe(ask[0].(int), "users · table\n\nid  int\n`x`  *y* <b>")
			s.sees("users · table")
			s.sees("`x`  *y* <b>") // nothing in it is markup
			s.Input("j")           // moving on closes it
			s.waitFor("no window", func() bool { return !strings.Contains(strings.Join(rows(s.screen), "\n"), "· table") })

			s.Input("ggK")
			ask = next()
			s.Describe(ask[0].(int), "")
			s.Describe(999, "nobody asked")
			s.sees("No information")
			s.Input("Go-- still here<Esc>")
			s.sees("still here")
		})
	}
}

// Neovim fills in snippets itself. Afterwards Tab is an ordinary key again.
func TestSnippetsAreFilledIn(t *testing.T) {
	snippet := Suggestion{Label: "users (name) …", Match: "users", Insert: "users (name, `odd \\}\\$1`)\nvalues (${1:<name>}, ${2:<odd>});$0", Kind: "snippet"}
	for name, tt := range map[string]struct {
		command []string
		open    string
	}{"built-in": {builtIn, ""}, "clean": {command, "<C-x><C-o>"}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := typing(t, tt.command, func(text string) (int, []Suggestion) {
				before, _, _ := strings.Cut(text, "|")
				word := before[strings.LastIndexAny(before, " (<\n")+1:]
				if word == "" || !strings.HasPrefix("users", word) {
					return 0, nil
				}
				return len(word), []Suggestion{{Label: "users", Match: "users", Insert: "users", Kind: "table"}, snippet}
			})
			s.Input("insert into u")
			s.Input(tt.open)
			s.sees("snippet")
			s.Input("<C-n>")
			s.hasText("insert into users") // and not the notation of the snippet
			s.Input("<C-y>")
			s.hasText("insert into users (name, `odd }$1`)\nvalues (<name>, <odd>);")
			// Neovim selects a field with keys of its own, which a burst overtakes.
			for _, keys := range []string{"'x'", "<Tab>", "2", "<Tab>", " -- done"} {
				s.Input(keys)
				time.Sleep(100 * time.Millisecond)
			}
			s.hasText("insert into users (name, `odd }$1`)\nvalues ('x', 2); -- done")
		})
	}
}
