package nvim

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const people = "create table people (\n\tid int, -- a \x1b[2J\n\tname text\n)"

func (s *session) tabs() int {
	var count int
	s.lua("return #vim.api.nvim_list_tabpages()", &count)
	return count
}

func (s *session) isReading(want bool) {
	s.t.Helper()
	s.waitFor("the right report", func() bool { return s.reading == want })
}

func TestDefinitionTab(t *testing.T) {
	s := start(t, command)
	s.Input("iselect 1;<Esc>")
	s.ShowDefinition("people", people)
	s.isReading(true)
	if s.buffer() != people || s.tabs() != 2 {
		t.Fatalf("%d tabs, text %q", s.tabs(), s.buffer())
	}
	s.waitFor("a tab line with the name", func() bool { return strings.Contains(rows(s.screen)[0], "people") })
	var group string
	s.lua(`return vim.fn.synIDattr(vim.fn.synIDtrans(vim.fn.synID(1, 1, 1)), 'name')`, &group)
	if group == "" {
		t.Error("no syntax highlighting")
	}

	// Nothing can be changed, and Enter doesn't run it.
	s.Input("dd<CR>")
	if got := s.buffer(); got != people {
		t.Errorf("changed to %q", got)
	}
	s.ShowDefinition("odd /name%#", "create table odd")
	s.waitForUnlocked("the next one", func() bool { return s.buffer() == "create table odd" }, &[]string{})
	if s.tabs() != 2 {
		t.Errorf("%d tabs", s.tabs())
	}
	s.Input("q")
	s.isReading(false)
	if s.tabs() != 1 || s.buffer() != "select 1;" {
		t.Errorf("after q: %d tabs, text %q", s.tabs(), s.buffer())
	}
	// q records a macro everywhere else.
	s.Input("qqq")
	select {
	case got := <-s.runs:
		t.Errorf("ran %q", got)
	case err := <-s.exited:
		t.Fatalf("ended: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestDefinitionReports(t *testing.T) {
	s := start(t, command)
	s.ShowDefinition("people", people)
	s.isReading(true)
	s.Input("gt")
	s.isReading(false)
	s.Input("gt")
	s.isReading(true)
	s.Input(":q<CR>")
	s.isReading(false)

	// From visual mode, and with a user's file of the same name.
	s.Input(":e people<CR>v")
	s.waitFor("visual mode", func() bool { return s.screen.Mode == "visual" })
	s.ShowDefinition("people", people)
	s.isReading(true)
	s.waitFor("normal mode", func() bool { return s.screen.Mode == "normal" })
	if s.buffer() != people {
		t.Errorf("text %q", s.buffer())
	}
	s.Input("q")
	s.isReading(false)
}

// The last window must not take Neovim, and nvsql, down with it.
func TestDefinitionInTheLastTab(t *testing.T) {
	s := start(t, command)
	s.ShowDefinition("people", people)
	s.isReading(true)
	s.Input(":tabonly<CR>q")
	s.isReading(false)
	if s.tabs() != 1 || s.buffer() != "" {
		t.Errorf("%d tabs, text %q", s.tabs(), s.buffer())
	}
}

// It belongs to the connection. Another one has to get its queries on screen.
func TestDefinitionMakesWayForQueries(t *testing.T) {
	s := start(t, command)
	dir := t.TempDir()
	s.OpenQueries(filepath.Join(dir, "a.sql"), "mysql")
	s.Input("ifrom a<Esc>")
	for _, leave := range []string{"", "gt"} {
		s.ShowDefinition("people", people)
		s.isReading(true)
		s.Input(leave)
		s.OpenQueries(filepath.Join(dir, "b.sql"), "mysql")
		s.waitForUnlocked("the other file", func() bool { return s.buffer() == "" }, &[]string{})
		s.isReading(false)
		if s.tabs() != 1 {
			t.Errorf("%d tabs", s.tabs())
		}
		s.OpenQueries(filepath.Join(dir, "a.sql"), "mysql")
		s.waitForUnlocked("the first file", func() bool { return s.buffer() == "from a" }, &[]string{})
	}
}

// Keys typed right after it belong to the tab.
func TestDefinitionComesBeforeKeys(t *testing.T) {
	s := start(t, command)
	for range 5 {
		s.Input(strings.Repeat("ix<Esc>", 300)) // busy, so that everything piles up
		s.ShowDefinition("people", people)
		s.Input("q")
	}
	s.waitForUnlocked("all closed", func() bool { return s.tabs() == 1 }, &[]string{})
	s.isReading(false)
}

// Only the user closing the tab counts, whichever way they do it.
func TestDefinitionClosedByTheUser(t *testing.T) {
	s := start(t, command)
	closed := func(want int) {
		t.Helper()
		s.waitFor("the right number of reports", func() bool { return s.closed == want })
	}
	for i, keys := range []string{"q", ":q<CR>", "<C-w>q", ":bd<CR>"} {
		s.ShowDefinition("people", people)
		s.isReading(true)
		s.ShowDefinition("orders", people) // takes its place
		s.waitForUnlocked("the second", func() bool { return strings.HasSuffix(s.name(), "orders") }, &[]string{})
		s.Input(keys)
		s.isReading(false)
		closed(i + 1)
	}
	s.ShowDefinition("people", people)
	s.isReading(true)
	s.Input("gt")
	s.isReading(false)
	s.OpenQueries(filepath.Join(t.TempDir(), "x.sql"), "mysql")
	s.waitForUnlocked("the queries", func() bool { return s.tabs() == 1 }, &[]string{})
	closed(4)
}

// Opening something else in the tab ends the definition, but the user is still
// busy there.
func TestLeavingADefinitionForAFile(t *testing.T) {
	s := start(t, command)
	s.ShowDefinition("people", people)
	s.isReading(true)
	s.Input(":e other.sql<CR>")
	s.isReading(false)
	time.Sleep(50 * time.Millisecond)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed != 0 {
		t.Error("taken for closing it")
	}
}

// q goes back even when there is no other tab to land in.
func TestClosingTheLastTab(t *testing.T) {
	s := start(t, command)
	path := filepath.Join(t.TempDir(), "work.sql")
	s.OpenQueries(path, "mysql")
	s.ShowDefinition("people", people)
	s.isReading(true)
	s.Input(":tabonly<CR>q")
	s.waitForUnlocked("the queries", func() bool { return s.name() == path }, &[]string{})
	s.waitFor("the report", func() bool { return s.closed == 1 })
}
