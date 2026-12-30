package app

import (
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/export"
	"flat9.dev/nvsql/internal/keymap"
	"flat9.dev/nvsql/internal/sqltext"
)

// having shows the result of a statement, with the focus on it.
func having(statement string, truncated bool) State {
	result := table(3, 2)
	result.Truncated = truncated
	start := careful()
	start.PromptForMutations = false
	state, _ := play(start, append([]Event{QueryRequested{Text: statement, Selected: true, For: ToRun}, QueryFinished{ID: 1, Result: result}}, keys("ctrl+w j")...))
	return state
}

// typing presses the keys that make a text.
func typing(text string) []Event {
	var events []Event
	for _, letter := range text {
		events = append(events, KeyPressed{Key: string(letter), Text: string(letter)})
	}
	return events
}

func TestExportWritesEveryRow(t *testing.T) {
	full, part := table(3, 2), table(3, 2)
	part.Truncated = true
	for name, tt := range map[string]struct {
		state State
		typed string
		want  Export
	}{
		"complete":           {having("select 1", false), "e j", Export{Format: export.JSONFile, Path: "x.json", Result: full}},
		"csv":                {having("select 1", false), "e v", Export{Format: export.CSVFile, Path: "x.csv", Result: full}},
		"only the first":     {having("select 1", true), "e v", Export{Format: export.CSVFile, Path: "x.csv", Connection: 1, Statement: "select 1"}},
		"it changes things":  {having("delete 1", true), "e v", Export{Format: export.CSVFile, Path: "x.csv", Result: part}},
		"it counts":          {having("select @n := @n + 1", true), "e v", Export{Format: export.CSVFile, Path: "x.csv", Result: part}},
		"it calls something": {having("select next_id() from t", true), "e v", Export{Format: export.CSVFile, Path: "x.csv", Result: part}},
	} {
		state, effects := play(tt.state, append(keys(tt.typed), typing("x")...))
		if effects != nil || !state.Saving.Open {
			t.Errorf("%s: too early: %#v", name, effects)
		}
		state, effects = play(state, keys("enter"))
		if len(effects) != 1 || effects[0] != (CheckFile{ID: state.Saving.Asked, Path: tt.want.Path}) {
			t.Fatalf("%s: %#v", name, effects)
		}
		state, effects = play(state, []Event{FileChecked{ID: state.Saving.Asked}})
		tt.want.ID = state.Exporting.ID
		if !reflect.DeepEqual(effects, []Effect{tt.want}) || state.Saving.Open || !state.Exporting.Active {
			t.Errorf("%s:\n got %#v\nwant %#v", name, effects, tt.want)
		}
	}
}

// The rows may come from a connection that is gone. Another database would give
// other rows.
func TestExportNeverAsksAnotherDatabase(t *testing.T) {
	state := having("select 1", true)
	state.Connection.ID = 2
	state, _ = play(state, append(keys("e v"), append(typing("x"), keys("enter")...)...))
	_, effects := play(state, []Event{FileChecked{ID: state.Saving.Asked}})
	if len(effects) != 1 || effects[0].(Export).Statement != "" || len(effects[0].(Export).Result.Rows) != 3 {
		t.Errorf("%#v", effects)
	}

	state, _ = play(having("select 1", true), append(keys("e v"), append(typing("x"), keys("enter")...)...))
	state.Connection.Status = ConnectionFailed
	state, effects = play(state, []Event{FileChecked{ID: state.Saving.Asked}})
	if effects != nil || !state.Saving.Open || !strings.Contains(state.Saving.Problem, "ot connected") {
		t.Errorf("lost while typing: %#v, %q", effects, state.Saving.Problem)
	}
}

func TestExportOfWhatCoversTheResult(t *testing.T) {
	state, _ := play(browsing(), append(keys("ctrl+w h j I"), Inspected{ID: 1, About: indexed(1)}))
	state, _ = play(state, append(keys("e j x"), keys("enter")...))
	_, effects := play(state, []Event{FileChecked{ID: state.Saving.Asked}})
	if exported := effects[0].(Export).Result; len(effects) != 1 || len(exported.Rows) != 1 || !reflect.DeepEqual(exported, Shown(state).Result) {
		t.Errorf("%#v", effects)
	}
	for name, state := range map[string]State{"nothing": having("select 1", false), "no rows": having("select 1", false)} {
		state.Run.Result.Rows = nil
		if after, effects := play(state, keys("e j")); effects != nil || after.Saving.Open || after.Notice == "" {
			t.Errorf("%s: %#v, notice %q", name, effects, after.Notice)
		}
	}
}

func TestNamingTheFile(t *testing.T) {
	for _, tt := range []struct {
		typed string
		text  string
		want  string // with | for the cursor
	}{
		{"", "", "|.csv"},
		{"", "a b", "a b|.csv"},
		{"left left right X", "日本", "日X|本.csv"},
		{"backspace", "日本", "日|.csv"},
		{"backspace backspace", "x", "|.csv"},
		{"end", "x", "x.csv|"},
		{"end right", "x", "x.csv|"},
		{"home left", "x", "|x.csv"},
		{"delete delete delete delete delete", "x", "x|"},
		{"home delete", "日本", "|本.csv"},
		{"ctrl+u", "a/b", "|.csv"},
		{"ctrl+w", "a/bc d", "a/|.csv"},
		{"ctrl+w ctrl+w", "a/bc", "|.csv"},
		{"ctrl+w ctrl+w ctrl+w", "/", "|.csv"},
		{"ctrl+q f1 up ctrl+x", "x", "x|.csv"},
		{"e v y j : q", "", "evyj:q|.csv"},
	} {
		state, effects := play(having("select 1", false), append(append(keys("e v"), typing(tt.text)...), keys(tt.typed)...))
		name := state.Saving.Name
		if got := name.Text[:name.Cursor] + "|" + name.Text[name.Cursor:]; got != tt.want || effects != nil {
			t.Errorf("%q, then %s: %q, want %q; %#v", tt.text, tt.typed, got, tt.want, effects)
		}
	}
	state, effects := play(having("select 1", false), append(keys("e v"), Pasted{Text: "/tmp/\x1ba\n"}))
	if state.Saving.Name.Text != "/tmp/a.csv" || effects != nil {
		t.Errorf("pasted: %q, %#v", state.Saving.Name.Text, effects)
	}
	for _, name := range []string{"", "dir/", "  "} {
		state, effects := play(having("select 1", false), append(append(keys("e v"), typing(name)...), keys("enter")...))
		if effects != nil || state.Saving.Problem == "" || !state.Saving.Open {
			t.Errorf("%q: %#v, problem %q", name, effects, state.Saving.Problem)
		}
	}
}

func TestCompletingFolders(t *testing.T) {
	names := []string{".git", "docs", "download", "downloads", "日本", "日曜"}
	for _, tt := range []struct {
		typed   string
		asks    string
		want    string
		folders []string
		problem bool
	}{
		{typed: "do", asks: "", want: "do|.csv", folders: []string{"docs", "download", "downloads"}},
		{typed: "doc", asks: "", want: "docs/|.csv"},
		{typed: "dow", asks: "", want: "download|.csv", folders: []string{"download", "downloads"}},
		{typed: "~/doc", asks: "~/", want: "~/docs/|.csv"},
		{typed: "/", asks: "/", want: "/|.csv", folders: names[1:]},
		{typed: "/a b/.", asks: "/a b/", want: "/a b/.git/|.csv"},
		{typed: "日", asks: "", want: "日|.csv", folders: names[4:]}, // never half a letter
		{typed: "x/nope", asks: "x/", want: "x/nope|.csv", problem: true},
	} {
		state, effects := play(having("select 1", false), append(append(keys("e v"), typing(tt.typed)...), keys("tab")...))
		if len(effects) != 1 || effects[0] != (ListFolders{ID: state.Saving.Asked, Path: tt.asks}) {
			t.Fatalf("%s: %#v", tt.typed, effects)
		}
		state, effects = play(state, []Event{FoldersListed{ID: state.Saving.Asked, Names: names}})
		name := state.Saving.Name
		if got := name.before() + "|" + name.after(); got != tt.want || effects != nil || !slices.Equal(state.Saving.Folders, tt.folders) || (state.Saving.Problem != "") != tt.problem {
			t.Errorf("%s: %q, want %q; folders %q, problem %q", tt.typed, got, tt.want, state.Saving.Folders, state.Saving.Problem)
		}
		if after, _ := play(state, keys("x")); after.Saving.Folders != nil || after.Saving.Problem != "" {
			t.Errorf("%s: old news stays", tt.typed)
		}
	}
	// These need no list.
	for typed, want := range map[string]string{"~": "~/", "..": "../", "a/..": "a/../"} {
		state, effects := play(having("select 1", false), append(append(keys("e v"), typing(typed)...), keys("tab")...))
		if state.Saving.Name.before() != want || effects != nil {
			t.Errorf("%s: %q, %#v", typed, state.Saving.Name.before(), effects)
		}
	}
	state, _ := play(having("select 1", false), append(keys("e v x"), keys("tab")...))
	asked := state.Saving.Asked
	if after, _ := play(state, []Event{FoldersListed{ID: asked, Problem: "permission denied"}}); after.Saving.Problem != "permission denied" {
		t.Errorf("problem %q", after.Saving.Problem)
	}
	after, _ := play(state, append(keys("y"), FoldersListed{ID: asked, Names: []string{"xavier"}}))
	if after.Saving.Name.Text != "xy.csv" {
		t.Errorf("a late answer changes what was typed since: %q", after.Saving.Name.Text)
	}
}

func TestReplacingAFile(t *testing.T) {
	checked, _ := play(having("select 1", false), keys("e v x enter"))
	if state, effects := play(checked, []Event{FileChecked{ID: checked.Saving.Asked, Problem: "permission denied"}}); effects != nil || state.Saving.Problem != "permission denied" {
		t.Errorf("problem: %#v, %q", effects, state.Saving.Problem)
	}
	if state, effects := play(checked, append(keys("y"), FileChecked{ID: checked.Saving.Asked})); effects != nil || !state.Saving.Open {
		t.Errorf("typed on: %#v", effects)
	}
	if state, effects := play(checked, append(keys("esc"), FileChecked{ID: checked.Saving.Asked})); effects != nil || state.Saving.Open {
		t.Errorf("gave up: %#v", effects)
	}

	exists, effects := play(checked, []Event{FileChecked{ID: checked.Saving.Asked, Exists: true}})
	if effects != nil || KeyContext(exists) != keymap.Replacing {
		t.Fatalf("no question: %#v", effects)
	}
	for _, key := range []string{"n", "esc", "enter", "ctrl+c", "x", "Y", "tab"} {
		state, effects := play(exists, keys(key))
		if effects != nil || KeyContext(state) != keymap.Naming || state.Saving.Name != exists.Saving.Name {
			t.Errorf("%s: %#v in %s", key, effects, KeyContext(state))
		}
	}
	_, effects = play(exists, keys("y"))
	if len(effects) != 1 || !effects[0].(Export).Replace {
		t.Errorf("yes: %#v", effects)
	}
}

func exporting(t *testing.T) State {
	t.Helper()
	state, _ := play(having("select 1", true), keys("e v x enter"))
	state, effects := play(state, []Event{FileChecked{ID: state.Saving.Asked}})
	if len(effects) != 1 || !state.Exporting.Active {
		t.Fatalf("%#v", effects)
	}
	return state
}

func TestExportProgress(t *testing.T) {
	start := func(truncated bool, counted ...Event) State {
		state, _ := play(having("select 1", truncated), append(keys("e v x"), counted...))
		state, _ = play(state, keys("enter"))
		state, _ = play(state, []Event{FileChecked{ID: state.Saving.Asked}})
		return state
	}
	size := len(having("select 1", true).Run.Result.Rows)
	early, _ := play(having("select 1", true), []Event{RowsCounted{Run: 1, Rows: 5000}})
	early, _ = play(early, keys("e v x enter"))
	early, _ = play(early, []Event{FileChecked{ID: early.Saving.Asked}})
	at := func(state State, rows ...int) (got [][2]int) {
		for _, n := range rows {
			state, _ = play(state, []Event{Ticked{Export: state.Exporting.ID, Rows: n}})
			written, total := state.Exporting.Progress()
			got = append(got, [2]int{written, total})
		}
		return got
	}
	for name, tt := range map[string]struct {
		got, want [][2]int
	}{
		"counted":                    {at(early, 0, 1200, 5000), [][2]int{{0, 5000}, {1200, 5000}, {5000, 5000}}},
		"counted at the prompt":      {at(start(true, RowsCounted{Run: 1, Rows: 5000}), 1200), [][2]int{{1200, 5000}}},
		"nobody counted":             {at(start(true), 0, 1200), [][2]int{{0, 0}, {1200, 0}}},
		"more by now":                {at(early, 5000, 5001, 7000), [][2]int{{5000, 5000}, {5001, 0}, {7000, 0}}},
		"the rows we have":           {at(start(false), 1), [][2]int{{1, size}}},
		"a tick of before says less": {at(early, 1200, 700), [][2]int{{1200, 5000}, {1200, 5000}}},
	} {
		if !reflect.DeepEqual(tt.got, tt.want) {
			t.Errorf("%s: %v, want %v", name, tt.got, tt.want)
		}
	}
	// A tick may still be about another export, or come after the end.
	other, _ := play(early, []Event{Ticked{Export: early.Exporting.ID - 1, Rows: 9}, Ticked{Rows: 9}})
	if rows, _ := other.Exporting.Progress(); rows != 0 {
		t.Errorf("%d rows of another export", rows)
	}
	// The total of another result says nothing about this one.
	prompt, _ := play(having("select 1", true), keys("e v x enter"))
	prompt.Run.ID, prompt.Run.Total = 9, 77
	prompt, _ = play(prompt, []Event{FileChecked{ID: prompt.Saving.Asked}})
	if _, total := prompt.Exporting.Progress(); total != 0 {
		t.Errorf("total %d, of another result", total)
	}
	// Whoever looks at something else meanwhile sees the same.
	away, _ := play(early, append(keys("ctrl+w h i"), Ticked{Export: early.Exporting.ID, Rows: 1200}))
	if rows, total := away.Exporting.Progress(); rows != 1200 || total != 5000 {
		t.Errorf("elsewhere: %d of %d", rows, total)
	}
}

func TestWhileExporting(t *testing.T) {
	state := exporting(t)
	id := state.Exporting.ID
	if after, effects := play(state, []Event{QueryRequested{Text: "select 2", Selected: true, For: ToRun}}); effects != nil || after.Run.ID != 1 || !strings.Contains(after.Notice, "export") {
		t.Errorf("a query: %#v, %q", effects, after.Notice)
	}
	if after, effects := play(state, keys("e j")); effects != nil || after.Saving.Open || after.Notice == "" {
		t.Errorf("another export: %#v, %q", effects, after.Notice)
	}
	for _, typed := range []string{"ctrl+c", "ctrl+w k ctrl+c"} { // from the results and the query
		if _, effects := play(state, keys(typed)); !reflect.DeepEqual(effects, []Effect{CancelExport{ID: id}}) {
			t.Errorf("%s: %#v", typed, effects)
		}
	}
	if after, _ := play(state, keys("j l")); after.Run.Row != 1 || after.Run.Column != 1 {
		t.Error("can't look at the rows meanwhile")
	}

	done, _ := play(state, []Event{ExportFinished{ID: id, Rows: 48210, Path: "/tmp/x.csv"}})
	if done.Exporting.Active || done.Run.Total != 48210 || !strings.Contains(done.Notice, "48,210 rows") || !strings.Contains(done.Notice, "/tmp/x.csv") {
		t.Errorf("done: total %d, %q", done.Run.Total, done.Notice)
	}
	failed, _ := play(state, []Event{ExportFailed{ID: id, Problem: "no space left on device"}})
	if failed.Exporting.Active || !strings.Contains(failed.Notice, "no space left") {
		t.Errorf("failed: %q", failed.Notice)
	}
	if after, _ := play(state, []Event{ExportFailed{ID: id, Cancelled: true, Problem: "context canceled"}}); after.Exporting.Active || strings.Contains(after.Notice, "context") || after.Notice == "" {
		t.Errorf("cancelled: %q", after.Notice)
	}
	lost, effects := play(state, []Event{ExportFailed{ID: id, Problem: "gone", ConnectionLost: true}})
	if lost.Connection.Status != Dropped || !reflect.DeepEqual(effects, []Effect{CloseConnection{ID: 1}}) {
		t.Errorf("lost: %#v", effects)
	}
	if after, effects := play(done, []Event{ExportFailed{ID: id, Problem: "gone", ConnectionLost: true}}); effects != nil || after.Connection.Status != Connected {
		t.Error("a second answer counts")
	}

	// The next connection has nothing to do with it.
	other, _ := play(state, append(keys("ctrl+w h - j enter"), ConnectionOpened{ID: 2}, QueryRequested{Text: "select 2", Selected: true, For: ToRun}))
	if other.Connection.ID != 2 || other.Run.Status != Running {
		t.Errorf("another connection has to wait: %+v, %q", other.Connection, other.Notice)
	}
	other, effects = play(other, []Event{ExportFailed{ID: id, Problem: "closed", ConnectionLost: true}})
	if effects != nil || other.Connection.Status != Connected {
		t.Errorf("the export took the new connection with it: %#v", effects)
	}
}

func TestCounting(t *testing.T) {
	counts := true
	finish := func(statement string, truncated bool) []Effect {
		state := careful()
		state.Profiles[0].CountRows = counts
		state.PromptForMutations = false
		result := table(3, 2)
		result.Truncated = truncated
		_, effects := play(state, []Event{QueryRequested{Text: statement, Selected: true, For: ToRun}, QueryFinished{ID: 1, Result: result}})
		return slices.DeleteFunc(effects, func(e Effect) bool { _, count := e.(CountRows); return !count })
	}
	if got := finish("select 1", true); !reflect.DeepEqual(got, []Effect{CountRows{Run: 1, Connection: 1, Statement: "select 1", Columns: 2, Within: countPatience}}) {
		t.Errorf("%#v", got)
	}
	if got := append(append(finish("select 1", false), finish("delete 1", true)...), finish("select @n := 1", true)...); len(got) > 0 {
		t.Errorf("counts: %#v", got)
	}
	counts = false
	if got := finish("select 1", true); len(got) > 0 {
		t.Errorf("counts although it was told not to: %#v", got)
	}
	state, _ := play(having("select 1", true), []Event{RowsCounted{Run: 1, Rows: 5000}})
	if state.Run.Total != 5000 {
		t.Errorf("total %d", state.Run.Total)
	}
	state, _ = play(state, []Event{QueryRequested{Text: "select 2", Selected: true, For: ToRun}, RowsCounted{Run: 1, Rows: 5000}})
	if state.Run.Total != 0 {
		t.Error("the total of another query")
	}
}

func TestExportsAreBound(t *testing.T) {
	bound := 0
	for _, binding := range keymap.Default {
		if strings.HasPrefix(binding.Keys[0], "e ") {
			bound++
			if exports[binding.Action] == "" {
				t.Errorf("%s has no format", binding.Action)
			}
		}
	}
	if bound != len(exports) || bound != len(export.Layouts) {
		t.Errorf("%d keys, %d actions, %d formats", bound, len(exports), len(export.Layouts))
	}
}

// Whatever happens in whatever order, these hold.
func TestExportsAreSafe(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2))
	typed := strings.Fields("e j v x / ~ . 日 enter enter tab esc y n left right home end delete backspace ctrl+w ctrl+u ctrl+c ctrl+w h l k j")
	statements := []string{"select 1", "delete 1", "select @n := 2"}
	for range 3000 {
		state := having(statements[random.IntN(3)], random.IntN(2) == 0)
		yes := false
		for range 60 {
			id := state.Questions - random.IntN(2)
			var event Event
			switch random.IntN(14) {
			case 0:
				event = FileChecked{ID: id, Exists: random.IntN(2) == 0}
			case 1:
				event = FoldersListed{ID: id, Names: []string{"日本", "日x", "x", ".y"}[random.IntN(4):]}
			case 2:
				event = ExportFinished{ID: id, Rows: 9}
			case 3:
				event = ExportFailed{ID: id, Problem: "x", ConnectionLost: random.IntN(3) == 0}
			case 4:
				event = QueryRequested{Text: statements[random.IntN(3)], Selected: true, For: ToRun}
			case 5:
				event = QueryFinished{ID: state.Run.ID, Result: db.Result{Columns: []string{"a"}, Rows: table(2, 1).Rows, Truncated: true}}
			case 6:
				event = Pasted{Text: "a/\n日"}
			default:
				event = keys(typed[random.IntN(len(typed))])[0]
			}
			before := state
			var effects []Effect
			state, effects = Update(state, event)
			key, _ := event.(KeyPressed)
			yes = KeyContext(before) == keymap.Replacing && key.Key == "y"
			busy := before.Exporting.Active && before.Exporting.Connection == before.Connection.ID
			for _, effect := range effects {
				switch effect := effect.(type) {
				case Export:
					if effect.Replace && !yes {
						t.Fatalf("replaces unasked after %#v", event)
					}
					if effect.Statement != "" && (!sqltext.Repeatable(effect.Statement, currentProfile(before).Syntax) || effect.Connection != state.Connection.ID) {
						t.Fatalf("repeats %#v", effect)
					}
					if before.Exporting.Active || before.Run.active() && effect.Statement != "" {
						t.Fatal("two at a time")
					}
				case RunQuery:
					if busy || before.Saving.Open {
						t.Fatalf("a query during an export, after %#v", event)
					}
				case SendKeys, PasteText:
					if before.Saving.Open {
						t.Fatalf("%#v went to Neovim", event)
					}
				default:
				}
			}
			name := state.Saving.Name
			if !utf8.ValidString(name.Text) || !utf8.ValidString(name.before()) || strings.Contains(name.Text, "\n") {
				t.Fatalf("name %q", name.Text)
			}
			if out, _ := play(state, keys("esc esc")); out.Saving.Open {
				t.Fatalf("no way out of %+v", state.Saving)
			}
		}
	}
}
