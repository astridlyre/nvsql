package app

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"flat9.dev/nvsql/internal/config"
	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/grid"
	"flat9.dev/nvsql/internal/screen"
)

// connected is ready to run queries: connection 1 is open, and Neovim, in
// normal mode, has the focus.
func connected() State {
	state, _ := play(atQuery(local, config.Profile{Name: "a/b", Adapter: "file"}), []Event{
		Resized{Width: 100, Height: 30}, EditorRedrew{Changes: []screen.Change{screen.ChangeMode{Name: "normal"}}}})
	state, _ = play(state, append(keys("ctrl+w h enter"), ConnectionOpened{ID: 1}))
	state, _ = play(state, keys("ctrl+w l"))
	return state
}

func table(rows, columns int) db.Result {
	result := db.Result{Columns: strings.Split(strings.Repeat("column ", columns), " ")[:columns]}
	for range rows {
		row := make([]db.Value, columns)
		for i := range row {
			row[i] = db.Value{Kind: db.Text, Text: "some text"}
		}
		result.Rows = append(result.Rows, row)
	}
	return result
}

var request = QueryRequested{Text: "select 1; select 2", Cursor: 12, For: ToRun}

func TestRunning(t *testing.T) {
	run := func(id int) RunQuery {
		return RunQuery{ID: id, Connection: 1, Statement: "select 2", Limit: queryLimit}
	}
	tests := []struct {
		name       string
		start      State
		events     []Event
		want       []Effect
		wantStatus RunStatus
		wantNotice string
	}{
		{name: "the statement under the cursor", events: []Event{request}, want: []Effect{run(1)}, wantStatus: Running},
		{name: "a selected statement", events: []Event{QueryRequested{Text: " a  b;\n", Selected: true, For: ToRun}},
			want: []Effect{RunQuery{ID: 1, Connection: 1, Statement: "a  b", Limit: queryLimit}}, wantStatus: Running},
		{name: "nothing there", events: []Event{QueryRequested{Text: "\n\nselect 1", For: ToRun}}, wantNotice: "No statement"},
		{name: "blank selection", events: []Event{QueryRequested{Text: " \n", Selected: true, For: ToRun}}, wantNotice: "No statement"},
		{name: "not connected", start: atQuery(local), events: []Event{request}, wantNotice: "Not connected"},
		{name: "one at a time", events: []Event{request, request}, want: []Effect{run(1)}, wantStatus: Running, wantNotice: "still running"},
		{name: "one after another", events: []Event{request, QueryFinished{ID: 1}, request}, want: []Effect{run(1), run(2)}, wantStatus: Running},

		{name: "cancel from the query pane", events: append([]Event{request}, keys("ctrl+c")...), want: []Effect{run(1), CancelQuery{ID: 1}}, wantStatus: Cancelling},
		{name: "cancel from the results", events: append([]Event{request}, keys("ctrl+w j ctrl+c")...), want: []Effect{run(1), CancelQuery{ID: 1}}, wantStatus: Cancelling},
		{name: "cancel once", events: append([]Event{request}, keys("ctrl+c ctrl+c")...), want: []Effect{run(1), CancelQuery{ID: 1}}, wantStatus: Cancelling},
		{name: "ctrl+c is Neovim's when nothing runs", events: keys("ctrl+c"), want: []Effect{SendKeys{Keys: "<C-c>"}}},
		{name: "enter is always Neovim's", events: keys("enter"), want: []Effect{SendKeys{Keys: "<CR>"}}},
		{name: "wait for the answer to a cancel", events: append(append([]Event{request}, keys("ctrl+c")...), request), want: []Effect{run(1), CancelQuery{ID: 1}}, wantStatus: Cancelling, wantNotice: "still running"},
		{name: "cancelled", events: append(append([]Event{request}, keys("ctrl+c")...), QueryFailed{ID: 1, Cancelled: true}), want: []Effect{run(1), CancelQuery{ID: 1}}, wantStatus: Cancelled},
		{name: "finished before it could be cancelled", events: append(append([]Event{request}, keys("ctrl+c")...), QueryFinished{ID: 1}), want: []Effect{run(1), CancelQuery{ID: 1}}, wantStatus: Succeeded},

		{name: "failed", events: []Event{request, QueryFailed{ID: 1, Problem: "syntax"}}, want: []Effect{run(1)}, wantStatus: Failed},
		{name: "late answer", events: []Event{request, QueryFinished{ID: 1}, request, QueryFailed{ID: 1}}, want: []Effect{run(1), run(2)}, wantStatus: Running},
		{name: "late result", events: []Event{request, QueryFailed{ID: 1}, request, QueryFinished{ID: 1}}, want: []Effect{run(1), run(2)}, wantStatus: Running},
		{name: "a second answer", events: []Event{request, QueryFailed{ID: 1}, QueryFinished{ID: 1}}, want: []Effect{run(1)}, wantStatus: Failed},
		{name: "switching gives up the query", events: append([]Event{request}, keys("ctrl+w h - j enter")...),
			want: []Effect{run(1), CloseConnection{ID: 1}, OpenConnection{ID: 2, Profile: config.Profile{Name: "a/b", Adapter: "file"}}}, wantStatus: Cancelled},
		{name: "answer after switching", events: append(append([]Event{request}, keys("ctrl+w h - j enter")...), QueryFinished{ID: 1}),
			want: []Effect{run(1), CloseConnection{ID: 1}, OpenConnection{ID: 2, Profile: config.Profile{Name: "a/b", Adapter: "file"}}}, wantStatus: Cancelled},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.start.Profiles == nil {
				tt.start = connected()
			}
			state, effects := play(tt.start, tt.events)
			effects = slicesWithout[ResizeEditor](effects) // the drawer takes some room
			if !reflect.DeepEqual(effects, tt.want) {
				t.Errorf("effects = %#v\nwant %#v", effects, tt.want)
			}
			if state.Run.Status != tt.wantStatus {
				t.Errorf("status = %q, want %q", state.Run.Status, tt.wantStatus)
			}
			if !strings.Contains(state.Notice, tt.wantNotice) || (state.Notice == "") != (tt.wantNotice == "") {
				t.Errorf("notice = %q, want %q", state.Notice, tt.wantNotice)
			}
		})
	}
}

func slicesWithout[T Effect](effects []Effect) []Effect {
	var rest []Effect
	for _, effect := range effects {
		if _, unwanted := effect.(T); !unwanted {
			rest = append(rest, effect)
		}
	}
	return rest
}

func TestResultIsKept(t *testing.T) {
	result := table(3, 2)
	state, _ := play(connected(), []Event{request, QueryFinished{ID: 1, Result: result, Took: time.Second}})
	want := Run{ID: 1, Profile: "local", Connection: 1, Statement: "select 2", Status: Succeeded, Took: time.Second, Result: result, Widths: []int{9, 9}}
	if !reflect.DeepEqual(state.Run, want) {
		t.Errorf("run = %+v\nwant %+v", state.Run, want)
	}
	if state.ResultsHidden || state.Focus != Query {
		t.Errorf("hidden %v, focus %s; want the drawer shown and the focus left alone", state.ResultsHidden, state.Focus)
	}
}

func TestNoticeLastsUntilTheNextKey(t *testing.T) {
	state, _ := play(connected(), append([]Event{QueryRequested{For: ToRun}}, keys("j")...))
	if state.Notice != "" {
		t.Errorf("notice = %q", state.Notice)
	}
}

// Without this, choosing the connection again would do nothing.
func TestLostConnectionCanBeReopened(t *testing.T) {
	state, effects := play(connected(), []Event{request, QueryFailed{ID: 1, Problem: "gone", ConnectionLost: true}})
	if state.Connection.Status != Dropped || state.Connection.Problem != "gone" || state.Run.Status != Failed {
		t.Errorf("connection %+v, run %s", state.Connection, state.Run.Status)
	}
	if len(effects) == 0 || effects[len(effects)-1] != (CloseConnection{ID: 1}) {
		t.Errorf("effects = %#v", effects)
	}
	_, effects = play(state, keys("ctrl+w h ctrl+l"))
	if len(effects) != 1 || !reflect.DeepEqual(effects[0], OpenConnection{ID: 2, Profile: local}) {
		t.Errorf("effects = %#v", effects)
	}
}

func TestMovingThroughResults(t *testing.T) {
	start, _ := play(connected(), append([]Event{request, QueryFinished{ID: 1, Result: table(100, 12)}}, keys("ctrl+w j")...))
	tests := map[string][2]int{ // row, column
		"": {0, 0}, "j j l": {2, 1}, "k h": {0, 0}, "G": {99, 0}, "G j": {99, 0}, "$": {0, 11}, "$ l": {0, 11},
		"$ 0": {0, 0}, "l l ^": {0, 0}, "G g g": {0, 0}, "ctrl+d": {5, 0}, "ctrl+d ctrl+u": {0, 0}, "down right": {1, 1},
	}
	for typed, want := range tests {
		state, _ := play(start, keys(typed))
		if got := [2]int{state.Run.Row, state.Run.Column}; got != want {
			t.Errorf("%q: %v, want %v", typed, got, want)
		}
	}
	if state, _ := play(connected(), keys("ctrl+w j j l G $ ctrl+d")); state.Run.Row != 0 || state.Run.Column != 0 {
		t.Errorf("without a result: %+v", state.Run)
	}

	// The drawer is 10 rows high below its line, one of them the header.
	state, _ := play(start, keys("G"))
	if state.Run.Top != 91 {
		t.Errorf("top = %d, want 91", state.Run.Top)
	}
	state, _ = play(state, keys("k k"))
	if state.Run.Top != 91 {
		t.Errorf("moving within the visible rows scrolled to %d", state.Run.Top)
	}
	if state, _ = play(state, keys("$")); state.Run.Left == 0 {
		t.Error("the last column is out of sight")
	}
	if state, _ = play(state, keys("0 ctrl+w o")); state.Run.Left != 0 || state.Run.Top != 73 {
		t.Errorf("zoomed: left %d, top %d, want 0 and 73", state.Run.Left, state.Run.Top)
	}
}

func TestQueriesFileFollowsTheConnection(t *testing.T) {
	start := connected()
	start.QueryDir = "/data"
	state, effects := play(start, keys("ctrl+w h - j enter"))
	if len(effects) < 2 || !reflect.DeepEqual(effects[1], OpenQueries{Path: "/data/a%2Fb.sql", Adapter: "file"}) {
		t.Errorf("effects = %#v", effects)
	}
	// A restarted Neovim knows nothing about it any more.
	_, effects = play(state, append([]Event{EditorExited{Problem: "crash"}}, keys("ctrl+w l enter")...))
	want := []Effect{StartEditor{Size: state.Editor.Size}, OpenQueries{Path: "/data/a%2Fb.sql", Adapter: "file"}}
	if !reflect.DeepEqual(effects, want) {
		t.Errorf("effects = %#v\nwant %#v", effects, want)
	}
}

// A key can reach Neovim before it hears of another connection. What it points at then
// belongs to the one before.
func TestLateRequestsRunNowhere(t *testing.T) {
	start := connected()
	start.QueryDir, start.SavedDir = "/data", "/saved"
	start.Profiles[1].Syntax = careful().Profiles[0].Syntax
	switched, _ := play(start, append(keys("ctrl+w h - j enter"), ConnectionOpened{ID: 2}))
	const before, now = "/data/local.sql", "/data/a%2Fb.sql"
	if switched.Connection.Status != Connected || queriesPath(start) != before || queriesPath(switched) != now {
		t.Fatalf("%+v, %s, %s", switched.Connection, queriesPath(start), queriesPath(switched))
	}
	for name, ask := range map[string]func(queries string) Event{
		"run": func(q string) Event { return QueryRequested{Text: "delete from t", For: ToRun, Queries: q} },
		"run all": func(q string) Event {
			return QueryRequested{Text: "select 1; select 2", Selected: true, For: ToRun, Queries: q}
		},
		"save":       func(q string) Event { return SaveRequested{Text: "select 1", Queries: q} },
		"save as it": func(q string) Event { return SaveRequested{Text: "select 1", Name: "x", Queries: q} },
	} {
		state, effects := play(switched, []Event{ask(before)})
		if len(effects) > 0 || state.Run.Status != NotRun || state.Saving.Open || Asking(state) || !strings.Contains(state.Notice, "connection before") {
			t.Errorf("%s: %#v, %q", name, effects, state.Notice)
		}
		// A Neovim without a file has never been on another connection.
		for _, queries := range []string{now, ""} {
			if state, effects := play(switched, []Event{ask(queries)}); state.Notice != "" || len(effects) == 0 && !state.Saving.Open {
				t.Errorf("%s from %q: nothing happens, %q", name, queries, state.Notice)
			}
		}
	}
	// The file stays the same when the connection comes back.
	dropped, _ := play(switched, []Event{ConnectionChecked{ID: 2, Problem: "gone"}})
	again, _ := play(dropped, []Event{QueryRequested{Text: "select 1", For: ToRun, Queries: now}})
	if again.Connection.Next.Statement != "select 1" {
		t.Errorf("after a drop: %+v, %q", again.Connection.Next, again.Notice)
	}
}

// The selected cell is in sight as a whole, with the space around it.
func TestTheSelectedCellIsInSight(t *testing.T) {
	for width := 60; width <= 160; width++ {
		state, _ := play(connected(), append([]Event{Resized{Width: width, Height: 30}, request, QueryFinished{ID: 1, Result: table(3, 12)}}, keys("ctrl+w j $")...))
		inside, ok := insideOf(state, Results)
		if !ok || state.Run.Column != 11 {
			t.Fatalf("width %d: %+v", width, state.Run)
		}
		used := 0
		for _, column := range state.Run.Widths[state.Run.Left:] {
			used += column + grid.Gap
		}
		if used -= grid.Gap - 2*grid.Pad; used > inside.Width {
			t.Fatalf("width %d: %d cells from column %d on, but room for %d", width, used, state.Run.Left, inside.Width)
		}
	}
}
