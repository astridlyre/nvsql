package app

import (
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/keymap"
)

// changing has a transaction open.
func changing() State {
	state, _ := play(browsing(), []Event{request, QueryFinished{ID: 1, Result: table(1, 1), Transaction: db.OpenTransaction}})
	return state
}

func leavers(effects []Effect) []Effect {
	var found []Effect
	for _, effect := range effects {
		switch effect.(type) {
		case Exit, CloseConnection, OpenConnection, SendKeys, StartEditor:
			found = append(found, effect)
		default:
		}
	}
	return found
}

func TestKnowsTheTransaction(t *testing.T) {
	base := changing()
	for name, tt := range map[string]struct {
		events []Event
		want   bool
	}{
		"at first":                       {nil, true},
		"after a commit":                 {[]Event{request, QueryFinished{ID: 2, Transaction: db.NoTransaction}}, false},
		"after a mistake":                {[]Event{request, QueryFailed{ID: 2, Transaction: db.OpenTransaction}}, true},
		"after a deadlock":               {[]Event{request, QueryFailed{ID: 2, Transaction: db.NoTransaction}}, false},
		"after a cancelled commit":       {[]Event{request, QueryFailed{ID: 2, Cancelled: true, Transaction: db.NoTransaction}}, false},
		"when nobody can tell":           {[]Event{request, QueryFinished{ID: 2}}, true},
		"while a query runs":             {[]Event{request}, true},
		"after a check":                  {[]Event{ConnectionChecked{ID: 1, Runs: 1, Transaction: db.NoTransaction}}, false},
		"after a check of another":       {[]Event{ConnectionChecked{ID: 9, Transaction: db.NoTransaction}}, true},
		"after a check that can't tell":  {[]Event{ConnectionChecked{ID: 1}}, true},
		"after losing the connection":    {[]Event{ConnectionChecked{ID: 1, Problem: "gone"}}, false},
		"after losing it during a query": {[]Event{request, QueryFailed{ID: 2, Problem: "gone", ConnectionLost: true}}, false},
	} {
		if state, _ := play(base, tt.events); InTransaction(state) != tt.want {
			t.Errorf("%s: %v", name, !tt.want)
		}
	}
	// A check while a query runs says nothing about what that query does.
	state, _ := play(browsing(), []Event{request, ConnectionChecked{ID: 1, Transaction: db.OpenTransaction}})
	if InTransaction(state) {
		t.Error("an answer from before the query was taken")
	}
	// Nor does one that comes after it, but was asked before.
	begun, _ := play(browsing(), []Event{request, QueryFinished{ID: 1, Transaction: db.OpenTransaction}, ConnectionChecked{ID: 1, Runs: 0, Transaction: db.NoTransaction}})
	if !InTransaction(begun) {
		t.Error("an outdated check was taken")
	}
	// Whoever loses the connection must hear what went with it.
	lost, _ := play(base, []Event{ConnectionChecked{ID: 1, Problem: "gone"}})
	if !strings.Contains(lost.Notice, "transaction") {
		t.Errorf("lost: %q", lost.Notice)
	}
	again := base
	again.Profiles[0].AutoReconnect = true
	again, _ = play(again, []Event{ConnectionChecked{ID: 1, Problem: "gone"}, ConnectionOpened{ID: 2}})
	if !strings.Contains(again.Notice, "transaction was lost") {
		t.Errorf("reconnected: %q", again.Notice)
	}
}

func TestQuittingATransaction(t *testing.T) {
	quit := []Effect{SendKeys{Keys: openCommandLine + "qa<CR>"}}
	if _, effects := play(browsing(), keys("ctrl+q")); !reflect.DeepEqual(leavers(effects), quit) {
		t.Errorf("without one: %#v", effects)
	}

	// Through our key: Neovim isn't touched before the answer.
	asked, effects := play(changing(), keys("ctrl+q"))
	if len(effects) > 0 || !Asking(asked) || asked.Confirmation.Leaving != Quitting || KeyContext(asked) != keymap.Abandoning {
		t.Fatalf("asks %+v, %#v", asked.Confirmation, effects)
	}
	for _, key := range []string{"n", "esc", "enter", "ctrl+q", "ctrl+c", "space", "Y"} {
		state, effects := play(asked, keys(key))
		if len(effects) > 0 || Asking(state) || !InTransaction(state) || !strings.Contains(state.Notice, "commit") || state.Focus != asked.Focus {
			t.Errorf("%s: %#v, %q", key, effects, state.Notice)
		}
	}
	going, effects := play(asked, keys("y"))
	if !reflect.DeepEqual(leavers(effects), quit) || Asking(going) {
		t.Fatalf("yes: %#v", effects)
	}
	if state, effects := play(going, []Event{EditorExited{}}); !reflect.DeepEqual(leavers(effects), []Effect{Exit{}}) || Asking(state) {
		t.Errorf("asked twice: %#v", effects)
	}
	// Neovim may refuse because of unsaved text. Then work goes on, and the
	// old answer isn't one for later changes.
	stayed, _ := play(going, []Event{request, QueryFinished{ID: 2, Transaction: db.OpenTransaction}})
	if state, _ := play(stayed, []Event{EditorExited{}}); !Asking(state) {
		t.Error("an old answer lost new changes")
	}

	// Through :q, Neovim has gone already.
	exited, effects := play(changing(), []Event{EditorExited{}})
	if len(leavers(effects)) > 0 || !Asking(exited) {
		t.Fatalf("after :q: %#v", effects)
	}
	if _, effects := play(exited, keys("y")); !reflect.DeepEqual(leavers(effects), []Effect{Exit{}}) {
		t.Errorf("after :q, yes: %#v", effects)
	}
	back, effects := play(exited, keys("n"))
	if got := leavers(effects); len(got) != 1 || reflect.TypeOf(got[0]) != reflect.TypeOf(StartEditor{}) || back.Editor.Status != EditorRunning || Asking(back) {
		t.Errorf("after :q, no: %#v", effects)
	}
	if _, effects := play(back, []Event{EditorExited{}}); len(leavers(effects)) > 0 {
		t.Errorf("the second time: %#v", effects)
	}

	// A crash is no wish to quit, and without Neovim there's still a question.
	crashed, _ := play(changing(), []Event{EditorExited{Problem: "crash"}})
	if Asking(crashed) {
		t.Error("asks after a crash")
	}
	if crashed, effects = play(crashed, keys("ctrl+q")); len(leavers(effects)) > 0 || !Asking(crashed) {
		t.Errorf("without Neovim: %#v", effects)
	}
	if _, effects = play(crashed, keys("y")); !reflect.DeepEqual(leavers(effects), []Effect{Exit{}}) {
		t.Errorf("without Neovim, yes: %#v", effects)
	}
}

func TestSwitchingInATransaction(t *testing.T) {
	asked, effects := play(changing(), keys("- j enter"))
	if len(leavers(effects)) > 0 || asked.Connection.ID != 1 || asked.Confirmation.Leaving != Switching {
		t.Fatalf("asks %+v, %#v", asked.Confirmation, effects)
	}
	if state, effects := play(asked, keys("n")); len(leavers(effects)) > 0 || !InTransaction(state) || state.Connection.ID != 1 {
		t.Errorf("no: %#v", effects)
	}
	state, effects := play(asked, keys("y"))
	if got := leavers(effects); len(got) != 2 || got[0] != (CloseConnection{ID: 1}) || state.Connection.ID != 2 || InTransaction(state) || Asking(state) {
		t.Errorf("yes: %#v, %+v", effects, state.Connection)
	}
	if state, effects := play(changing(), keys("- enter")); Asking(state) || len(leavers(effects)) > 0 {
		t.Error("asks about the same connection")
	}
	// The connection may go while the question is there.
	gone, _ := play(asked, []Event{ConnectionChecked{ID: 1, Problem: "gone"}})
	if state, _ := play(gone, keys("y")); state.Connection.ID != 2 || state.Connection.Profile != 1 || Asking(state) {
		t.Errorf("gone meanwhile: %+v", state.Connection)
	}
}

// Whatever the user does, a transaction ends only by a y right after the
// question, by the database, or by a lost connection.
func TestNoTransactionIsLostQuietly(t *testing.T) {
	random := rand.New(rand.NewPCG(7, 7)) //nolint:gosec // only picks keys
	pool := strings.Fields("j k l h G enter enter ctrl+q ctrl+q n esc y p i / : ctrl+w exit exit answer request check")
	for range 1000 {
		state, typed := changing(), []string{}
		for range 40 {
			key := pool[random.IntN(len(pool))]
			typed = append(typed, key)
			var events []Event
			switch key {
			case "exit":
				if state.Editor.Status != EditorRunning {
					continue
				}
				events = []Event{EditorExited{}}
			case "answer":
				events = []Event{QueryFinished{ID: state.Run.ID, Transaction: db.OpenTransaction}}
			case "request":
				events = []Event{request}
			case "check":
				events = []Event{ConnectionChecked{ID: state.Connection.ID, Runs: state.Runs, Transaction: db.OpenTransaction}}
			default:
				events = keys(key)
			}
			agreed := state.Confirmation.Leaving != "" && key == "y" || state.Connection.Released
			before, was := InTransaction(state), state.Connection.ID
			next, effects := play(state, events)
			for _, effect := range effects {
				if _, exit := effect.(Exit); (exit || next.Connection.ID != was) && before && !agreed {
					t.Fatalf("after %q: %#v", typed, effect)
				}
			}
			if state = next; next.Connection.ID != was {
				break
			}
		}
	}
}

// failing has a transaction that is good for nothing any more.
func failing() State {
	state, _ := play(changing(), []Event{request, QueryFailed{ID: 2, Problem: "no such table", Transaction: db.FailedTransaction}})
	return state
}

func TestAFailedTransaction(t *testing.T) {
	state := failing()
	if !InTransaction(state) || !TransactionFailed(state) || TransactionFailed(changing()) {
		t.Errorf("the transaction is %q", state.Connection.Transaction)
	}
	// A savepoint can still save it, so leaving asks.
	asked, effects := play(state, keys("ctrl+q"))
	if len(leavers(effects)) > 0 || asked.Confirmation.Leaving != Quitting {
		t.Errorf("asks %+v", asked.Confirmation)
	}
	if stayed, _ := play(asked, keys("n")); strings.Contains(stayed.Notice, "commit") || !strings.Contains(stayed.Notice, "rollback") {
		t.Errorf("n says %q", stayed.Notice)
	}
	for told, failed := range map[db.Transaction]bool{db.OpenTransaction: false, db.NoTransaction: false, db.UnknownTransaction: true} {
		if after, _ := play(state, []Event{request, QueryFinished{ID: 3, Transaction: told}}); TransactionFailed(after) != failed {
			t.Errorf("after %q: failed %v", told, !failed)
		}
	}
	if lost, _ := play(state, []Event{ConnectionChecked{ID: 1, Problem: "gone"}}); TransactionFailed(lost) {
		t.Error("failed without a connection")
	}
}

// Whoever only wanted to stop a query has to hear what else that did.
func TestCancellingSaysWhatItCost(t *testing.T) {
	for name, tt := range map[string]struct {
		before      State
		transaction db.Transaction
		want        bool
	}{
		"it failed": {changing(), db.FailedTransaction, true}, "it goes on": {changing(), db.OpenTransaction, false},
		"none": {browsing(), db.NoTransaction, false}, "failed before": {failing(), db.FailedTransaction, false},
	} {
		running, _ := play(tt.before, []Event{request})
		state, _ := play(running, []Event{QueryFailed{ID: running.Run.ID, Cancelled: true, Transaction: tt.transaction}})
		if strings.Contains(state.Notice, "transaction") != tt.want {
			t.Errorf("%s: %q", name, state.Notice)
		}
	}
}

// Some databases roll back everything because of one statement.
func TestATransactionThatIsUndone(t *testing.T) {
	running, _ := play(changing(), []Event{request})
	for name, failure := range map[string]QueryFailed{"stopped": {Cancelled: true}, "failed": {Problem: "deadlock"}} {
		failure.ID, failure.Transaction = running.Run.ID, db.NoTransaction
		if state, _ := play(running, []Event{failure}); state.Notice != "" {
			t.Errorf("%s, but nothing is undone: %q", name, state.Notice)
		}
		failure.Undone = true
		if state, _ := play(running, []Event{failure}); !strings.Contains(state.Notice, "whole transaction") || !strings.Contains(state.Notice, "undid") {
			t.Errorf("%s: %q", name, state.Notice)
		}
		alone, _ := play(browsing(), []Event{request})
		failure.ID = alone.Run.ID
		if state, _ := play(alone, []Event{failure}); state.Notice != "" {
			t.Errorf("%s, without a transaction: %q", name, state.Notice)
		}
		several, _ := play(changing(), []Event{QueryRequested{Text: "select 1; select 2", Selected: true, For: ToRun}})
		failure.ID = several.Run.ID
		if state, _ := play(several, []Event{failure}); !strings.Contains(state.Notice, "whole transaction") {
			t.Errorf("%s, of several: %q", name, state.Notice)
		}
	}
}

// Only what nvsql writes by itself is guarded. A guard around the user's own would hide
// what the database does.
func TestWhatIsGuarded(t *testing.T) {
	state, looking := play(lookable(), keys("j p"))
	if got := queries(looking); len(got) != 1 || !got[0].Guarded {
		t.Errorf("a look: %+v", got)
	}
	_, own := play(state, []Event{QueryFinished{ID: 1}, request})
	if got := queries(own); len(got) != 1 || got[0].Guarded {
		t.Errorf("the user's own: %+v", got)
	}
	_, all := play(batching(), []Event{several, done(1)})
	for _, query := range queries(all) {
		if query.Guarded {
			t.Errorf("one of several: %+v", query)
		}
	}
}
