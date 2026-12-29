package app

import (
	"strings"
	"testing"
	"time"

	"flat9.dev/nvsql/internal/keymap"
	"flat9.dev/nvsql/internal/sqltext"
)

// keeping is connected, and can save queries.
func keeping() State {
	state := recording()
	state.SavedDir = "/s"
	state.Profiles[0].Syntax.LineComments = []sqltext.LineComment{{Start: "--"}}
	return state
}

func shelf() QueriesLoaded {
	noon := time.Date(2026, 5, 4, 12, 0, 0, 0, time.UTC)
	return QueriesLoaded{ID: 1, Now: noon, Queries: []SavedQuery{
		{Name: "big", Problem: "too big", Changed: noon},
		{Name: "top customers", Text: "select *\nfrom customers", Changed: noon.AddDate(0, 0, -1)},
		{Name: "two", Text: "select 1;\nselect 2; -- done\n", Changed: noon},
	}}
}

// saveAs is what the prompt sends off in the end, from any state.
func saveAs(t *testing.T, state State, events ...Event) (State, []SaveQuery) {
	t.Helper()
	state, effects := play(state, events)
	return state, only[SaveQuery](effects)
}

func TestSavingAQuery(t *testing.T) {
	const text = "select 1;\nselect 2 from b; "
	free, taken := FileChecked{ID: 1}, FileChecked{ID: 1, Exists: true}
	want := SaveQuery{Path: "/s/local/top two.sql", Name: "top two", Text: "select 2 from b;\n"}
	replacing := want
	replacing.Replace = true
	named := SaveRequested{Text: text, Cursor: 12, Name: " top two "}
	ask := SaveRequested{Text: text, Cursor: 12}
	typed := append([]Event{ask}, keys("t o p space t w o enter")...)
	for name, tt := range map[string]struct {
		events []Event
		want   []SaveQuery
	}{
		"with a name":      {[]Event{named, free}, []SaveQuery{want}},
		"asking for one":   {append(typed, free), []SaveQuery{want}},
		"with the ending":  {[]Event{SaveRequested{Text: text, Cursor: 12, Name: "top two.sql"}, free}, []SaveQuery{want}},
		"before the check": {[]Event{named}, nil},
		"taken":            {[]Event{named, taken}, nil},
		"taken, yes":       {append([]Event{named, taken}, keys("y")...), []SaveQuery{replacing}},
		"taken, no":        {append([]Event{named, taken}, keys("n")...), nil},
		"cancelled":        {append([]Event{named, taken}, keys("n esc")...), nil},
		"typing went on":   {append(append([]Event{named}, keys("x")...), free), nil},
		"a selection":      {[]Event{SaveRequested{Text: "\nselect 1;\nselect 2 from b\n", Selected: true, Name: "top two"}, free}, []SaveQuery{{Path: want.Path, Name: want.Name, Text: "select 1;\nselect 2 from b;\n"}}},
	} {
		_, got := saveAs(t, keeping(), tt.events...)
		if len(got) != len(tt.want) || len(got) == 1 && got[0] != tt.want[0] {
			t.Errorf("%s: %+v, want %+v", name, got, tt.want)
		}
	}

	state, effects := play(keeping(), []Event{named})
	if checks := only[CheckFile](effects); len(checks) != 1 || checks[0] != (CheckFile{ID: 1, Path: want.Path, Private: true}) {
		t.Errorf("checks %+v", checks)
	}
	done, _ := play(state, []Event{free, QuerySaved{Name: "top two"}})
	if done.Saving.Open || !strings.Contains(done.Notice, "top two") || done.Focus != Query {
		t.Errorf("done: %+v, %q", done.Saving, done.Notice)
	}
	failed, _ := play(state, []Event{free, QuerySaved{Name: "top two", Problem: "disk full"}})
	if !strings.Contains(failed.Notice, "disk full") {
		t.Errorf("failed: %q", failed.Notice)
	}
	refused, _ := play(state, []Event{FileChecked{ID: 1, Problem: "no permission"}})
	if !refused.Saving.Open || refused.Saving.Problem != "no permission" {
		t.Errorf("refused: %+v", refused.Saving)
	}
}

// A name must never lead out of the folder, or to a file that no list shows.
func TestNamesOfQueries(t *testing.T) {
	for _, name := range []string{"a/b", "../x", "..", ".", ".hidden", "a\nb", "a\x1bb", ".sql", " .sql", "/"} {
		state, effects := play(keeping(), []Event{SaveRequested{Text: "select 1", Name: name}})
		if len(only[CheckFile](effects)) > 0 || state.Saving.Problem == "" || !state.Saving.Open {
			t.Errorf("%q: %+v, %v", name, state.Saving, effects)
		}
	}
	for profile, folder := range map[string]string{"a/b": "/s/a%2Fb/", "..": "/s/%2E./", ".x": "/s/%2Ex/"} {
		state := keeping()
		state.Profiles[0].Name = profile
		_, effects := play(state, []Event{SaveRequested{Text: "select 1", Name: "x"}})
		if got := only[CheckFile](effects); len(got) != 1 || got[0].Path != folder+"x.sql" {
			t.Errorf("connection %q: %+v", profile, got)
		}
	}
}

func TestNothingToSave(t *testing.T) {
	off := keeping()
	off.SavedDir = ""
	for name, tt := range map[string]struct {
		state State
		text  string
	}{"not connected": {atQuery(local), "select 1"}, "nothing there": {keeping(), " -- a\n"}, "no folder": {off, "select 1"}} {
		if got, effects := play(tt.state, []Event{SaveRequested{Text: tt.text, Name: "x"}}); got.Saving.Open || got.Notice == "" || len(only[CheckFile](effects)) > 0 {
			t.Errorf("%s: %+v, %q", name, got.Saving, got.Notice)
		}
	}
	// A question on the screen is answered first.
	asked := keeping()
	asked.PromptForMutations = true
	asked, _ = play(asked, []Event{one("delete x")})
	if got, _ := play(asked, []Event{SaveRequested{Text: "select 1"}}); got.Saving.Open {
		t.Error("slipped under a question")
	}
}

func TestSavedQueries(t *testing.T) {
	loading, effects := play(keeping(), []Event{ListRequested{List: SavedQueries}})
	if got := only[LoadQueries](effects); len(got) != 1 || got[0] != (LoadQueries{ID: 1, Folder: "/s/local"}) {
		t.Fatalf("%v", effects)
	}
	state, _ := play(loading, []Event{shelf()})
	if KeyContext(state) != keymap.Saved || len(Shown(state).Result.Rows) != 3 || Shown(state).Result.Rows[1][1].Text != "select * from customers" {
		t.Errorf("keys of %s, %+v", KeyContext(state), Shown(state).Result)
	}
	for typed, want := range map[string]string{
		"j enter": "select *\nfrom customers;\n", "G enter": "select 1;\nselect 2; -- done\n", "/ t o p enter enter": "select *\nfrom customers;\n",
	} {
		got, effects := play(state, keys(typed))
		if puts := only[PutText](effects); len(puts) != 1 || puts[0].Text != want || got.Detail.Open || got.Focus != Query || len(only[RunQuery](effects)) > 0 {
			t.Errorf("%q: %+v", typed, effects)
		}
	}
	if got, effects := play(state, keys("enter")); len(only[PutText](effects)) > 0 || !strings.Contains(got.Notice, "too big") {
		t.Errorf("unreadable: %q", got.Notice)
	}
	if back, _ := play(state, keys("esc")); back.Detail.Open || back.Focus != Query {
		t.Errorf("esc: %s", back.Focus)
	}
	empty, _ := play(loading, []Event{QueriesLoaded{ID: 1}})
	if _, effects := play(empty, keys("enter s D y")); len(effects) > 0 {
		t.Errorf("empty: %v", effects)
	}
	// One list in place of the other, and a late answer to the first.
	other, _ := play(loading, []Event{ListRequested{List: PastRuns}, shelf()})
	if other.Detail.List != PastRuns || Shown(other).Status != Running {
		t.Errorf("a late answer: %+v", Shown(other))
	}

	// Saving while the list is there brings it up to date.
	if _, effects := play(state, []Event{QuerySaved{Name: "x"}}); len(only[LoadQueries](effects)) != 1 {
		t.Errorf("saved: %v", effects)
	}
	below, _ := play(state, keys("j"))
	more := shelf()
	more.Queries = append([]SavedQuery{{Name: "a"}}, more.Queries...)
	if got, _ := play(below, []Event{more}); Shown(got).Row != 2 {
		t.Errorf("the selection is at %d", Shown(got).Row)
	}
}

func TestDeletingAQuery(t *testing.T) {
	state, _ := play(keeping(), []Event{ListRequested{List: SavedQueries}, shelf()})
	asked, effects := play(state, keys("G D"))
	if !Asking(asked) || KeyContext(asked) != keymap.Deleting || len(effects) > 0 || !strings.Contains(asked.Confirmation.Summary, "two") {
		t.Fatalf("asked %+v, %v", asked.Confirmation, effects)
	}
	for _, key := range []string{"n", "esc", "enter", "D"} {
		if got, effects := play(asked, keys(key)); len(effects) > 0 || Asking(got) || !got.Detail.Open || got.Notice != "Not deleted." {
			t.Errorf("%s: %v", key, effects)
		}
	}
	yes, effects := play(asked, keys("y"))
	if got := only[DeleteQuery](effects); len(got) != 1 || got[0] != (DeleteQuery{Path: "/s/local/two.sql", Name: "two"}) {
		t.Errorf("deletes %+v", got)
	}
	gone, _ := play(yes, []Event{QueryDeleted{Name: "two"}})
	if rows := Shown(gone).Result.Rows; len(rows) != 2 || Shown(gone).Row != 1 || len(gone.Detail.Queries) != 2 {
		t.Errorf("left: %v, at %d", rows, Shown(gone).Row)
	}
	if len(state.Detail.Queries) != 3 || state.Detail.Queries[2].Name != "two" {
		t.Error("the state before has changed")
	}
	if kept, _ := play(yes, []Event{QueryDeleted{Name: "two", Problem: "no permission"}}); len(Shown(kept).Result.Rows) != 3 || !strings.Contains(kept.Notice, "no permission") {
		t.Errorf("kept: %q", kept.Notice)
	}
}

func TestSavingFromAList(t *testing.T) {
	past, _ := play(keeping(), []Event{ListRequested{List: PastRuns}, past()})
	_, got := saveAs(t, past, append(keys("g g s d a y enter"), FileChecked{ID: 1})...)
	if want := (SaveQuery{Path: "/s/local/day.sql", Name: "day", Text: "select\n  1;\n"}); len(got) != 1 || got[0] != want {
		t.Errorf("from the history: %+v", got)
	}
	if secret, _ := play(past, keys("g g j j s")); secret.Saving.Open || secret.Notice == "" {
		t.Error("asks for a name for what was left out")
	}
	// Under another name: the old one is there to change.
	saved, _ := play(keeping(), []Event{ListRequested{List: SavedQueries}, shelf()})
	_, got = saveAs(t, saved, append(keys("G s 2 enter"), FileChecked{ID: 1})...)
	if len(got) != 1 || got[0].Name != "two2" || got[0].Text != "select 1;\nselect 2; -- done\n" {
		t.Errorf("from the saved ones: %+v", got)
	}
}
