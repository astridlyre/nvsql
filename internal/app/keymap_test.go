package app

import (
	"slices"
	"strings"
	"testing"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/keymap"
	"flat9.dev/nvsql/internal/sqltext"
)

func rebound(t *testing.T, state State, keys map[string][]string) State {
	t.Helper()
	changed, problems := keymap.Change(keymap.Default, keys)
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	state.Keymap = changed
	return state
}

func TestOtherKeys(t *testing.T) {
	state := rebound(t, withBrowse(), map[string][]string{"disconnect": {"ctrl+x"}, "show about": {"f2"}, "back": {"backspace"}, "switch connection": {"f4"}})
	there := keys("j j")

	same, effects := play(state, append(there, keys("X")...))
	if same.Connection.Status != Connected || len(effects) != 0 {
		t.Error("the old key still works")
	}
	if gone, _ := play(state, append(there, keys("ctrl+x")...)); gone.Connection.Status == Connected {
		t.Error("the new key does nothing")
	}
	open, _ := play(state, append(there, keys("f2 ctrl+w l ctrl+w j")...))
	if !open.Detail.Open || !Passing(open, Results) {
		t.Fatal("nothing opened")
	}
	if closed, _ := play(open, keys("backspace")); closed.Detail.Open {
		t.Error("no way back")
	}
	choosing, _ := play(state, keys("f4"))
	if !choosing.Choice.Open {
		t.Fatal("no choice of connections")
	}
	for _, key := range []string{"f4", "backspace"} {
		if back, _ := play(choosing, keys(key)); back.Choice.Open || back.Selected != state.Selected {
			t.Errorf("%s does not lead back", key)
		}
	}
}

// Questions and prompts take the same keys as ever.
func TestAnswersStayTheSame(t *testing.T) {
	state := rebound(t, careful(), map[string][]string{"copy value": {"f2"}, "copy row as JSON": {"f3"}, "copy row as CSV": {"f4"}, "copy row as Markdown": {"f5"}, "copy all rows as JSON": {"f6"},
		"copy all rows as CSV": {"f7"}, "copy all rows as Markdown": {"f8"}, "quit": {"y"}})
	if _, effects := play(state, []Event{remove, keys("y")[0]}); len(only[RunQuery](effects)) != 1 {
		t.Errorf("y is no yes: %v", effects)
	}
}

func TestMessagesNameTheKeys(t *testing.T) {
	keysOf := map[string][]string{"copy value": {"f2"}, "export JSON": {"f3"}, "export CSV": {"f4"}, "search": {"f5"}, "find next": {"f6"}, "explain statement": {"f7"}, "show saved": {"f8"}}
	for name, tt := range map[string]struct {
		message   func(State) string
		want, now string
	}{
		"nothing to look for": {func(s State) string {
			s, _ = play(s, keys(keymap.First(Bindings(s), keymap.FindNext)))
			return s.Notice
		}, "Nothing to look for yet. / starts a search.", "Nothing to look for yet. f5 starts a search."},
		"more of a value": {func(s State) string { return moreOfIt(s) }, "… There is more. y c copies all of it.", "… There is more. f2 copies all of it."},
		"a plan instead": {func(s State) string {
			s.Profiles = slices.Clone(s.Profiles)
			s.Profiles[0].Syntax = sqltext.Syntax{Explained: []string{"delete"}, Measured: []string{"select"}}
			s, _ = play(s, []Event{QueryRequested{Text: "delete from t", Selected: true, For: ToMeasure}})
			return s.Notice
		}, "Not run: it may change something. g K shows its plan.", "Not run: it may change something. f7 shows its plan."},
		"no measuring": {func(s State) string {
			s.Profiles = slices.Clone(s.Profiles)
			s.Profiles[0].Syntax = sqltext.Syntax{Explained: []string{"select"}}
			s, _ = play(s, []Event{QueryRequested{Text: "select 1", Selected: true, For: ToMeasure}})
			return s.Notice
		}, "nvsql can't measure in this database. g K shows the plan.", "nvsql can't measure in this database. f7 shows the plan."},
		"saved": {func(s State) string {
			s, _ = play(s, []Event{QuerySaved{Name: "x"}})
			return s.Notice
		}, "Saved x. g s lists what is saved.", "Saved x. f8 lists what is saved."},
		"the rest": {func(s State) string { return exportsAll(s) }, "e exports all.", "f3 exports all."},
	} {
		if got := tt.message(browsing()); got != tt.want {
			t.Errorf("%s: %q", name, got)
		}
		if got := tt.message(rebound(t, browsing(), keysOf)); got != tt.now {
			t.Errorf("%s with other keys: %q", name, got)
		}
	}
	long := rebound(t, browsing(), keysOf)
	long.Width, long.Height, long.ResultsHidden, long.Focus = 100, 30, false, Results
	long.Run = Run{ID: 1, Status: Succeeded, Result: db.Result{Columns: []string{"a"}, Rows: [][]db.Value{{{Kind: db.Text, Text: strings.Repeat("x", 4*longestRow)}}}}}
	long, _ = play(long, keys("enter"))
	if lines := long.Record.Lines; len(lines) == 0 || !strings.Contains(lines[len(lines)-1].Text, "f2 copies") {
		t.Errorf("the whole row doesn't name it: %d lines", len(lines))
	}
}
