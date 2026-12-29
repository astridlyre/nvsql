package tui

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"flat9.dev/nvsql/internal/app"
	"flat9.dev/nvsql/internal/config"
	"flat9.dev/nvsql/internal/db"
)

// What runs has to come back, also what ran just before quitting, in a session
// that never saw it. Its text may only be in that one file.
func TestHistoryOutlivesTheApp(t *testing.T) {
	dir := t.TempDir()
	begin := func() *terminal {
		state := app.New(config.Profile{Name: "a/b", Adapter: "fake", History: true, Fields: map[string]string{"name": "work"}})
		state.Passwords = map[string]db.Secret{"a/b": db.NewSecret("letmein")}
		state.HistoryDir, state.QueryDir = filepath.Join(dir, "history"), t.TempDir()
		term := open(t, state, Config{Editor: neovim, Adapters: []db.Adapter{&fakeDB{}}})
		term.waitFor("enter connect")
		term.typeKeys("\r")
		term.waitForConnection("a/b")
		term.typeKeys(ctrlW + "l")
		term.waitFor("enter run")
		return term
	}
	first := begin()
	first.typeKeys("iselect secret_thing" + esc)
	first.waitFor("select secret_thing")
	first.typeKeys("\r")
	first.waitFor("hello")
	first.typeKeys("ccwait" + esc)
	first.wait("the next one", func(s string) bool { return strings.Contains(s, "wait") && !strings.Contains(s, "secret_thing") })
	first.typeKeys("\r")
	first.waitFor("Running")
	first.typeKeys(ctrlW + "h" + ctrlQ) // it is still running
	first.waitForExit()

	text, err := os.ReadFile(filepath.Join(dir, "history", "a%2Fb.jsonl"))
	if err != nil || strings.Count(string(text), "\n") != 2 {
		t.Fatalf("%v, file: %s", err, text)
	}

	second := begin()
	second.typeKeys("gl")
	second.waitFor("cancelled")
	second.waitFor("select secret_thing")
	second.typeKeys("k\r")
	second.wait("the statement in the editor", func(s string) bool {
		return strings.Contains(s, "select secret_thing;") && !strings.Contains(s, "cancelled") && strings.Contains(s, "enter run")
	})
	if logs := first.logs.String() + second.logs.String(); strings.Contains(logs, "secret_thing") {
		t.Errorf("the log has it:\n%s", logs)
	}
	second.typeKeys(":qa!\r")
	second.waitForExit()
}

func TestHistoryThatCannotBeWritten(t *testing.T) {
	state := app.New(config.Profile{Name: "work", Adapter: "fake", History: true, Fields: map[string]string{"name": "work"}})
	state.Passwords = map[string]db.Secret{"work": db.NewSecret("letmein")}
	state.HistoryDir = "/dev/null/history"
	term := open(t, state, Config{Editor: neovim, Adapters: []db.Adapter{&fakeDB{}}})
	term.waitFor("enter connect")
	term.typeKeys("\r")
	term.waitForConnection("work")
	term.typeKeys(ctrlW + "liselect 1" + esc)
	term.waitFor("select 1")
	term.typeKeys("\r")
	term.waitFor("Not in the history.")
	term.waitFor("hello") // it ran all the same
}

// With a slow disk, the list waits for what has just run, and so does quitting.
func TestHistoryOnASlowDisk(t *testing.T) {
	state := app.New(config.Profile{Name: "work", Adapter: "fake", History: true, Fields: map[string]string{"name": "work"}})
	state.Passwords = map[string]db.Secret{"work": db.NewSecret("letmein")}
	state.HistoryDir, state.QueryDir = t.TempDir(), t.TempDir()
	path := filepath.Join(state.HistoryDir, "work.jsonl")
	hold := func() (release func()) {
		file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX); err != nil {
			t.Fatal(err)
		}
		return func() { _ = file.Close() }
	}
	term := open(t, state, Config{Editor: neovim, Adapters: []db.Adapter{&fakeDB{}}})
	term.waitFor("enter connect")
	term.typeKeys("\r")
	term.waitForConnection("work")
	term.typeKeys(ctrlW + "liselect 1" + esc)
	term.waitFor("select 1")

	release := hold()
	term.typeKeys("\r")
	term.waitFor("hello")
	term.typeKeys("gl")
	term.waitFor("─ history")
	time.Sleep(200 * time.Millisecond) // long enough to load an empty one
	release()
	term.waitFor("row 1 of 1")

	term.typeKeys("q")
	term.wait("the editor", func(s string) bool { return strings.Contains(s, "enter run") })
	release = hold()
	term.typeKeys("\r")
	term.waitFor("hello")
	time.AfterFunc(400*time.Millisecond, release)
	term.typeKeys(ctrlW + "h" + ctrlQ)
	term.waitForExit()
	if text, err := os.ReadFile(path); err != nil || strings.Count(string(text), "\n") != 2 {
		t.Errorf("%v, file: %s", err, text)
	}
}
