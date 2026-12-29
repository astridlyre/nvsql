package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"flat9.dev/nvsql/internal/app"
	"flat9.dev/nvsql/internal/config"
	"flat9.dev/nvsql/internal/db"
)

// Save, replace, bring back and delete, all with real files.
func TestSavedQueriesEndToEnd(t *testing.T) {
	dir := t.TempDir()
	state := app.New(config.Profile{Name: "a/b", Adapter: "fake", Fields: map[string]string{"name": "work"}})
	state.Passwords = map[string]db.Secret{"a/b": db.NewSecret("letmein")}
	state.SavedDir, state.QueryDir = filepath.Join(dir, "saved"), t.TempDir()
	file := filepath.Join(dir, "saved", "a%2Fb", "top two.sql")
	content := func() string { text, _ := os.ReadFile(file); return string(text) }
	term := open(t, state, Config{Editor: neovim, Adapters: []db.Adapter{&fakeDB{}}})
	term.waitFor("enter connect")
	term.typeKeys("\r")
	term.waitForConnection("a/b")
	term.typeKeys(ctrlW + "l")
	term.waitFor("enter run")

	term.typeKeys("iselect secret_thing" + esc)
	term.waitFor("select secret_thing")
	term.typeKeys(":NvsqlSave top two\r")
	term.waitFor("Saved top two.")
	if content() != "select secret_thing;\n" {
		t.Errorf("wrote %q", content())
	}
	if info, err := os.Stat(filepath.Dir(file)); err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("folder: %v, %v", info, err)
	}

	term.typeKeys("ccselect other" + esc)
	term.waitFor("select other")
	term.typeKeys(":NvsqlSave\r")
	term.waitFor("Save query as")
	term.typeKeys("top two\r")
	term.waitFor("Replace top two?")
	if content() != "select secret_thing;\n" {
		t.Errorf("replaced it before the answer: %q", content())
	}
	term.typeKeys("y")
	term.waitFor("Saved top two.")
	if content() != "select other;\n" {
		t.Errorf("replaced it with %q", content())
	}

	term.typeKeys("ccsomething" + esc)
	term.wait("other text", func(s string) bool { return strings.Contains(s, "something") && !strings.Contains(s, "select other") })
	term.typeKeys("gs")
	term.waitFor("─ saved queries")
	term.waitFor("select other")
	term.typeKeys("\r")
	term.wait("the query in the editor", func(s string) bool {
		return strings.Contains(s, "select other;") && strings.Contains(s, "enter run") && !strings.Contains(s, "─ saved")
	})

	// The filter takes every key, also those that do something in the list.
	term.typeKeys("gs")
	term.waitFor("row 1 of 1")
	term.typeKeys("fDsP")
	term.waitFor("nothing fits")
	term.typeKeys("\x15oth tw")
	term.waitFor(`1 of 1 with "oth tw"`)
	term.typeKeys("\r")
	term.waitFor("row 1 of 1")
	term.typeKeys(esc)
	term.wait("all of them", func(s string) bool { return strings.Contains(s, "row 1 of 1") && !strings.Contains(s, "with") })
	term.typeKeys("D")
	term.waitFor("Delete top two?")
	term.typeKeys("y")
	term.waitFor("Deleted top two.")
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Errorf("still there: %v", err)
	}
	if strings.Contains(term.logs.String(), "secret_thing") {
		t.Errorf("the log has it:\n%s", term.logs)
	}
}
