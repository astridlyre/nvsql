package nvim

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func (s *session) shows(text string) {
	s.t.Helper()
	s.waitFor(text, func() bool { return strings.Contains(strings.Join(rows(s.screen), "\n"), text) })
}

// The window can close at any moment, also in the middle of a word.
func TestClosingKeepsWhatWasTyped(t *testing.T) {
	long := strings.Repeat("select 1; ", 300)
	for name, tt := range map[string]struct{ keys, want string }{
		"inserting":         {"iselect 1;", "select 1;\n"},
		"a lot at once":     {"i" + long, long + "\n"},
		"at a prompt":       {`iselect 1;<C-o>:echo "a\nb\nc"<CR>`, "select 1;\n"},
		"in a command":      {"iselect 1;<C-o>:s/1", "select 1;\n"},
		"after an operator": {"iselect 1;<C-o>d", "select 1;\n"},
		"at a question":     {`iselect 1;<C-o>:call confirm("Sure?")<CR>`, "select 1;\n"},
		"waiting for a key": {`iselect 1;<C-o>:call getchar()<CR>`, "select 1;\n"},
		"in the menu":       {"iselect 1; sel<C-x><C-n>", "select 1; select\n"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := start(t, command)
			path := filepath.Join(t.TempDir(), "x.sql")
			s.OpenQueries(path, "mysql")
			s.Input(tt.keys)
			if err := s.Close(); err != nil {
				t.Error(err)
			}
			if got := read(path); got != tt.want {
				t.Errorf("saved %d bytes: %.60q", len(got), got)
			}
		})
	}
}

// Nobody can be asked which version to keep, so both are.
func TestClosingKeepsBothVersions(t *testing.T) {
	s := start(t, command)
	dir := t.TempDir()
	path := filepath.Join(dir, "x.sql")
	s.OpenQueries(path, "mysql")
	s.Input("iselect 1;<Esc>")
	s.waitForUnlocked("the query", func() bool { return read(path) == "select 1;\n" }, &[]string{})
	s.changeElsewhere(path, "theirs\n")
	s.Input("omine")
	s.lua("require('nvsql').keep()", nil)
	time.Sleep(1100 * time.Millisecond) // the name of a copy has the second in it
	if err := s.Close(); err != nil {
		t.Error(err)
	}
	copies, _ := filepath.Glob(filepath.Join(dir, "x.unsaved-*.sql"))
	if read(path) != "theirs\n" || len(copies) != 1 || read(copies[0]) != "select 1;\nmine\n" {
		t.Errorf("theirs %q, mine %q in %q", read(path), read(copies[0]), copies)
	}
}

// If nvsql itself is killed, Neovim only sees its input end.
func TestSavingWithoutNvsql(t *testing.T) {
	for name, end := range map[string]func(*session){
		"its input ends": func(s *session) { go func() { _ = s.rpc.Close() }() },
		"killed later": func(s *session) {
			time.Sleep(1300 * time.Millisecond)
			_ = s.process.Process.Signal(syscall.SIGTERM)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := start(t, command)
			path := filepath.Join(t.TempDir(), "x.sql")
			s.OpenQueries(path, "mysql")
			s.Input("iselect 1;")
			s.waitForUnlocked("the text", func() bool { return s.buffer() == "select 1;" }, &[]string{})
			end(s)
			select {
			case err := <-s.exited:
				t.Log("ended:", err)
			case <-time.After(5 * time.Second):
				t.Fatal("still running")
			}
			if got := read(path); got != "select 1;\n" {
				t.Errorf("saved %q", got)
			}
		})
	}
}

// With :qa! the user has decided.
func TestThrowingTextAway(t *testing.T) {
	s := start(t, command)
	dir := t.TempDir()
	path := filepath.Join(dir, "x.sql")
	s.OpenQueries(path, "mysql")
	s.Input("iselect 1;<Esc>")
	s.waitForUnlocked("the query", func() bool { return read(path) == "select 1;\n" }, &[]string{})
	s.changeElsewhere(path, "theirs\n")
	s.Input("omine<Esc>:qa!<CR>")
	if err := <-s.exited; err != nil {
		t.Error(err)
	}
	if files, _ := os.ReadDir(dir); len(files) != 1 || read(path) != "theirs\n" {
		t.Errorf("%v, %q", files, read(path))
	}
}

// A shell that ends sends a signal to all in its session. Neovim would quit at once,
// before we have told it to save.
func TestSignalsForUsAreNotForNeovim(t *testing.T) {
	s := start(t, command)
	pid := s.process.Process.Pid
	if group, err := syscall.Getpgid(pid); err != nil || group != pid {
		t.Errorf("in group %d, not %d: %v", group, pid, err)
	}
}

func TestQueriesThatCannotBeSaved(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root may write anything")
	}
	const old = "select 'precious';\n"
	limited := func(options string) []string {
		return []string{"sh", "-c", "trap '' XFSZ; ulimit -f 8; exec nvim --embed --clean -n --cmd 'set " + options + "'"}
	}
	for name, tt := range map[string]struct {
		command []string
		file    string // what is there before; none if empty
		mode    os.FileMode
		folder  os.FileMode
	}{
		"a read-only file":             {command, old, 0o400, 0o700},
		"a read-only folder":           {command, "", 0, 0o500},
		"a full disk":                  {limited("nobackup"), old, 0o600, 0o700},
		"a full disk, without backups": {limited("nowritebackup"), old, 0o600, 0o700},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			path := filepath.Join(dir, "x.sql")
			if tt.file != "" {
				if err := os.WriteFile(path, []byte(tt.file), tt.mode); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Chmod(dir, tt.folder); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
			s := start(t, tt.command)
			s.OpenQueries(path, "mysql")
			s.Input("i" + strings.Repeat("select 1;<CR>", 1000) + "<Esc>")
			s.shows("Not saved")
			if got := read(path); got != tt.file {
				t.Errorf("the file has %d bytes now: %.60q", len(got), got)
			}
			if s.quits() {
				t.Error("quits, and the text is gone")
			}
		})
	}
}

// Insisting with :w! is how one says that it may be replaced.
func TestReplacingAReadOnlyFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.sql")
	if err := os.WriteFile(path, []byte("old\n"), 0o400); err != nil {
		t.Fatal(err)
	}
	s := start(t, command)
	s.OpenQueries(path, "mysql")
	s.Input("ccnew<Esc>")
	if os.Geteuid() != 0 {
		s.shows("Not saved")
	}
	s.Input(":w!<CR>")
	s.waitForUnlocked("the new text", func() bool { return read(path) == "new\n" }, &[]string{})
	if !s.quits() {
		t.Error("does not quit")
	}
}

// Not even the folder can be made. The text stays where it is, and says so.
func TestQueriesWithoutAFolder(t *testing.T) {
	s := start(t, command)
	dir := t.TempDir()
	first := filepath.Join(dir, "first.sql")
	s.OpenQueries(first, "mysql")
	s.Input("iselect 1;<Esc>")
	s.waitForUnlocked("the query", func() bool { return read(first) == "select 1;\n" }, &[]string{})
	s.OpenQueries(filepath.Join(first, "second.sql"), "mysql") // below a file
	s.shows("Not saved")
	s.waitForUnlocked("the old queries gone", func() bool { return !strings.Contains(s.buffers(), "first.sql") }, &[]string{})
	s.Input("iselect 2;<Esc>")
	s.waitForUnlocked("the text", func() bool { return s.buffer() == "select 2;" }, &[]string{})
	if s.quits() {
		t.Error("quits, and the text is gone")
	}
}

// If there is no place for the old queries, they stay open, but are still those of the
// connection before.
func TestOldQueriesThatCannotGo(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root may write anything")
	}
	s := start(t, command)
	dir := filepath.Join(t.TempDir(), "old")
	first, second := filepath.Join(dir, "first.sql"), filepath.Join(t.TempDir(), "second.sql")
	s.OpenQueries(first, "mysql")
	s.Input("iselect 1;<Esc>")
	s.waitForUnlocked("the query", func() bool { return read(first) == "select 1;\n" }, &[]string{})
	for path, mode := range map[string]os.FileMode{first: 0o400, dir: 0o500} {
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	s.Input("oselect 2;<Esc>")
	s.shows("Not saved")
	s.OpenQueries(second, "mysql")
	s.waitForUnlocked("the second file", func() bool { return s.name() == second }, &[]string{})
	s.Input(":b first.sql<CR>")
	s.waitForUnlocked("the first file", func() bool { return s.name() == first && s.buffer() == "select 1;\nselect 2;" }, &[]string{})
	s.Input("<CR>")
	<-s.runs
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.queries != first {
		t.Errorf("a statement of the old connection comes as one from %q", s.queries)
	}
}

// One that waits for the user is not stuck.
func TestSilenceIsReported(t *testing.T) {
	for name, tt := range map[string]struct {
		keys string
		want bool
	}{
		"idle":                  {"", false},
		"typing":                {"ix", false},
		"at a prompt":           {`:echo "a\nb\nc"<CR>`, false},
		"at a question":         {`:call confirm("Sure?")<CR>`, false},
		"sleeping":              {":sleep 9<CR>", false},
		"stuck in a loop":       {":while 1 | endwhile<CR>", true},
		"waiting for a program": {`:call system("sleep 20")<CR>`, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := start(t, command)
			s.Input(tt.keys)
			time.Sleep(300 * time.Millisecond)
			s.Input("<Ignore>")
			silent := func(want bool) func() bool { return func() bool { return s.silent == want } }
			if !tt.want {
				time.Sleep(answerTimeout + 300*time.Millisecond)
				s.waitFor("no silence", silent(false))
				return
			}
			s.waitFor("silence", silent(true))
			s.Input("<C-c>")
			s.waitFor("an answer", silent(false))
		})
	}
	var none *Editor
	none.Input("x")
}
