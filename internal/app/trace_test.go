package app

import (
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/keymap"
)

// traceable has the user's own result, with the focus on its first value. The
// names of the columns are no help: "id" is the shop, and "shop" the id.
func traceable() State {
	state := referring()
	state.Profiles[0].Syntax.Traced = []string{"select"}
	state, _ = play(state, []Event{request, QueryFinished{ID: 1, Result: db.Result{
		Columns: []string{"id", "shop", "nr", "other", "sum", "parent"},
		Rows: [][]db.Value{
			{{Kind: db.Number, Text: "7"}, {Kind: db.Number, Text: "1"}, {Kind: db.Number, Text: "8"}, {Kind: db.Number, Text: "9"}, {Kind: db.Number, Text: "55"}, {}},
			{{Kind: db.Number, Text: "3"}, {Kind: db.Number, Text: "2"}, {Kind: db.Number, Text: "4"}, {Kind: db.Number, Text: "5"}, {Kind: db.Number, Text: "66"}, {Kind: db.Number, Text: "1"}},
		},
	}}})
	state, _ = play(state, keys("ctrl+w l ctrl+w j"))
	return state
}

func origin(column, source string) db.Origin {
	return db.Origin{Namespace: "shop", Table: "orders", Column: column, Source: source}
}

var origins = []db.Origin{origin("shop", "o"), origin("id", "o"), origin("nr", "o"), origin("nr", "p"), {}, origin("parent", "")}

func answer(state State, origins []db.Origin) Event {
	return Traced{ID: state.Tracing.ID, Origins: origins}
}

func TestJumpFromAnOwnResult(t *testing.T) {
	for typed, want := range map[string]string{
		"":            "select * from `shop`.`customers` where `id` = 7",
		"j":           "select * from `shop`.`customers` where `id` = 3",
		"l l":         "select * from `shop`.`parts` where `s` = 7 and `n` = 8", // the shop is called id here
		"j l l l l l": "select * from `shop`.`orders` where `id` = 1",
		"l":           "", // called shop, but it is the id
		"l l l":       "", // the shop of p isn't here, only that of o
		"l l l l":     "", // worked out
	} {
		for _, way := range []string{"g d", "enter g d"} {
			at, _ := play(traceable(), keys(typed))
			asked, effects := play(at, keys(way))
			question := only[Trace](effects)
			if len(question) != 1 || question[0].Columns != 6 || question[0].Statement != at.Run.Statement || question[0].Connection != 1 || len(queries(effects)) > 0 {
				t.Fatalf("%q: %+v", typed, effects)
			}
			state, effects := play(asked, []Event{answer(asked, origins)})
			got := queries(effects)
			if want == "" {
				if len(got) > 0 || state.Notice == "" || state.Run.ID != 1 {
					t.Errorf("%q: %v, notice %q", typed, got, state.Notice)
				}
				continue
			}
			if len(got) != 1 || got[0].Statement != want {
				t.Fatalf("%q %q: %v, notice %q\nwant %s", typed, way, got, state.Notice, want)
			}
			back, _ := play(state, append([]Event{QueryFinished{ID: 2, Result: aRow()}}, keys("esc")...))
			if back.Run.ID != 1 || back.Run.Row != at.Run.Row || back.Run.Column != at.Run.Column || back.Focus != Results {
				t.Errorf("%q: back at %d, %d, %d", typed, back.Run.ID, back.Run.Row, back.Run.Column)
			}
			// We ask only once for each result.
			if _, effects = play(back, keys("g d")); len(only[Trace](effects)) > 0 || len(queries(effects)) != 1 {
				t.Errorf("%q: asked again: %v", typed, effects)
			}
		}
	}
}

func TestNothingToTrace(t *testing.T) {
	refused := func(name, why string, state State) {
		t.Helper()
		after, effects := play(state, keys("g d"))
		if len(only[Trace](effects)) > 0 || len(queries(effects)) > 0 || !strings.Contains(after.Notice, why) {
			t.Errorf("%s: %v, notice %q", name, effects, after.Notice)
		}
	}
	null, _ := play(traceable(), keys("$"))
	refused("null", "null", null)
	other := traceable()
	other.Profiles = slices.Clone(other.Profiles)
	other.Profiles[0].Syntax.Traced = nil
	refused("a database that can't tell", "can't tell", other)
	call := traceable()
	call.Run.Statement = "call p()"
	refused("a statement that can't be followed", "CALL", call)
	for statement, why := range map[string]string{
		"select next_id()":            "next_id()", // it would count on
		"select @n := id from orders": "may change",
		"select 1 into outfile 'x'":   "may change",
	} {
		harmful := traceable()
		harmful.Profiles = slices.Clone(harmful.Profiles)
		harmful.Profiles[0].Syntax.Reading = map[string][]string{"select": {"outfile"}}
		harmful.Run.Statement = statement
		refused(statement, why, harmful)
	}
	busy := traceable()
	busy.Planning = Planning{ID: 9, Active: true, Connection: 1}
	refused("busy", "plan", busy)
	empty := traceable()
	empty.Run.Result.Rows = nil
	refused("no rows", "no value", empty)
	elsewhere := traceable()
	elsewhere.Run.Profile = "another"
	refused("another connection", "another connection", elsewhere)
	overview := traceable()
	overview.Batch = Batch{Runs: []Run{overview.Run}, Shown: true, View: overview.Run}
	if _, reason := jumpFrom(overview); !strings.Contains(reason, "Only") {
		t.Errorf("from the overview: %q", reason)
	}
	if after, effects := play(overview, keys("g d")); len(effects) > 0 || after.Tracing.Active {
		t.Errorf("from the overview: %v", effects)
	}
}

// A name may mean something else by now: after "use other", the same statement
// is about another table.
func TestNamesThatMoved(t *testing.T) {
	run := func(state State, statement string) State {
		state, _ = play(state, keys("ctrl+w k"))
		asked := request
		asked.Text, asked.Cursor = statement, 0
		state, _ = play(state, []Event{asked})
		state, _ = play(state, []Event{QueryFinished{ID: state.Run.ID, Result: traceable().Run.Result}})
		state, _ = play(state, keys("ctrl+w j"))
		return state
	}
	old := traceable()
	state := run(old, "create table x (id int)")
	if state.Run.ID != 2 {
		t.Fatalf("at %d", state.Run.ID)
	}
	first := state
	first.Run = old.Run
	if after, effects := play(first, keys("g d")); len(only[Trace](effects)) > 0 || !strings.Contains(after.Notice, "again") {
		t.Errorf("an older result: %v, %q", effects, after.Notice)
	}
	state = run(state, "select 1")
	if _, effects := play(state, keys("g d")); len(only[Trace](effects)) != 1 {
		t.Errorf("a newer one: %v", effects)
	}
	// A new session is back in the first database.
	state.Connection.ID = 7
	if after, effects := play(state, keys("g d")); len(only[Trace](effects)) > 0 || !strings.Contains(after.Notice, "again") {
		t.Errorf("in a new session: %v, %q", effects, after.Notice)
	}
}

func TestTracingUsesTheSession(t *testing.T) {
	asked, _ := play(traceable(), keys("g d"))
	if !asked.Tracing.Active || Loads(asked, LoadingOrigins) != asked.Tracing.ID {
		t.Fatalf("%+v", asked.Tracing)
	}
	if _, effects := play(asked, keys("g d")); len(effects) > 0 {
		t.Errorf("asks twice: %v", effects)
	}
	if after, effects := play(asked, append(keys("ctrl+w k"), request)); len(queries(effects)) > 0 || after.Notice == "" {
		t.Errorf("runs something else: %v", effects)
	}
	if _, effects := play(asked, []Event{CheckDue{ID: 1}}); len(only[CheckConnection](effects)) > 0 {
		t.Error("checks a connection that is in use")
	}
	for _, from := range []string{"ctrl+c", "ctrl+w k ctrl+c"} { // also from the editor
		_, effects := play(asked, keys(from))
		if got := only[CancelTrace](effects); len(got) != 1 || got[0].ID != asked.Tracing.ID {
			t.Errorf("%s: %v", from, effects)
		}
	}
	stopped, effects := play(asked, append(keys("ctrl+c"), TraceFailed{ID: asked.Tracing.ID, Problem: "context canceled", Cancelled: true}))
	if stopped.Tracing.Active || len(queries(effects)) > 0 || strings.Contains(stopped.Notice, "context") {
		t.Errorf("after stopping: %+v, %q", stopped.Tracing, stopped.Notice)
	}
	failed, _ := play(asked, []Event{TraceFailed{ID: asked.Tracing.ID, Problem: "denied"}})
	if failed.Tracing.Active || !strings.Contains(failed.Notice, "denied") {
		t.Errorf("after a failure: %+v, %q", failed.Tracing, failed.Notice)
	}
	if _, effects := play(failed, keys("g d")); len(only[Trace](effects)) != 1 {
		t.Error("can't try again")
	}
	lost, _ := play(asked, []Event{TraceFailed{ID: asked.Tracing.ID, Problem: "gone", ConnectionLost: true}})
	if lost.Connection.Status != Dropped {
		t.Errorf("connection %s", lost.Connection.Status)
	}
	late, effects := play(failed, []Event{Traced{ID: asked.Tracing.ID, Origins: origins}})
	if len(queries(effects)) > 0 || late.Run.Origins != nil {
		t.Error("a late answer counts")
	}
	// An adapter that gives nonsense must not bring us down.
	short, effects := play(asked, []Event{answer(asked, origins[:2])})
	if len(queries(effects)) > 0 || short.Tracing.Active || short.Notice == "" {
		t.Errorf("too few origins: %v", effects)
	}
}

// The prompt can be open before something else uses the session.
func TestExportsWaitForTheSession(t *testing.T) {
	naming := func(truncated bool) State {
		start := traceable()
		start.Run.Result.Truncated = truncated
		start.Profiles[0].Syntax.Reading = map[string][]string{"select": nil}
		state, _ := play(start, append(keys("g d e v"), append(typing("x"), keys("enter")...)...))
		if !state.Tracing.Active || !state.Saving.Open {
			t.Fatalf("%+v, %+v", state.Tracing, state.Saving)
		}
		return state
	}
	waiting := naming(true)
	refused, effects := play(waiting, []Event{FileChecked{ID: waiting.Saving.Asked}})
	if len(only[Export](effects)) > 0 || !refused.Saving.Open || refused.Exporting.Active || !strings.Contains(refused.Saving.Problem, "Still finding out") {
		t.Errorf("%v, %+v", effects, refused.Saving)
	}
	later, _ := play(refused, []Event{TraceFailed{ID: refused.Tracing.ID, Problem: "denied"}})
	later, _ = play(later, keys("enter"))
	if _, effects := play(later, []Event{FileChecked{ID: later.Saving.Asked}}); len(only[Export](effects)) != 1 {
		t.Errorf("not even later: %v", effects)
	}
	// The rows we have need no session.
	have := naming(false)
	if _, effects := play(have, []Event{FileChecked{ID: have.Saving.Asked}}); len(only[Export](effects)) != 1 {
		t.Errorf("what we have: %v", effects)
	}
}

// Who has gone on by the time the answer comes isn't taken anywhere.
func TestTheUserHasMovedOn(t *testing.T) {
	asked, _ := play(traceable(), keys("g d"))
	for _, typed := range []string{"l", "j", "ctrl+w k", "ctrl+w h", "ctrl+w h j j I"} {
		moved, _ := play(asked, keys(typed))
		state, effects := play(moved, []Event{answer(asked, origins)})
		if len(queries(effects)) > 0 || state.Tracing.Active || state.Focus != moved.Focus {
			t.Errorf("after %q: %v", typed, effects)
		}
		if state.Run.Origins == nil {
			t.Errorf("after %q the answer is lost", typed)
		}
	}
}

func TestTraceAfterReconnecting(t *testing.T) {
	dropped := traceable()
	dropped.Connection.Status = Dropped
	for typed, want := range map[string]int{"": 1, "l": 0, "ctrl+w h": 0} {
		state, effects := play(dropped, keys("g d"))
		if len(only[Trace](effects)) > 0 || !state.Connection.Reopening {
			t.Fatalf("%v", effects)
		}
		state, _ = play(state, keys(typed))
		_, effects = play(state, []Event{ConnectionOpened{ID: state.Connection.ID}})
		if got := only[Trace](effects); len(got) != want || want == 1 && got[0].Connection != state.Connection.ID {
			t.Errorf("after %q: %v", typed, got)
		}
	}
}

// Until we have asked, the hint is a guess by name. After that it is certain.
func TestTheHintOfAnOwnResult(t *testing.T) {
	state := traceable()
	for typed, want := range map[string][2]bool{"": {false, true}, "l": {true, false}, "l l": {true, true}, "l l l l": {false, false}, "$": {false, false}} {
		before, _ := play(state, keys(typed))
		if got := KeyContext(before) == keymap.Leading; got != want[0] {
			t.Errorf("%q: before, keys of %s", typed, KeyContext(before))
		}
		before.Run.Origins = origins
		if got := KeyContext(before) == keymap.Leading; got != want[1] {
			t.Errorf("%q: after, keys of %s", typed, KeyContext(before))
		}
	}
}

// There is nothing to go back to from the user's own result, so nothing says so.
func TestNoWayBackFromAnOwnResult(t *testing.T) {
	hints := func(state State) (back, jump bool) {
		for _, hint := range keymap.Hints(Bindings(state), KeyContext(state)) {
			back, jump = back || hint.Help == "back", jump || hint.Help == "go to its row"
		}
		return back, jump
	}
	own, _ := play(traceable(), keys("l"))
	if back, jump := hints(own); back || !jump {
		t.Errorf("own result: back %v, jump %v", back, jump)
	}
	if after, _ := play(own, keys("esc")); !reflect.DeepEqual(after.Run, own.Run) || after.Focus != own.Focus {
		t.Errorf("esc leads to %s", after.Focus)
	}
	look, _ := play(inRows(), keys("l"))
	if back, jump := hints(look); !back || !jump {
		t.Errorf("a table: back %v, jump %v", back, jump)
	}
	several := own
	several.Batch = Batch{Runs: []Run{own.Run}}
	if back, jump := hints(several); !back || !jump {
		t.Errorf("one of several: back %v, jump %v", back, jump)
	}
}

// A statement among several works the same, and keeps what we learned.
func TestTraceInABatch(t *testing.T) {
	state := traceable()
	second := state.Run
	second.ID = 2
	state.Batch = Batch{Runs: []Run{state.Run, second}, At: 0}
	state.Runs = 2
	state = drawOverview(state)
	state, _ = play(state, keys("g d"))
	state, effects := play(state, []Event{answer(state, origins)})
	if len(queries(effects)) != 1 {
		t.Fatalf("%v, notice %q", effects, state.Notice)
	}
	state, _ = play(state, append([]Event{QueryFinished{ID: 3, Result: aRow()}}, keys("esc esc")...))
	if !state.Batch.Shown || !reflect.DeepEqual(state.Batch.Runs[0].Origins, origins) || state.Batch.Runs[1].Origins != nil {
		t.Errorf("overview %v, origins %v and %v", state.Batch.Shown, state.Batch.Runs[0].Origins, state.Batch.Runs[1].Origins)
	}
}

// Whatever happens, no answer leaves the session busy, and no jump begins from
// a value the user isn't on.
func TestTracingHoldsTogether(t *testing.T) {
	random := rand.New(rand.NewPCG(3, 0)) //nolint:gosec // only picks keys
	pool := []string{"g d", "g d", "h", "l", "j", "k", "enter", "esc", "ctrl+c", "ctrl+w h", "ctrl+w l", "ctrl+w j", "ctrl+w h p", "answer", "answer", "fail", "result"}
	jumps := 0
	for range 2000 {
		state, typed, waiting := traceable(), []string{}, []int{}
		for range 30 {
			key := pool[random.IntN(len(pool))]
			typed = append(typed, key)
			var effects []Effect
			switch {
			case key == "answer" && len(waiting) > 0:
				was := state
				state, effects = play(state, []Event{Traced{ID: waiting[0], Origins: origins}})
				waiting = waiting[1:]
				if len(queries(effects)) > 0 {
					jumps++
					if was.Tracing.From != (Cell{Run: was.Run.ID, Row: was.Run.Row, Column: was.Run.Column}) || was.Focus != Results || was.Detail.Open {
						t.Fatalf("after %q: jumped from %+v at %+v", typed, was.Tracing.From, was.Run)
					}
				}
			case key == "fail" && len(waiting) > 0:
				state, effects = play(state, []Event{TraceFailed{ID: waiting[0], Problem: "no"}})
				waiting = waiting[1:]
			case key == "answer" || key == "fail":
			case key == "result":
				state, effects = play(state, []Event{QueryFinished{ID: state.Run.ID, Result: aRow()}})
			default:
				state, effects = play(state, keys(key))
			}
			for _, question := range only[Trace](effects) {
				waiting = append(waiting, question.ID)
			}
			if len(waiting) > 1 || state.Tracing.Active != (len(waiting) == 1) || state.Tracing.Active && state.Run.active() {
				t.Fatalf("after %q: %d questions, %+v", typed, len(waiting), state.Tracing)
			}
		}
	}
	if jumps < 200 {
		t.Errorf("only %d jumps", jumps)
	}
}

// A database that only reads a statement to say where its columns are from may be asked
// about any of them.
func TestTracingWithoutRunning(t *testing.T) {
	for _, statement := range []string{"select my_own(shop) from orders", "insert into orders values (1) returning *"} {
		for _, unrun := range []bool{false, true} {
			state := traceable()
			state.Profiles = slices.Clone(state.Profiles)
			state.Profiles[0].Syntax.Traced = []string{"select", "insert"}
			state.Profiles[0].Syntax.TracesUnrun = unrun
			state.Run.Statement = statement
			state, effects := play(state, keys("g d"))
			if asked := len(only[Trace](effects)) == 1; asked != unrun || !asked && state.Notice == "" {
				t.Errorf("%s: asked %v, notice %q", statement, asked, state.Notice)
			}
		}
	}
}
