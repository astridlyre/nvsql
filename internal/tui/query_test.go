package tui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"flat9.dev/nvsql/internal/app"
	"flat9.dev/nvsql/internal/config"
	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/history"
)

// ready is connected to "work", with the focus in Neovim.
func ready(t *testing.T, fake *fakeDB) *terminal {
	t.Helper()
	term := openWith(t, fake, fakePasswords{"work": "letmein", "other": "letmein"})
	term.typeKeys("\r")
	term.waitForConnection("work")
	term.typeKeys(ctrlW + "l")
	term.waitFor("enter run")
	return term
}

func TestRunAStatement(t *testing.T) {
	fake := &fakeDB{}
	term := ready(t, fake)
	term.typeKeys("iselect secret_thing;" + esc)
	term.waitFor("select secret_thing;")
	term.typeKeys("\r")
	term.waitFor("hello")
	term.waitFor("1 row")
	if !fake.saw("run select secret_thing")("") {
		t.Errorf("ran %q", fake.events)
	}
	term.typeKeys("onew line" + esc)
	term.waitFor("new line")

	term.typeKeys(":qa!\r")
	term.waitForExit()
	if strings.Contains(term.logs.String(), "secret_thing") {
		t.Errorf("the log contains the query:\n%s", term.logs)
	}
}

func TestCancelAStatement(t *testing.T) {
	fake := &fakeDB{}
	term := ready(t, fake)
	term.typeKeys("iwait" + esc + "\r")
	term.waitFor("Running")
	term.typeKeys("\x03")
	term.waitFor("Cancelled")
	term.typeKeys("ccrows" + esc + "\r")
	term.waitFor("hello")
}

// Neovim is busy while the user asks for a DELETE and then chooses another connection.
// It must not run there.
func TestLateRequestsEndToEnd(t *testing.T) {
	fake := &fakeDB{}
	term := openConfigured(t, fake, fakePasswords{"work": "letmein", "other": "letmein"}, Config{}, func(s *app.State) {
		s.QueryDir, s.SavedDir = t.TempDir(), t.TempDir()
		s.PromptForMutations = false
	})
	term.typeKeys("\r")
	term.waitForConnection("work")
	term.typeKeys(ctrlW + "l")
	term.waitFor("enter run")
	term.typeKeys("idelete everything" + esc)
	term.waitFor("delete everything")
	busy := filepath.Join(t.TempDir(), "busy")
	term.typeKeys(":lua vim.defer_fn(function() vim.fn.writefile({}, '" + busy + "') vim.wait(1500, function() return false end, 1500, true) end, 0)\r")
	term.wait("a busy Neovim", func(string) bool { _, err := os.Stat(busy); return err == nil })
	term.typeKeys("\r:NvsqlSave late\r" + ctrlW + "h-j\r")
	term.wait("the other connection", fake.saw("open other"))
	term.waitFor("Nothing saved: that was for the connection before")
	if fake.saw("run delete")("") {
		t.Errorf("it ran: %q", fake.events)
	}
	// Here nothing is late.
	term.typeKeys(ctrlW + "l")
	term.waitFor("enter run")
	term.typeKeys("idelete one" + esc)
	term.waitFor("delete one")
	term.typeKeys("\r")
	term.wait("the statement", fake.saw("run delete one"))
	term.typeKeys(":NvsqlSave now\r")
	term.waitFor("Saved now.")
}

// The session may only be closed once its query has ended.
func TestClosingWaitsForTheQuery(t *testing.T) {
	for name, leave := range map[string]string{"switching": ctrlW + "h-j\r", "quitting": ctrlW + "h" + ctrlQ + ctrlW + ":qa!\r"} {
		t.Run(name, func(t *testing.T) {
			fake := &fakeDB{}
			term := ready(t, fake)
			term.typeKeys("iwait" + esc + "\r")
			term.wait("the query", fake.saw("run wait"))
			term.typeKeys(leave)
			term.wait("the end", fake.saw("close work"))
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if events := strings.Join(fake.events, ", "); !strings.Contains(events, "stopped work, close work") {
				t.Errorf("events: %s", events)
			}
		})
	}
}

func TestLostConnectionIsShown(t *testing.T) {
	fake := &fakeDB{}
	term := ready(t, fake)
	term.typeKeys("igone" + esc + "\r")
	term.waitFor("work  ✗")
	term.wait("the session closed", fake.saw("close work"))
	term.typeKeys(ctrlW + "h\x0c")
	term.waitForConnection("work")
	if n := strings.Count(strings.Join(fake.events, "\n"), "run gone"); n != 1 {
		t.Errorf("the query ran %d times", n)
	}
}

// There is no Neovim to show the queries file then.
func TestRestartingAMissingEditorWhileConnected(t *testing.T) {
	state := app.New(config.Profile{Name: "work", Adapter: "fake"})
	state.QueryDir = t.TempDir()
	term := open(t, state, Config{Editor: []string{"no-such-editor"}, Adapters: []db.Adapter{&fakeDB{}}})
	term.waitFor("Neovim stopped")
	term.typeKeys(ctrlW + "h\r" + ctrlW + "l\r")
	term.typeKeys(ctrlW + "h")
	term.waitFor("enter connect")
	term.typeKeys(ctrlQ)
	term.waitForExit()
}

func TestCompletionEndToEnd(t *testing.T) {
	state := app.New(config.Profile{Name: "work", Adapter: "fake", Fields: map[string]string{"name": "work"}})
	state.Passwords = map[string]db.Secret{"work": db.NewSecret("letmein")}
	state.QueryDir = t.TempDir()
	term := open(t, state, Config{Editor: append(slices.Clone(neovim), "-c", "lua require('nvsql.config')"), Adapters: []db.Adapter{&fakeDB{}}})
	term.waitFor("enter connect")
	term.typeKeys("\r")
	term.waitForConnection("work")
	term.typeKeys(ctrlW + "l")
	term.waitFor("enter run")
	term.typeKeys("iselect * from cu")
	term.waitFor("customers table")
	term.typeKeys("\x19 c where c.")
	term.waitFor("email column text")
	term.typeKeys(esc + "ccselect * from locked l join customers c on c")
	term.waitFor("c.lock = l.id")
	term.typeKeys("\x19")
	term.waitFor("on c.lock =") // the line wraps here
	if strings.Contains(term.logs.String(), "customers") {
		t.Errorf("the log contains what was typed:\n%s", term.logs)
	}
}

// What was used in an earlier session comes first.
func TestRecentTablesEndToEnd(t *testing.T) {
	state := app.New(config.Profile{Name: "work", Adapter: "fake", History: true, Fields: map[string]string{"name": "work"}})
	state.Passwords = map[string]db.Secret{"work": db.NewSecret("letmein")}
	state.QueryDir, state.HistoryDir = t.TempDir(), t.TempDir()
	past := []app.Entry{{Statement: "select * from locked", Database: "main"}, {Statement: "select 1", Database: "main"}}
	if err := history.Append(filepath.Join(state.HistoryDir, "work.jsonl"), past); err != nil {
		t.Fatal(err)
	}
	term := open(t, state, Config{Editor: append(slices.Clone(neovim), "-c", "lua require('nvsql.config')"), Adapters: []db.Adapter{&fakeDB{}}})
	term.waitFor("enter connect")
	term.typeKeys("\r")
	term.waitForConnection("work")
	term.typeKeys(ctrlW + "l")
	term.waitFor("enter run")
	term.typeKeys("iselect * from ")
	term.wait("the recent one first", func(s string) bool {
		recent, other := strings.Index(s, "locked    table"), strings.Index(s, "customers table")
		return recent >= 0 && other > recent
	})
	// A few letters from the middle are enough.
	term.typeKeys("stom")
	term.wait("only the other one", func(s string) bool {
		return strings.Contains(s, "customers table") && !strings.Contains(s, "locked    table")
	})
	term.typeKeys("\x19")
	term.waitFor("from customers")
}

func TestBrowsingTables(t *testing.T) {
	fake := &fakeDB{}
	term := ready(t, fake)
	term.typeKeys("iwait" + esc)
	term.wait("normal mode", func(s string) bool { return strings.Contains(s, "wait") && strings.Contains(s, "enter run") })
	term.typeKeys("\r")
	term.waitFor("Running")

	term.typeKeys(ctrlW + "h")
	term.waitFor("enter open, close")
	term.typeKeys("j\r")
	term.waitFor("email  text")
	term.typeKeys("i")
	term.waitFor("by_email") // although a query is running
	term.typeKeys(esc)
	term.waitFor("Running")
	term.typeKeys("s")
	term.wait("the definition", func(s string) bool {
		return strings.Contains(s, "create table customers") && strings.Contains(s, "q close")
	})
	term.typeKeys("q")
	term.wait("the sidebar again", func(s string) bool { return strings.Contains(s, "wait") && strings.Contains(s, "i about") })

	// From row to row: to a trigger and back, then to another table.
	term.typeKeys("I")
	term.waitFor("keep_log")
	term.typeKeys("G")
	term.waitFor("enter go there")
	term.typeKeys("\r")
	term.waitFor("create trigger keep_log")
	term.waitFor("q close")
	term.typeKeys("q")
	term.waitFor("enter go there")
	term.typeKeys("k\r")
	term.waitFor("of_locked")
	term.waitFor("─ locked  about")

	if strings.Contains(term.logs.String(), "customers") {
		t.Errorf("the log names a table:\n%s", term.logs)
	}
}

// The loader has to move by itself, without a key being pressed.
func TestTheLoaderMoves(t *testing.T) {
	term := ready(t, &fakeDB{})
	term.typeKeys("iwait" + esc + "\r")
	seen := map[string]bool{}
	term.wait("a moving loader", func(s string) bool {
		if before, _, ok := strings.Cut(s, " Running"); ok {
			seen[before[max(len(before)-3, 0):]] = true
		}
		return len(seen) > 3
	})
}

// A database that can't list its names still has to answer.
func TestNothingToList(t *testing.T) {
	s := &shell{sessions: map[int]db.Session{1: struct{ db.Session }{}}}
	command := s.loadSchema(app.LoadSchema{Connection: 1})
	if command == nil {
		t.Fatal("no answer")
	}
	if got, ok := command().(app.SchemaLoaded); !ok || got.Connection != 1 {
		t.Errorf("answered %#v", got)
	}
}

func TestInspectionProblems(t *testing.T) {
	fake := &fakeDB{}
	term := ready(t, fake)
	term.typeKeys(ctrlW + "h")
	term.waitFor("locked")
	term.typeKeys("jjs")
	term.waitFor("no privilege")
}

func TestExplainEndToEnd(t *testing.T) {
	fake := &fakeDB{}
	term := ready(t, fake)
	term.typeKeys("iselect secret_thing" + esc)
	term.waitFor("select secret_thing")
	term.typeKeys("gK")
	term.waitFor("Table scan on secret_thing")
	if fake.saw("run select")("") {
		t.Error("the statement ran")
	}

	term.typeKeys("g\r")
	term.waitFor("Really scanned")
	if fake.saw("run select")("") {
		t.Error("the statement also ran by itself")
	}

	// A slow one can be stopped, and leaves the session to the next query.
	term.typeKeys("ccselect wait" + esc + "gK")
	term.waitFor("ctrl+c cancels")
	term.typeKeys("\x03")
	term.waitFor("Cancelled")
	term.typeKeys("\r")
	term.waitFor("hello")

	// Leaving stops it, and waits for that.
	term.typeKeys("gK")
	term.wait("the plan", func(string) bool { return strings.Count(strings.Join(fake.seen(), "\n"), "explain select wait") == 2 })
	term.typeKeys(":qa!\r")
	term.waitForExit()
	if events := strings.Join(fake.seen(), ", "); !strings.HasSuffix(events, "stopped work, close work") {
		t.Errorf("events: %s", events)
	}
	if strings.Contains(term.logs.String(), "secret_thing") {
		t.Errorf("the log contains SQL:\n%s", term.logs)
	}
}

func TestMistakeEndToEnd(t *testing.T) {
	term := ready(t, &fakeDB{})
	term.typeKeys("iselect nme" + esc + "\r")
	term.waitFor("select nme   Unknown nme here")
	term.waitFor("Error 1054")
	term.typeKeys("ccselect 1" + esc)
	term.wait("the message to go", func(screen string) bool { return !strings.Contains(screen, "Unknown") })
}

func TestAnUndoneTransactionIsShown(t *testing.T) {
	term := ready(t, &fakeDB{})
	term.typeKeys("ibegin" + esc + "\r")
	term.waitFor("in transaction")
	term.typeKeys("ccundo" + esc + "\r")
	term.waitFor("deadlock")
	term.waitFor("undid the whole transaction")
}

func TestLookIntoATable(t *testing.T) {
	fake := &fakeDB{}
	term := ready(t, fake)
	term.typeKeys("iselect 1;\x1b\r")
	term.wait("the user's query", fake.saw("run select 1"))
	term.waitFor("hello")
	term.typeKeys(ctrlW + "h" + "/locked\r")
	term.waitFor("p first rows")
	term.typeKeys("p")
	term.wait("the look", fake.saw("run select * from main.locked"))
	term.waitFor("locked  1 row")
	term.typeKeys("\x1b")
	term.wait("the user's result", func(screen string) bool { return strings.Contains(screen, "─ 1 row") })
}

func TestQuittingATransaction(t *testing.T) {
	fake := &fakeDB{}
	state := app.New(config.Profile{Name: "work", Adapter: "fake", Fields: map[string]string{"name": "work"}})
	state.Passwords = map[string]db.Secret{"work": db.NewSecret("letmein")}
	state.QueryDir = t.TempDir()
	term := open(t, state, Config{Editor: neovim, Adapters: []db.Adapter{fake}})
	term.waitFor("[No Name]")
	term.typeKeys("\r")
	term.waitForConnection("work")
	term.typeKeys(ctrlW + "l")
	term.waitFor("enter run")
	term.typeKeys("ibegin;\x1b\r")
	term.waitFor("◆ in transaction")

	// Neovim is gone when we ask, and comes back with the same text.
	term.typeKeys(":qa\r")
	term.waitFor("Quit and roll back the open transaction?")
	term.typeKeys("n")
	term.waitFor("Still open")
	term.waitFor("begin;")
	term.typeKeys("ocommit;\x1b\r")
	term.wait("the commit", fake.saw("run commit"))
	term.wait("the transaction gone", func(screen string) bool { return !strings.Contains(screen, "in transaction") })

	term.typeKeys("ggVGcbegin;\x1b\r")
	term.waitFor("◆ in transaction")
	term.typeKeys(ctrlW + "h" + ctrlQ)
	term.waitFor("Quit and roll back the open transaction?")
	term.typeKeys("y")
	term.waitForExit()
}

func TestSeveralStatements(t *testing.T) {
	fake := &fakeDB{}
	term := ready(t, fake)
	term.typeKeys("ibegin;\rselect 1;\rselect nme;\rcommit;\x1bggVG\r")
	term.waitFor("stopped at 3 of 4")
	term.waitFor("begin;  ✓ 1 row")
	term.waitFor("◆ in transaction")
	if fake.saw("run commit")("") {
		t.Error("went on after a mistake")
	}
	term.typeKeys("3Gdd" + "ggVG\r")
	term.waitFor("3 statements")
	term.wait("the transaction gone", func(screen string) bool { return !strings.Contains(screen, "in transaction") })
	term.typeKeys(ctrlW + "j" + "gg\r")
	term.waitFor("1 of 3")
	term.typeKeys("\x1b")
	term.waitFor("3 statements")
}

// From a value in a result of one's own to the row it refers to, and back.
func TestJumpingEndToEnd(t *testing.T) {
	fake := &fakeDB{}
	term := ready(t, fake)
	term.typeKeys("iselect 7" + esc)
	term.wait("normal mode", func(s string) bool { return strings.Contains(s, "select 7") && strings.Contains(s, "enter run") })
	term.typeKeys("\r")
	term.waitFor("mine")
	term.typeKeys(ctrlW + "j")
	term.waitFor("enter whole row")
	term.typeKeys("gd")
	term.waitFor("hello") // the row of the other table
	term.wait("the statement that finds it", fake.saw("run select * from main.locked where id = 7"))
	term.typeKeys(esc)
	term.waitFor("mine")

	term.typeKeys(ctrlW + "kcc" + "select 7 slowly" + esc)
	term.wait("normal mode", func(s string) bool { return strings.Contains(s, "slowly") && strings.Contains(s, "enter run") })
	term.typeKeys("\r")
	term.wait("the second result", fake.saw("run select 7 slowly"))
	term.waitFor("mine")
	term.typeKeys(ctrlW + "j")
	term.waitFor("enter whole row")
	term.typeKeys("gd")
	term.waitFor("looking for its table")
	term.typeKeys("\x03")
	term.waitFor("Cancelled.")
	if strings.Contains(term.logs.String(), "locked") {
		t.Errorf("the log names a table:\n%s", term.logs)
	}
}
