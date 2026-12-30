package app

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/keymap"
)

// showing has the focus on a result with one row.
func showing(values ...db.Value) State {
	result := db.Result{Rows: [][]db.Value{values}}
	for i := range values {
		result.Columns = append(result.Columns, string(rune('a'+i)))
	}
	state, _ := play(browsing(), append([]Event{request, QueryFinished{ID: 1, Result: result}}, keys("ctrl+w l ctrl+w j")...))
	return state
}

// numbered is a table whose values all differ.
func numbered(rows, columns int) db.Result {
	result := table(rows, columns)
	for i, row := range result.Rows {
		for j := range row {
			row[j].Text = fmt.Sprintf("<%d.%d>", i, j)
		}
	}
	return result
}

func TestCopyValue(t *testing.T) {
	long := strings.Repeat("long ", 10_000)
	for name, tt := range map[string]struct {
		value db.Value
		want  string
	}{
		"longer than its column": {db.Value{Kind: db.Text, Text: long}, long},
		"lines and controls":     {db.Value{Kind: db.Text, Text: "a\n\tb\x1b \n"}, "a\n\tb\x1b \n"},
		"every digit":            {db.Value{Kind: db.Number, Text: "18446744073709551615.10"}, "18446744073709551615.10"},
		"empty":                  {db.Value{Kind: db.Text}, ""},
		"null":                   {db.Value{}, "NULL"},
		"binary":                 {db.Value{Kind: db.Binary, Text: strings.Repeat("\x00\xff", 500)}, "0x" + strings.Repeat("00ff", 500)},
	} {
		state, effects := play(showing(db.Value{Kind: db.Text, Text: "other"}, tt.value), keys("l y c"))
		if want := []Effect{Copy{What: "b", Text: tt.want}}; !reflect.DeepEqual(effects, want) {
			t.Errorf("%s: %.200v", name, effects)
		}
		if state.PendingKeys != "" || state.Focus != Results {
			t.Errorf("%s: pending %q, focus %s", name, state.PendingKeys, state.Focus)
		}
	}
}

func TestCopyRow(t *testing.T) {
	state := showing(db.Value{Kind: db.Number, Text: "1"}, db.Value{Kind: db.Text, Text: "x, y"}, db.Value{})
	for typed, want := range map[string]Copy{
		"l y j": {What: "the row as JSON", Text: `{"a":1,"b":"x, y","c":null}`},
		"l y v": {What: "the row as CSV", Text: `1,"x, y",`},
		"l y m": {What: "the row as Markdown", Text: "|   a | b    | c    |\n| --: | ---- | ---- |\n|   1 | x, y | NULL |"},
		"l y J": {What: "1 row as JSON", Text: "[\n{\"a\":1,\"b\":\"x, y\",\"c\":null}\n]"},
		"l y V": {What: "1 row as CSV", Text: "a,b,c\n1,\"x, y\","},
		"l y M": {What: "1 row as Markdown", Text: "|   a | b    | c    |\n| --: | ---- | ---- |\n|   1 | x, y | NULL |"},
	} {
		if _, effects := play(state, keys(typed)); !reflect.DeepEqual(effects, []Effect{want}) {
			t.Errorf("%s: %q", typed, effects)
		}
	}
}

// It is all rows, wherever the cursor is and whatever fits on the screen.
func TestCopyAllRows(t *testing.T) {
	result := numbered(1000, 2)
	for _, truncated := range []bool{false, true} {
		result.Truncated = truncated
		for _, statement := range []string{"select 1", "select @n := @n + 1"} {
			state := having(statement, truncated)
			state.Run.Result = result
			for _, place := range []string{"", "j j l", "j enter"} { // the last is a whole row
				at, _ := play(state, keys(strings.TrimSpace(place)))
				if place == "j j l" && Shown(at).Row != 2 {
					t.Fatalf("the cursor is in row %d", Shown(at).Row)
				}
				for key, format := range map[string]string{"J": "JSON", "V": "CSV", "M": "Markdown"} {
					_, effects := play(at, keys("y "+key))
					if len(effects) != 1 {
						t.Fatalf("%s: %v", key, effects)
					}
					copy := effects[0].(Copy)
					for _, value := range []string{result.Rows[0][0].Text, result.Rows[999][1].Text} {
						if !strings.Contains(copy.Text, value) {
							t.Errorf("%s at %q: %q is missing", key, place, value)
						}
					}
					what, rest := "1,000 rows as "+format, ""
					if truncated {
						what, rest = "only the first 1,000 rows", "e exports all."
						if statement != "select 1" { // an export would have no more either
							rest = "The result has more."
						}
					}
					if copy.What != what || copy.Rest != rest {
						t.Errorf("%s of %q, cut off %v: %q, %q", key, statement, truncated, copy.What, copy.Rest)
					}
				}
				// One row is there as a whole.
				if _, effects := play(at, keys("y j")); effects[0].(Copy).Rest != "" {
					t.Errorf("one row: %+v", effects)
				}
			}
		}
	}
}

// Where null only means that there is nothing to tell, the panes show nothing.
func TestCopyLeavesOutWhatIsNotShown(t *testing.T) {
	run := Run{Status: Succeeded, HideNull: true, Result: db.Result{Columns: []string{"a", "b"}, Rows: [][]db.Value{{{Kind: db.Text, Text: "x"}, {}}}}}
	for _, action := range []keymap.Action{keymap.CopyMarkdown, keymap.CopyAllMarkdown} {
		if got := copies[action](run).Text; strings.Contains(got, "NULL") || !strings.Contains(got, "x") {
			t.Errorf("%s:\n%s", action, got)
		}
	}
	if run.Result.Rows[0][1] != (db.Value{}) {
		t.Error("the result changed")
	}
}

func TestCopyTakesTheSelectedOne(t *testing.T) {
	state, _ := play(browsing(), []Event{request, QueryFinished{ID: 1, Result: numbered(50, 3)}})
	state, _ = play(state, keys("ctrl+w l ctrl+w j j j j l"))
	want := state.Run.Result.Rows[3][1].Text
	if _, effects := play(state, keys("y c")); len(effects) != 1 || effects[0].(Copy).Text != want {
		t.Errorf("effects %v, want %q", effects, want)
	}
	for _, key := range []string{"j", "v", "m"} {
		if _, effects := play(state, keys("y "+key)); len(effects) != 1 || !strings.Contains(effects[0].(Copy).Text, want) {
			t.Errorf("y %s: %v, want the row with %q", key, effects, want)
		}
	}
	// What covers the result is what counts.
	state, _ = play(state, append(keys("ctrl+w h j i"), Inspected{ID: 1, About: db.About{Indexes: []db.Index{{Name: "by_email"}}}}))
	if _, effects := play(state, keys("ctrl+w l ctrl+w j y c")); !reflect.DeepEqual(effects, []Effect{Copy{What: "name", Text: "by_email"}}) {
		t.Errorf("in the indexes: %v", effects)
	}
}

func TestNothingToCopy(t *testing.T) {
	at := func(events ...Event) State {
		state, _ := play(browsing(), append(events, keys("ctrl+w l ctrl+w j")...))
		return state
	}
	for name, state := range map[string]State{
		"no query yet": at(),
		"no rows":      at(request, QueryFinished{ID: 1, Result: db.Result{Columns: []string{"a"}}}),
		"no columns":   at(request, QueryFinished{ID: 1, Result: db.Result{Affected: 3}}),
		"failed":       at(request, QueryFailed{ID: 1, Problem: "no such table"}),
		"no answer":    at(append(keys("j i"), Event(Resized{Width: 90, Height: 30}))...),
	} {
		after, effects := play(state, keys("y c"))
		if effects != nil || !strings.Contains(after.Notice, "copy") {
			t.Errorf("%s: %v, notice %q", name, effects, after.Notice)
		}
	}
	// A running query has nothing yet, and y isn't bound there.
	if after, effects := play(at(request), keys("y c")); effects != nil || after.PendingKeys != "" {
		t.Errorf("running: %v, pending %q", effects, after.PendingKeys)
	}
}

// After y, any other key ends the copying and does nothing else.
// PostgreSQL has rows without columns: "select from customers".
func TestRowsWithoutColumns(t *testing.T) {
	empty, _ := play(browsing(), []Event{request, QueryFinished{ID: 1, Result: db.Result{Rows: [][]db.Value{{}, {}}}}})
	empty, _ = play(empty, keys("ctrl+w l ctrl+w j"))
	if empty.Focus != Results || len(Shown(empty).Result.Rows) != 2 {
		t.Fatalf("%+v", empty.Run)
	}
	inRecord, _ := play(empty, keys("enter"))
	for _, binding := range keymap.Default {
		for _, typed := range binding.Keys {
			for name, state := range map[string]State{"rows": empty, "one row": inRecord} {
				func() {
					defer func() {
						if problem := recover(); problem != nil {
							t.Errorf("%s, %s: %v", name, typed, problem)
						}
					}()
					play(state, append(keys(typed), keys("a enter")...))
				}()
			}
		}
	}
	if state, effects := play(empty, keys("y c")); len(only[Copy](effects)) > 0 || state.Notice != "There is nothing here to copy." {
		t.Errorf("%#v, %q", effects, state.Notice)
	}
}

func TestCopyCanBeCalledOff(t *testing.T) {
	before := showing(db.Value{Kind: db.Text, Text: "x"})
	for _, key := range []string{"esc", "x", "k", "ctrl+w", "ctrl+q", "y"} {
		after, effects := play(before, append(keys("y"), keys(key)...))
		if effects != nil || !reflect.DeepEqual(after, before) {
			t.Errorf("y %s: %v, pending %q", key, effects, after.PendingKeys)
		}
	}
}

func TestCopyIsConfirmed(t *testing.T) {
	state, _ := play(showing(db.Value{}), keys("y c"))
	if state.Notice != "" {
		t.Errorf("too early: %q", state.Notice)
	}
	for _, tt := range []struct {
		event Event
		want  string
	}{
		{Copied{What: "email"}, "Copied email."},
		{Copied{What: "email", Unsure: true}, "terminal"},
		{Copied{What: "only the first 9 rows", Rest: "e exports all."}, "Copied only the first 9 rows. e exports all."},
		{Copied{What: "only the first 9 rows", Rest: "e exports all.", Unsure: true}, "to copy only the first 9 rows. e exports all."},
		{CopyFailed{Problem: "wl-copy: exit status 1"}, "wl-copy: exit status 1"},
	} {
		if got, _ := play(state, []Event{tt.event}); !strings.Contains(got.Notice, tt.want) {
			t.Errorf("%#v: %q", tt.event, got.Notice)
		}
	}
}

// Every key that starts with y has to do something.
func TestCopiesAreBound(t *testing.T) {
	bound := map[keymap.Action]bool{}
	for _, binding := range keymap.Default {
		if strings.HasPrefix(binding.Keys[0], "y ") {
			bound[binding.Action] = true
		}
	}
	for action := range copies {
		if !bound[action] {
			t.Errorf("no key for %s", action)
		}
		delete(bound, action)
	}
	if hints := keymap.Hints(keymap.Default, keymap.Grid); len(hints) != 3 || hints[1] != (keymap.Entry{Keys: "y", Help: "copy"}) || hints[2] != (keymap.Entry{Keys: "e", Help: "export"}) {
		t.Errorf("hints %q", hints) // the choices show after y
	}
	if len(bound) > 0 {
		t.Errorf("keys without a meaning: %v", bound)
	}
}
