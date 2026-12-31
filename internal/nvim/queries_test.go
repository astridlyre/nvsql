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

func TestExplainKeys(t *testing.T) {
	s := start(t, command)
	s.Input("iselect 1;<CR>select 2;<Esc>")
	for _, step := range []struct{ name, keys, want string }{
		{"under the cursor", "1G0gK", "explain 0 false select 1;\nselect 2;"},
		{"a selection", "2GVgK", "explain 0 true select 2;"},
		{"measuring", "1G0g<CR>", "measure 0 false select 1;\nselect 2;"},
		{"measuring a selection", "2GVg<CR>", "measure 0 true select 2;"},
	} {
		s.Input(step.keys)
		if got := s.asked(step.name); got != step.want {
			t.Errorf("%s: got %q, want %q", step.name, got, step.want)
		}
		s.waitFor("normal mode after "+step.name, func() bool { return s.screen.Mode == "normal" })
	}
	// Vim's own keys nearby keep their meaning.
	s.Input("G$gerX")
	s.waitForUnlocked("the replaced letter", func() bool { return s.buffer() == "select 1;\nselect X;" }, &[]string{})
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
	s.OpenQueries(first, "mysql")
	saved(first, "select 0;\n")
	s.Input("Goselect 1;<Esc>")
	saved(first, "select 0;\nselect 1;\n")
	s.Input("ggdd")
	saved(first, "select 1;\n")
	if info, err := os.Stat(dir); err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("directory: %v, %v", info, err)
	}

	s.OpenQueries(second, "mysql")
	s.waitForUnlocked("an empty file", func() bool { return s.buffer() == "" }, &[]string{})
	s.OpenQueries(first, "mysql")
	s.waitForUnlocked("the first file again", func() bool { return s.buffer() == "select 1;" }, &[]string{})
	var filetype string
	if s.lua("return vim.bo.filetype", &filetype); filetype != "sql" {
		t.Errorf("filetype = %q", filetype)
	}

	// Another nvsql may have the same file open. Don't overwrite its work.
	s.changeElsewhere(first, "from elsewhere\n")
	s.Input("onew<Esc>")
	s.waitFor("a warning", func() bool { return strings.Contains(strings.Join(rows(s.screen), "\n"), "changed") })
	if got := read(first); got != "from elsewhere\n" {
		t.Errorf("overwritten with %q", got)
	}
}

func TestSavedQueriesDoNotHoldUpQuitting(t *testing.T) {
	s := start(t, command)
	path := filepath.Join(t.TempDir(), "x.sql")
	s.OpenQueries(path, "mysql")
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
	s.OpenQueries(filepath.Join(dir, "work.sql"), "mysql")
	s.Input("A!<Esc>")
	s.waitForUnlocked("the edit", func() bool { return s.buffer() == "mine!" }, &[]string{})
	if read(mine) != "" {
		t.Error("saved without being asked")
	}
}

func (s *session) name() string {
	var name string
	s.lua("return vim.api.nvim_buf_get_name(0)", &name)
	return name
}

// Closing every buffer leaves Neovim with one that has no name, which nothing
// saves. The queries have to come back.
func TestQueriesComeBack(t *testing.T) {
	for name, keys := range map[string]string{
		"delete": ":bd<CR>", "wipe": ":bw<CR>", "all": ":e other.sql<CR>:%bd<CR>", "twice": ":bd<CR>:bd<CR>",
		"one by one": ":e other.sql<CR>:bd<CR>:bd<CR>", "unload": ":bun<CR>",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := start(t, command)
			path := filepath.Join(t.TempDir(), "work.sql")
			s.OpenQueries(path, "mysql")
			s.Input("iselect 1;<Esc>")
			s.waitForUnlocked("the first query", func() bool { return read(path) == "select 1;\n" }, &[]string{})
			s.Input(keys)
			s.waitForUnlocked("the queries", func() bool { return s.name() == path && s.buffer() == "select 1;" }, &[]string{})
			s.Input("oselect 2;<Esc>")
			s.waitForUnlocked("the second query", func() bool { // typed before the file was back, it has an empty line above
				return strings.ReplaceAll(read(path), "\n\n", "\n") == "select 1;\nselect 2;\n"
			}, &[]string{})
			var filetype string
			if s.lua("return vim.bo.filetype", &filetype); filetype != "sql" {
				t.Errorf("filetype = %q", filetype)
			}
		})
	}
}

// Keys that are already on their way must not end up where nobody saves them.
func TestTypingAheadOfTheQueries(t *testing.T) {
	for _, closing := range []string{":bd<CR>", ":bw<CR>", ":e other.sql<CR>:%bd<CR>", ":bd<CR>:bd<CR>"} {
		s := start(t, command)
		path := filepath.Join(t.TempDir(), "work.sql")
		s.OpenQueries(path, "mysql")
		s.Input("iselect 1;<Esc>" + closing + "iselect 2;<CR>select 3")
		s.waitForUnlocked("the queries", func() bool { return s.name() == path }, &[]string{})
		s.Input(";<Esc>")
		s.waitForUnlocked("everything typed", func() bool {
			text := read(path)
			return strings.Contains(text, "select 1;") && strings.Contains(text, "select 2;\nselect 3;")
		}, &[]string{})
	}
}

// Connecting while a file of the user's is open must not lose the queries.
func TestQueriesComeAfterOtherFiles(t *testing.T) {
	s := start(t, command)
	path := filepath.Join(t.TempDir(), "work.sql")
	s.Input(":e mine.sql<CR>")
	s.waitForUnlocked("the file", func() bool { return strings.HasSuffix(s.name(), "mine.sql") }, &[]string{})
	s.OpenQueries(path, "mysql")
	if !strings.HasSuffix(s.name(), "mine.sql") {
		t.Fatalf("replaced by %s", s.name())
	}
	s.Input(":bd<CR>")
	s.waitForUnlocked("the queries", func() bool { return s.name() == path }, &[]string{})
}

// Closing the queries while in notes of one's own leaves those alone.
func TestNotesStay(t *testing.T) {
	s := start(t, command)
	path := filepath.Join(t.TempDir(), "work.sql")
	s.OpenQueries(path, "mysql")
	s.Input(":enew<CR>inotes<Esc>:bd work.sql<CR>")
	s.waitForUnlocked("the notes", func() bool { return s.buffer() == "notes" }, &[]string{})
	time.Sleep(50 * time.Millisecond)
	if s.name() != "" || read(path) != "" {
		t.Errorf("now in %q, saved %q", s.name(), read(path))
	}
}

// An empty buffer that was asked for is left alone.
func TestNewBuffersStay(t *testing.T) {
	s := start(t, command)
	path := filepath.Join(t.TempDir(), "work.sql")
	s.OpenQueries(path, "mysql")
	s.Input(":enew<CR>")
	s.waitForUnlocked("the new buffer", func() bool { return s.name() == "" }, &[]string{})
	s.Input("inotes<Esc>:e other.sql | bd<CR>")
	s.waitForUnlocked("the notes", func() bool { return s.buffer() == "notes" && s.name() == "" }, &[]string{})
	s.Input(":bd work.sql<CR>")
	time.Sleep(50 * time.Millisecond)
	if s.name() != "" || read(path) != "" {
		t.Errorf("now in %q, saved %q", s.name(), read(path))
	}
	// Beside the queries, too.
	s.Input(":e! " + path + "<CR>:new<CR>:badd third.sql | bd third.sql<CR>")
	time.Sleep(100 * time.Millisecond)
	var shown int
	if s.lua("return #vim.fn.win_findbuf(vim.fn.bufnr('work.sql'))", &shown); shown != 1 {
		t.Errorf("the queries are in %d windows", shown)
	}
	// And so is an empty file.
	s.Input(":only | e empty.sql<CR>:badd third.sql | bd third.sql<CR>")
	time.Sleep(100 * time.Millisecond)
	if !strings.HasSuffix(s.name(), "empty.sql") {
		t.Errorf("empty.sql was replaced by %s", s.name())
	}
}

// buffers lists the names of all buffers, with a + after those not saved.
func (s *session) buffers() string {
	var list string
	s.lua(`local names = {}
		for _, b in ipairs(vim.api.nvim_list_bufs()) do
			names[#names + 1] = vim.fs.basename(vim.api.nvim_buf_get_name(b)) .. (vim.bo[b].modified and '+' or '')
		end
		return table.concat(names, ' ')`, &list)
	return list
}

// changeElsewhere writes a file as another program would, once Neovim is done
// with saving it: a file that changes between its write and its look at the
// time would pass for its own.
func (s *session) changeElsewhere(path, text string) {
	s.t.Helper()
	s.buffers() // it answers when it has finished what it was doing
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		s.t.Fatal(err)
	}
}

func (s *session) quits() bool {
	s.Input(`<C-\><C-n>:q<CR>`)
	select {
	case err := <-s.exited:
		return err == nil
	case <-time.After(3 * time.Second):
		return false
	}
}

// The queries of the connection before must not stand in the way, nor get lost.
func TestSwitchingClosesTheOldQueries(t *testing.T) {
	for name, tt := range map[string]struct{ keys, want string }{
		"saved":            {"iselect 1;<Esc>", "select 1;\n"},
		"still inserting":  {"iselect 1;", "select 1;\n"},
		"replacing":        {"iselect 1;<Esc>0RSEL", "SELect 1;\n"},
		"operator pending": {"iselect 1;<Esc>xd", "select 1\n"},
		"nothing typed":    {"", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := start(t, command)
			dir := t.TempDir()
			first, second := filepath.Join(dir, "first.sql"), filepath.Join(dir, "second.sql")
			s.OpenQueries(first, "mysql")
			s.waitForUnlocked("the first file", func() bool { return s.name() == first }, &[]string{})
			s.Input(tt.keys)
			s.OpenQueries(second, "mysql")
			s.waitForUnlocked("the second file alone", func() bool { return s.buffers() == "second.sql" }, &[]string{})
			if got := read(first); got != tt.want {
				t.Errorf("saved %q, want %q", got, tt.want)
			}
			if !s.quits() {
				t.Error("does not quit")
			}
		})
	}
}

// In a split they would run on the new connection.
func TestSwitchingReachesEveryWindow(t *testing.T) {
	s := start(t, command)
	dir := t.TempDir()
	first, second := filepath.Join(dir, "first.sql"), filepath.Join(dir, "second.sql")
	s.OpenQueries(first, "mysql")
	s.Input("iselect 1;<Esc>:vs<CR>:tab split<CR>:sp mine.sql<CR>")
	s.waitForUnlocked("my file", func() bool { return strings.HasSuffix(s.name(), "mine.sql") }, &[]string{})
	s.OpenQueries(second, "mysql")
	s.waitForUnlocked("the change", func() bool { return !strings.Contains(s.buffers(), "first.sql") }, &[]string{})
	var windows string
	s.lua(`local names = {}
		for _, w in ipairs(vim.api.nvim_list_wins()) do
			names[#names + 1] = vim.fs.basename(vim.api.nvim_buf_get_name(vim.api.nvim_win_get_buf(w)))
		end
		table.sort(names)
		return table.concat(names, ' ')`, &windows)
	if windows != "mine.sql second.sql second.sql second.sql" || !strings.HasSuffix(s.name(), "mine.sql") {
		t.Errorf("windows %q, now in %s", windows, s.name())
	}
}

// Another nvsql changed the same file. Both versions have to survive.
func TestSwitchingKeepsBothVersions(t *testing.T) {
	s := start(t, command)
	dir := t.TempDir()
	first, second := filepath.Join(dir, "first.sql"), filepath.Join(dir, "second.sql")
	s.OpenQueries(first, "mysql")
	s.Input("iselect 1;<Esc>")
	s.waitForUnlocked("the query", func() bool { return read(first) == "select 1;\n" }, &[]string{})
	s.changeElsewhere(first, "theirs\n")
	s.Input("omine<Esc>")
	s.OpenQueries(second, "mysql")
	s.waitForUnlocked("the second file alone", func() bool { return s.buffers() == "second.sql" }, &[]string{})
	copies, _ := filepath.Glob(filepath.Join(dir, "first.unsaved-*.sql"))
	if read(first) != "theirs\n" || len(copies) != 1 || read(copies[0]) != "select 1;\nmine\n" {
		t.Errorf("theirs %q, mine in %q", read(first), copies)
	}
	s.waitFor("a message", func() bool { return strings.Contains(strings.Join(rows(s.screen), "\n"), "first.unsaved-") })
	if !s.quits() {
		t.Error("does not quit")
	}
}

func TestComingBackToTheSamePlace(t *testing.T) {
	s := start(t, command)
	dir := t.TempDir()
	first := filepath.Join(dir, "first.sql")
	s.OpenQueries(first, "mysql")
	s.Input("ione<CR>two<CR>three<Esc>kl")
	s.OpenQueries(filepath.Join(dir, "second.sql"), "mysql")
	s.OpenQueries(first, "mysql")
	s.waitForUnlocked("the first file, on the same line", func() bool { // the line comes a moment after the text
		var line int
		s.lua("return vim.fn.line('.')", &line)
		return s.name() == first && s.buffer() == "one\ntwo\nthree" && line == 2
	}, &[]string{})
}

// A message that doesn't fit makes Neovim ask for Enter, and it does nothing
// else until it gets that.
func TestWarningsNeverAskForEnter(t *testing.T) {
	for _, width := range []int{20, 40, 60, 120} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			t.Parallel()
			s := start(t, command)
			s.Resize(width, 10)
			dir := t.TempDir()
			first := filepath.Join(dir, "first.sql")
			s.OpenQueries(first, "mysql")
			s.Input("iselect 1;<Esc>")
			s.waitForUnlocked("the query", func() bool { return read(first) == "select 1;\n" }, &[]string{})
			s.changeElsewhere(first, "theirs\n")
			s.Input("omine<Esc>")
			s.waitFor("the first warning", func() bool { return strings.Contains(strings.Join(rows(s.screen), "\n"), "Not s") })
			s.OpenQueries(filepath.Join(dir, "second.sql"), "mysql")
			s.waitFor("the second warning", func() bool { return strings.Contains(strings.Join(rows(s.screen), "\n"), "Kept as") })
			s.waitForUnlocked("the second file alone", func() bool { return s.buffers() == "second.sql" }, &[]string{})
		})
	}
}

// Without this the app can't tell that a request comes from the connection before.
func TestRequestsSayWhichQueriesTheyAreFrom(t *testing.T) {
	s := start(t, command)
	dir := t.TempDir()
	first, second := filepath.Join(dir, "a.sql"), filepath.Join(dir, "b.sql")
	from := func(keys string) string {
		t.Helper()
		s.Input(keys)
		select {
		case <-s.runs:
		case <-time.After(3 * time.Second):
			t.Fatalf("%q asked for nothing", keys)
		}
		for len(s.places) > 0 { // the harness has only room for some
			<-s.places
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.queries
	}
	ways := []string{"<CR>", "V<CR><Esc>", "gK", ":NvsqlSave x<CR>"}
	for _, keys := range ways {
		if got := from(keys); got != "" {
			t.Errorf("%s before there are any: %q", keys, got)
		}
	}
	for _, path := range []string{first, second, first} {
		s.OpenQueries(path, "mysql")
		for _, keys := range ways {
			if got := from(keys); got != path {
				t.Errorf("%s in %s: %q", keys, path, got)
			}
		}
		// Files of the user's own run on the current connection too.
		if got := from(":new<CR><CR>"); got != path {
			t.Errorf("a new window in %s: %q", path, got)
		}
		s.Input(":bdelete!<CR>")
		s.waitForUnlocked("one window", func() bool {
			var windows int
			s.lua("return #vim.api.nvim_list_wins()", &windows)
			return windows == 1
		}, &[]string{})
	}
}
