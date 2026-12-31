package tui

import (
	"os"
	"path/filepath"
	"testing"

	"flat9.dev/nvsql/internal/app"
	"flat9.dev/nvsql/internal/config"
	"flat9.dev/nvsql/internal/db"
)

// Without a place to write to, queries still run, and whatever isn't kept says so.
func TestNothingCanBeWritten(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root may write anything")
	}
	locked := filepath.Join(t.TempDir(), "locked")
	if err := os.Mkdir(locked, 0o500); err != nil {
		t.Fatal(err)
	}
	state := app.New(config.Profile{Name: "work", Adapter: "fake", History: true, Fields: map[string]string{"name": "work"}})
	state.Passwords = map[string]db.Secret{"work": db.NewSecret("letmein")}
	state.HistoryDir, state.QueryDir, state.SavedDir = filepath.Join(locked, "history"), filepath.Join(locked, "queries"), filepath.Join(locked, "saved")
	term := open(t, state, Config{Editor: neovim, Adapters: []db.Adapter{&fakeDB{}}})
	term.waitFor("enter connect")
	term.typeKeys("\r")
	term.waitForConnection("work")
	term.typeKeys(ctrlW + "l")
	term.waitFor("Not saved")
	term.typeKeys("iselect 1" + esc)
	term.waitFor("select 1")
	term.typeKeys("\r")
	term.waitFor("history") // is not kept
	term.typeKeys(":NvsqlSave top\r")
	term.waitFor("ermission denied")
	term.typeKeys(" ")
	term.typeKeys("\r") // and it still runs
	term.waitFor("1 row")
}
