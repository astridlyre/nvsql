package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"flat9.dev/nvsql/internal/app"
	"flat9.dev/nvsql/internal/config"
	"flat9.dev/nvsql/internal/db"
)

// typingWhileAQueryRuns is the middle of it all.
func typingWhileAQueryRuns(t *testing.T) (*terminal, app.State) {
	t.Helper()
	state := app.New(config.Profile{Name: "work", Adapter: "fake", History: true, Fields: map[string]string{"name": "work"}})
	state.Passwords = map[string]db.Secret{"work": db.NewSecret("letmein")}
	state.HistoryDir, state.QueryDir = t.TempDir(), t.TempDir()
	term := open(t, state, Config{Editor: neovim, Adapters: []db.Adapter{&fakeDB{}}})
	term.waitFor("enter connect")
	term.typeKeys("\r")
	term.waitForConnection("work")
	term.typeKeys(ctrlW + "l")
	term.waitFor("enter run")
	term.typeKeys("iwait" + esc)
	term.waitFor("wait")
	term.typeKeys("\r")
	term.waitFor("Running")
	term.typeKeys("oselect 'half a")
	term.waitFor("half a")
	return term, state
}

// Closing the window in the middle of it all loses neither text nor history.
func TestClosingTheWindow(t *testing.T) {
	term, state := typingWhileAQueryRuns(t)
	term.hangUp()
	term.waitForExit()
	keptAll(t, state)
}

func keptAll(t *testing.T, state app.State) {
	t.Helper()
	if text := read(t, filepath.Join(state.QueryDir, "work.sql")); !strings.Contains(text, "half a") {
		t.Errorf("the queries: %q", text)
	}
	if text := read(t, filepath.Join(state.HistoryDir, "work.jsonl")); strings.Count(text, "\n") != 1 || !strings.Contains(text, "cancelled") {
		t.Errorf("the history: %q", text)
	}
}

func TestQuittingWithAStuckNeovim(t *testing.T) {
	term := openNeovim(t)
	term.typeKeys("iprecious" + esc + ":while 1 | endwhile\r")
	time.Sleep(200 * time.Millisecond)
	term.typeKeys("x")
	term.waitFor("Neovim doesn't answer")
	term.typeKeys("\x03") // it was only a loop
	term.wait("an answer", func(screen string) bool {
		return !strings.Contains(screen, "doesn't answer") && strings.Contains(screen, "enter run")
	})
	term.typeKeys(":while 1 | endwhile\r")
	time.Sleep(200 * time.Millisecond)
	term.typeKeys("x")
	term.waitFor("Neovim doesn't answer")
	term.typeKeys(ctrlQ)
	term.waitForExit()
}

// Quitting right after disconnecting finds the command half stopped.
func TestQuittingWaitsForCommandsThatAreStopping(t *testing.T) {
	var all setups
	file := filepath.Join(t.TempDir(), "pid")
	stubborn := fmt.Sprintf("trap '' TERM; echo $$ > %s; while :; do sleep 0.05; done", file)
	process, err := all.start(t.Context(), 1, stubborn, "")
	if err != nil {
		t.Fatal(err)
	}
	for begin := time.Now(); time.Since(begin) < patience; time.Sleep(5 * time.Millisecond) {
		if text, _ := os.ReadFile(file); len(text) > 0 {
			break
		}
	}
	var wg sync.WaitGroup
	defer wg.Wait()
	wg.Go(func() { all.stop(1) })
	time.Sleep(100 * time.Millisecond)
	all.close()
	select {
	case <-process.Ended():
	default:
		t.Error("nvsql would be gone before it")
	}
}
