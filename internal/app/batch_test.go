package app

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"
	"time"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/keymap"
	"flat9.dev/nvsql/internal/sqltext"
)

const block = "begin;\nupdate a set b = 1;\nselect 1;\ncommit;\n"

var several = QueryRequested{Text: block, Selected: true, For: ToRun, Place: Place{Buffer: 3, At: 100}}

// batching is connected to a database whose statements we know.
func batching() State {
	state := connected()
	state.Profiles[0].Syntax = sqltext.Syntax{
		Reading: map[string][]string{"select": nil, "begin": nil, "commit": nil}, Reshaping: []string{"create"}, Explained: []string{"select"},
		Browse: "select * from <table>",
	}
	state.Profiles[0].CountRows = true
	return state
}

func changed(id, rows int) Event {
	return QueryFinished{ID: id, Result: db.Result{Affected: int64(rows)}, Took: 2 * time.Millisecond}
}

func done(id int) Event { return QueryFinished{ID: id, Result: db.Result{Affected: db.Unknown}} }

func gave(id, rows int) Event { return QueryFinished{ID: id, Result: table(rows, 2)} }

func only[T Effect](effects []Effect) []T {
	var found []T
	for _, effect := range effects {
		if e, ok := effect.(T); ok {
			found = append(found, e)
		}
	}
	return found
}

// outcomes are the second column of the overview.
func outcomes(state State) string {
	var texts []string
	for _, row := range state.Batch.View.Result.Rows {
		texts = append(texts, row[1].Text)
	}
	return strings.Join(texts, ", ")
}

func TestStatementsRunInOrder(t *testing.T) {
	state := batching()
	events := []Event{several, done(1), changed(2, 7), gave(3, 5), done(4)}
	statements := []string{"begin", "update a set b = 1", "select 1", "commit"}
	views := []string{"running, , , ", "done, running, , ", "done, 7 rows affected, running, ", "done, 7 rows affected, 5 rows, running", "done, 7 rows affected, 5 rows, done"}
	notes := []string{"", "✓ done", "✓ 7 rows affected  2.0 ms", "✓ 5 rows", "✓ done"}
	for i, event := range events {
		var effects []Effect
		state, effects = play(state, []Event{event})
		queries := only[RunQuery](effects)
		if i < len(statements) && (len(queries) != 1 || queries[0].Statement != statements[i] || queries[0].ID != i+1) || i == len(statements) && len(queries) > 0 {
			t.Fatalf("step %d: %+v", i, queries)
		}
		if got := outcomes(state); got != views[i] {
			t.Errorf("step %d: %q, want %q", i, got, views[i])
		}
		noted := only[NoteOutcome](effects)
		if (len(noted) == 1) != (i > 0) {
			t.Fatalf("step %d: notes %+v", i, noted)
		}
		if i > 0 && (!strings.HasPrefix(noted[0].Text, notes[i]) || noted[0].Statement != statements[i-1] ||
			noted[0].Place != Place{Buffer: 3, At: 100 + strings.Index(block, statements[i-1])}) {
			t.Errorf("step %d: %+v", i, noted[0])
		}
		if state.ResultsHidden || state.Focus != Query || i < len(statements) && !state.Batch.Shown {
			t.Errorf("step %d: hidden %v, focus %s, shown %v", i, state.ResultsHidden, state.Focus, state.Batch.Shown)
		}
	}
	// Only one had rows, so there they are. The overview is behind them.
	if state.Batch.Shown || len(Shown(state).Result.Rows) != 5 || Shown(state).Statement != "select 1" {
		t.Errorf("shows %+v", Shown(state))
	}
	over, _ := play(state, keys("ctrl+w j esc"))
	if !over.Batch.Shown || KeyContext(over) != keymap.Overview || Shown(over).Row != 2 {
		t.Errorf("after esc: %+v", over.Batch.View)
	}
}

func TestOverviewLeadsToEachResult(t *testing.T) {
	event := QueryRequested{Text: "select 1; select 2; delete from a", Selected: true, For: ToRun}
	big := table(1000, 2)
	big.Truncated = true
	state, effects := play(batching(), []Event{event, gave(1, 3), QueryFinished{ID: 2, Result: big}, changed(3, 1)})
	if !state.Batch.Shown || len(only[CountRows](effects)) > 0 {
		t.Fatalf("shown %v, counts %v", state.Batch.Shown, only[CountRows](effects))
	}
	state, _ = play(state, keys("ctrl+w j g g"))
	first, _ := play(state, keys("enter j j l"))
	if len(Shown(first).Result.Rows) != 3 || KeyContext(first) != keymap.Looking {
		t.Errorf("the first: %+v", Shown(first))
	}
	if again, _ := play(first, keys("esc enter")); Shown(again).Row != 2 || Shown(again).Column != 1 {
		t.Errorf("lost the place in it: %d, %d", Shown(again).Row, Shown(again).Column)
	}
	second, effects := play(first, keys("esc j enter"))
	if len(Shown(second).Result.Rows) != 1000 || !reflect.DeepEqual(only[CountRows](effects), []CountRows{{Run: 2, Connection: 1, Statement: "select 2", Columns: 2, Within: countPatience}}) {
		t.Errorf("the second: %v", effects)
	}
	counted, _ := play(second, append(keys("esc"), RowsCounted{Run: 2, Rows: 5000}))
	if !strings.Contains(outcomes(counted), "first 1,000 of 5,000 rows") {
		t.Errorf("the count is lost: %q", outcomes(counted))
	}
	if _, effects := play(counted, keys("enter")); len(only[CountRows](effects)) > 0 {
		t.Error("counts again")
	}
	if third, _ := play(state, keys("j j enter")); Shown(third).Statement != "delete from a" || Shown(third).Result.Affected != 1 {
		t.Errorf("the third: %+v", Shown(third))
	}
	// Whole rows, plans and looks all lead back.
	for _, typed := range []string{"enter enter esc esc", "enter esc", "ctrl+w h g g esc ctrl+w p"} {
		if got, _ := play(state, keys(typed)); !got.Batch.Shown {
			t.Errorf("%q does not lead back", typed)
		}
	}
	// So does the next run, which is another one.
	next, _ := play(state, []Event{request, gave(4, 1)})
	if len(next.Batch.Runs) > 0 || next.Batch.Shown || Shown(next).ID != 4 {
		t.Errorf("the batch stays: %+v", next.Batch)
	}
}

func TestStoppingAtAProblem(t *testing.T) {
	running, _ := play(batching(), []Event{several, done(1)})
	failed, effects := play(running, []Event{QueryFailed{ID: 2, Problem: "no table a", Transaction: db.OpenTransaction}})
	if len(only[RunQuery](effects)) > 0 || outcomes(failed) != "done, failed: no table a, not run, not run" || !failed.Batch.Shown || failed.Batch.View.Row != 1 {
		t.Errorf("%q, %v", outcomes(failed), effects)
	}
	if marks := only[MarkMistake](effects); len(marks) != 1 || marks[0].Statement != "update a set b = 1" || marks[0].Place.At != 107 {
		t.Errorf("marks %+v", marks)
	}
	if !strings.Contains(failed.Notice, "2 of 4") || !InTransaction(failed) {
		t.Errorf("notice %q", failed.Notice)
	}
	if opened, _ := play(failed, keys("ctrl+w j enter")); Shown(opened).Problem != "no table a" {
		t.Errorf("the whole message: %+v", Shown(opened))
	}
	if opened, _ := play(failed, keys("ctrl+w j G enter")); !opened.Batch.Shown || opened.Notice == "" {
		t.Error("opens what never ran")
	}

	// ctrl+c stops all of it, even if the statement was done by then.
	cancelling, effects := play(running, keys("ctrl+c"))
	if !reflect.DeepEqual(only[CancelQuery](effects), []CancelQuery{{ID: 2}}) {
		t.Errorf("cancel: %v", effects)
	}
	for _, answer := range []Event{QueryFailed{ID: 2, Cancelled: true, Problem: "x"}, changed(2, 3)} {
		state, effects := play(cancelling, []Event{answer})
		if len(only[RunQuery](effects)) > 0 || busy(state) || !strings.HasSuffix(outcomes(state), "not run, not run") {
			t.Errorf("%T: %q, %v", answer, outcomes(state), effects)
		}
	}
	// A new session must not get the rest.
	reconnecting := running
	reconnecting.Profiles[0].AutoReconnect = true
	state, effects := play(reconnecting, []Event{QueryFailed{ID: 2, Problem: "gone", ConnectionLost: true}, ConnectionOpened{ID: 2}})
	if len(only[RunQuery](effects)) > 0 || !strings.HasSuffix(outcomes(state), "not run, not run") {
		t.Errorf("lost: %q, %v", outcomes(state), effects)
	}
	// Nor must another database.
	state, _ = play(running, keys("ctrl+w h - j enter"))
	state, effects = play(state, []Event{changed(2, 1)})
	if len(only[RunQuery](effects)) > 0 || !strings.Contains(outcomes(state), "cancelled, not run") {
		t.Errorf("switched: %q, %v", outcomes(state), effects)
	}
}

func TestAskingForSeveral(t *testing.T) {
	state := batching()
	state.PromptForMutations = true
	asked, effects := play(state, []Event{several})
	if len(only[RunQuery](effects)) > 0 || asked.Confirmation.Summary != "4 statements, 1 of which may change something" {
		t.Fatalf("asked %+v", asked.Confirmation)
	}
	if got, effects := play(asked, keys("y")); len(only[RunQuery](effects)) != 1 || len(got.Batch.Runs) != 4 {
		t.Errorf("yes: %v", effects)
	}
	if got, effects := play(asked, keys("n")); len(only[RunQuery](effects)) > 0 || len(got.Batch.Runs) > 0 {
		t.Errorf("no: %v", effects)
	}
	reads := QueryRequested{Text: "select 1; select 2", Selected: true, For: ToRun}
	if got, effects := play(state, []Event{reads}); Asking(got) || len(only[RunQuery](effects)) != 1 {
		t.Error("asks although nothing changes")
	}
}

func TestSeveralAtOtherTimes(t *testing.T) {
	state := batching()
	for name, event := range map[string]QueryRequested{
		"plans":    {Text: block, Selected: true, For: ToExplain},
		"measures": {Text: block, Selected: true, For: ToMeasure},
		"too many": {Text: strings.Repeat("select 1;", longestBatch+1), Selected: true, For: ToRun},
	} {
		if got, effects := play(state, []Event{event}); len(effects) > 0 || got.Notice == "" {
			t.Errorf("%s: %v", name, effects)
		}
	}
	// Without a selection it is one, wherever the cursor is.
	if got, _ := play(state, []Event{QueryRequested{Text: block, Cursor: 10, For: ToRun}}); got.Run.Statement != "update a set b = 1" || len(got.Batch.Runs) > 0 {
		t.Errorf("ran %q", got.Run.Statement)
	}
	// One selected statement is no batch, and needs no semicolon.
	if got, _ := play(state, []Event{QueryRequested{Text: "\nselect 1;\n", Selected: true, For: ToRun, Place: Place{Buffer: 1, At: 5}}}); got.Run.Statement != "select 1" || got.Run.Place.At != 6 || len(got.Batch.Runs) > 0 {
		t.Errorf("one: %+v", got.Run)
	}
	// On a dropped connection only what changes nothing waits for a new one.
	dropped := batching()
	dropped.Connection.Status = Dropped
	for text, want := range map[string]int{"select 1; select 2": 1, block: 0} {
		waiting, _ := play(dropped, []Event{QueryRequested{Text: text, Selected: true, For: ToRun}})
		got, effects := play(waiting, []Event{ConnectionOpened{ID: 2}})
		if len(only[RunQuery](effects)) != want || want == 1 && len(got.Batch.Runs) != 2 {
			t.Errorf("%q: %v", text, effects)
		}
	}
	// The names load once, not after each.
	create := QueryRequested{Text: "create a; create b; select 1", Selected: true, For: ToRun}
	_, effects := play(state, []Event{create, done(1), done(2), gave(3, 1)})
	if len(only[LoadSchema](effects)) != 1 {
		t.Errorf("loads names: %v", only[LoadSchema](effects))
	}
}

func TestLookFromTheOverview(t *testing.T) {
	state := browsing()
	state.Profiles = batching().Profiles
	state, _ = play(state, []Event{QueryRequested{Text: "select 1; select 2", Selected: true, For: ToRun}, gave(1, 3), gave(2, 4)})
	looked, _ := play(state, append(keys("j p"), gave(3, 9)))
	if len(Shown(looked).Result.Rows) != 9 || looked.Batch.Shown {
		t.Fatalf("shows %+v", Shown(looked))
	}
	if back, _ := play(looked, keys("p")); back.Batch.Shown {
		t.Error("a second look shows the overview")
	}
	if back, _ := play(looked, keys("esc")); !back.Batch.Shown || outcomes(back) != "3 rows, 4 rows" {
		t.Errorf("came back to %+v", Shown(back))
	}
	twice, _ := play(looked, append(keys("p"), gave(4, 9)))
	if back, _ := play(twice, keys("esc")); !back.Batch.Shown {
		t.Errorf("after two looks: %+v", Shown(back))
	}
	inside, _ := play(state, append(keys("ctrl+w l ctrl+w j g g enter ctrl+w h j p"), gave(3, 9)))
	if back, _ := play(inside, keys("esc")); back.Batch.Shown || len(Shown(back).Result.Rows) != 3 {
		t.Errorf("came back to %+v", Shown(back))
	}
}

// Whatever happens: every statement runs at most once, in order, none after a
// problem, and what the overview says is what happened.
func TestBatchesHoldTogether(t *testing.T) {
	random := rand.New(rand.NewPCG(8, 8)) //nolint:gosec // only picks events
	pool := strings.Fields("j k g g G enter enter esc esc ctrl+c ctrl+w j ctrl+w h ctrl+w l i p l h y c / n answer answer answer answer answer fail request")
	for range 800 {
		state := browsing()
		state.Profiles = batching().Profiles
		var text strings.Builder
		count := 2 + random.IntN(5)
		for i := range count {
			fmt.Fprintf(&text, "select %d;", i)
		}
		state, effects := play(state, []Event{QueryRequested{Text: text.String(), Selected: true, For: ToRun}})
		ran, stopped, typed := only[RunQuery](effects), false, []string{}
		truth := map[int]string{}
		for range 60 {
			key := pool[random.IntN(len(pool))]
			typed = append(typed, key)
			var event Event
			switch key {
			case "answer":
				if !state.Run.active() {
					continue
				}
				n := random.IntN(9)
				truth[state.Run.ID] = fmt.Sprint(n)
				event = gave(state.Run.ID, n)
				stopped = stopped || state.Run.Status == Cancelling
			case "fail":
				if !state.Run.active() || state.Run.Title != "" {
					continue
				}
				event, stopped = QueryFailed{ID: state.Run.ID, Problem: "no"}, true
			case "request":
				if !state.Run.active() {
					continue // that would be another batch
				}
				event = several
			default:
				event = keys(key)[0]
			}
			before := stopped
			state, effects = play(state, []Event{event})
			for _, query := range only[RunQuery](effects) {
				if !strings.Contains(query.Statement, "from") {
					if before || stopped {
						t.Fatalf("after %q: goes on with %q", typed, query.Statement)
					}
					ran = append(ran, query)
				}
			}
			if len(state.Batch.Runs) != count {
				t.Fatalf("after %q: %d of %d statements", typed, len(state.Batch.Runs), count)
			}
			for i, query := range ran {
				if query.Statement != fmt.Sprintf("select %d", i) {
					t.Fatalf("after %q: %d is %q", typed, i, query.Statement)
				}
			}
			for i, run := range state.Batch.Runs {
				if want, answered := truth[run.ID]; answered && fmt.Sprint(len(run.Result.Rows)) != want || (run.ID != 0) != (i < len(ran)) {
					t.Fatalf("after %q: statement %d is %+v", typed, i, run)
				}
			}
		}
	}
}

func TestBatchLeavesOldStatesAlone(t *testing.T) {
	state, _ := play(batching(), []Event{several, done(1)})
	before := fmt.Sprintf("%+v", state.Batch)
	_, _ = play(state, []Event{changed(2, 1), RowsCounted{Run: 1, Rows: 5}, gave(3, 1), done(4)})
	if after := fmt.Sprintf("%+v", state.Batch); after != before {
		t.Errorf("changed from\n%s\nto\n%s", before, after)
	}
}

// The longest batch there can be.
func BenchmarkBatch(b *testing.B) {
	state := batching()
	event := QueryRequested{Text: strings.Repeat("insert into a_table values (1, 'some text');\n", longestBatch), Selected: true, For: ToRun, Place: Place{Buffer: 1}}
	for b.Loop() {
		running, _ := play(state, []Event{event})
		for id := 1; id <= longestBatch; id++ {
			running, _ = Update(running, changed(id, 1))
		}
	}
}
