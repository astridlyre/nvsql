package app

import (
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/keymap"
	"flat9.dev/nvsql/internal/sqltext"
)

// lookable is the store on a database that can show rows.
func lookable() State {
	state := browsing()
	state.Profiles[0].Syntax = sqltext.Syntax{
		Browse: "select * from <table>", Quotes: []sqltext.Quote{{Open: '`', Close: '`', Names: true}},
		Reading: map[string][]string{"select": nil}, Reshaping: []string{"create"},
	}
	state.Profiles[0].CountRows = true
	return state
}

func queries(effects []Effect) []RunQuery {
	var found []RunQuery
	for _, effect := range effects {
		if query, ok := effect.(RunQuery); ok {
			found = append(found, query)
		}
	}
	return found
}

func TestLookIntoATable(t *testing.T) {
	for typed, want := range map[string]string{
		"j j p":         "`shop`.`customers`",
		"j j l j j p":   "`shop`.`customers`", // from a column
		"j h j l j p":   "`shop`.`recent`",    // a view
		"j h j j l j p": "",                   // not a procedure
		"j p":           "",                   // not a group
		"p":             "",                   // not a connection
	} {
		state, effects := play(lookable(), keys(typed))
		if want == "" {
			if len(queries(effects)) > 0 || state.Run.Status != NotRun {
				t.Errorf("%q: %v", typed, effects)
			}
			continue
		}
		if got := queries(effects); len(got) != 1 || got[0] != (RunQuery{ID: 1, Connection: 1, Statement: "select * from " + want, Limit: queryLimit}) {
			t.Errorf("%q: %+v", typed, got)
		}
		if state.Focus != Sidebar || state.ResultsHidden || state.Run.Title == "" || !strings.Contains(want, state.Run.Title) {
			t.Errorf("%q: focus %s, hidden %v, title %q", typed, state.Focus, state.ResultsHidden, state.Run.Title)
		}
	}
	// A pane that can't be seen beside the sidebar gets the focus.
	if state, _ := play(lookable(), keys("ctrl+w o j j p")); state.Focus != Results {
		t.Errorf("zoomed: focus %s", state.Focus)
	}
	// Without a way to say it.
	silent := browsing()
	silent.Profiles[0].Syntax = sqltext.Syntax{}
	if state, effects := play(silent, keys("j j p")); len(queries(effects)) > 0 || state.Notice == "" {
		t.Errorf("%v, notice %q", effects, state.Notice)
	}
}

// It takes the session, so it waits its turn, and never asks first.
func TestLookWaitsItsTurn(t *testing.T) {
	busy, _ := play(lookable(), append([]Event{request}, keys("j j")...))
	state, effects := play(busy, keys("p"))
	if len(queries(effects)) > 0 || state.Run.ID != busy.Run.ID || state.Notice == "" {
		t.Errorf("while a query runs: %v, %q", effects, state.Notice)
	}
	state, effects = play(lookable(), keys("j j p p"))
	if len(queries(effects)) != 1 || state.Notice == "" {
		t.Errorf("twice: %v", effects)
	}
	asking := lookable()
	asking.PromptForMutations = true
	if state, effects := play(asking, keys("j j p")); Asking(state) || len(queries(effects)) != 1 {
		t.Errorf("asks: %v", effects)
	}

	// A dropped connection opens again for it, but only if the user is still there.
	dropped := lookable()
	dropped.Connection.Status = Dropped
	for typed, want := range map[string]int{"": 1, "j": 0, "ctrl+w l": 0} {
		state, _ := play(dropped, keys("j j p"))
		state, _ = play(state, keys(typed))
		_, effects = play(state, []Event{ConnectionOpened{ID: state.Connection.ID}})
		if got := len(queries(effects)); got != want {
			t.Errorf("reopened after %q: %d queries, want %d", typed, got, want)
		}
	}
}

func TestLookKeepsTheResult(t *testing.T) {
	big := table(50, 3)
	big.Truncated = true
	state, _ := play(lookable(), []Event{request, QueryFinished{ID: 1, Result: big}})
	state, _ = play(state, keys("ctrl+w l ctrl+w j j j l ctrl+w h"))
	before := state.Run

	state, _ = play(state, append(keys("j j p"), QueryFinished{ID: 2, Result: table(9, 2)}))
	if len(state.Run.Result.Rows) != 9 {
		t.Fatalf("shows %+v", state.Run)
	}
	in, _ := play(state, keys("ctrl+w l ctrl+w j"))
	if KeyContext(in) != keymap.Looking {
		t.Errorf("keys of %s", KeyContext(in))
	}
	for name, typed := range map[string]string{
		"esc in the sidebar": "esc", "esc in the results": "ctrl+w l ctrl+w j j l esc", "q": "ctrl+w l ctrl+w j q",
		"from a whole row": "ctrl+w l ctrl+w j enter esc esc", "under the indexes": "i esc esc",
	} {
		got, effects := play(state, keys(typed))
		if !reflect.DeepEqual(got.Run, before) || got.ResultsHidden || len(queries(effects)) > 0 {
			t.Errorf("%s: %+v", name, got.Run)
		}
	}

	// A late answer about the table isn't taken for one about the next query.
	next, _ := play(state, append(keys("esc"), request))
	if next.Run.ID == 2 {
		t.Error("an ID came twice")
	}
	late, _ := play(state, append(keys("esc"), RowsCounted{Run: 2, Rows: 777}))
	if late.Run.Total == 777 {
		t.Error("the total of the table is on the result")
	}
	late, _ = play(state, append([]Event{RowsCounted{Run: 1, Rows: 555}}, keys("esc")...))
	if late.Run.Total != 555 {
		t.Error("the total came while it was covered, and is lost")
	}
	// The user's own query takes the place of both.
	own, _ := play(state, append([]Event{request, QueryFinished{ID: 3, Result: table(1, 1)}}, keys("esc")...))
	if own.Run.ID != 3 || len(own.Behind) != 0 { // nor is it kept in memory
		t.Errorf("went back to %d", own.Run.ID)
	}

	// The count stops for the look, and starts again afterwards.
	_, effects := play(state, keys("esc"))
	if !reflect.DeepEqual(effects[len(effects)-1:], []Effect{CountRows{Run: 1, Connection: 1, Statement: before.Statement, Columns: 3, Within: countPatience}}) {
		t.Errorf("counting: %v", effects)
	}
}

func TestLookWithoutAResultBefore(t *testing.T) {
	state, _ := play(lookable(), append(keys("j j p"), QueryFinished{ID: 1, Result: table(3, 1)}))
	if got, _ := play(state, keys("ctrl+w l ctrl+w j esc")); !got.ResultsHidden || got.Focus != Sidebar || got.Run.Status != NotRun {
		t.Errorf("hidden %v, focus %s, %+v", got.ResultsHidden, got.Focus, got.Run)
	}
	failed, _ := play(lookable(), append(keys("j j p"), QueryFailed{ID: 1, Problem: "denied"}))
	if got, _ := play(failed, keys("esc")); failed.Run.Problem != "denied" || !got.ResultsHidden {
		t.Errorf("failed: %+v", got.Run)
	}
	// While it loads, esc must not leave a query behind that nobody can cancel.
	loading, _ := play(lookable(), keys("j j p esc"))
	if !loading.Run.active() {
		t.Error("lost sight of a running query")
	}
	if _, effects := play(loading, keys("ctrl+c")); !reflect.DeepEqual(effects[len(effects)-1:], []Effect{CancelQuery{ID: 1}}) {
		t.Errorf("cancel from the sidebar: %v", effects)
	}
	if _, effects := play(loading, keys("ctrl+w l ctrl+w j ctrl+c")); !reflect.DeepEqual(effects[len(effects)-1], CancelQuery{ID: 1}) {
		t.Errorf("cancel: %v", effects)
	}
}

// Whatever the user does in the sidebar, their result is there afterwards.
func TestNoLookLosesTheResult(t *testing.T) {
	random := rand.New(rand.NewPCG(3, 9)) //nolint:gosec // only picks keys
	pool := strings.Fields("j j k l h enter p p p i I esc G / n answer answer fail")
	start, _ := play(lookable(), []Event{request, QueryFinished{ID: 1, Result: table(50, 3)}})
	for range 500 {
		state, typed := start, []string{}
		used := map[int]bool{1: true}
		finish := func(ok bool) {
			if !state.Run.active() {
				return
			}
			if used[state.Run.ID] {
				t.Fatalf("after %q: ID %d again", typed, state.Run.ID)
			}
			used[state.Run.ID] = true
			event := Event(QueryFinished{ID: state.Run.ID, Result: db.Result{Columns: []string{"x"}}})
			if !ok {
				event = QueryFailed{ID: state.Run.ID, Problem: "no"}
			}
			state, _ = play(state, []Event{event})
		}
		for range 30 {
			key := pool[random.IntN(len(pool))]
			typed = append(typed, key)
			switch {
			case key == "answer", key == "fail":
				finish(key == "answer")
			case key == "enter" && state.Selected == Node{Profile: state.Selected.Profile}: // another connection
			default:
				state, _ = play(state, keys(key))
			}
		}
		finish(true)
		state, _ = play(state, keys("esc esc esc"))
		if !reflect.DeepEqual(state.Run.Result, start.Run.Result) || state.Run.ID != 1 || state.ResultsHidden {
			t.Fatalf("after %q: %d %q", typed, state.Run.ID, state.Run.Status)
		}
	}
}
