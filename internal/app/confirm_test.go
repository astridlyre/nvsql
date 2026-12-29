package app

import (
	"reflect"
	"strings"
	"testing"

	"flat9.dev/nvsql/internal/keymap"
	"flat9.dev/nvsql/internal/sqltext"
)

// careful is connected, and asks before anything but a select.
func careful() State {
	state := connected()
	state.PromptForMutations = true
	state.Profiles[0].Syntax = sqltext.Syntax{Reading: map[string][]string{"select": nil}}
	return state
}

var remove = QueryRequested{Text: "delete\nfrom users", Selected: true, For: ToRun}

func TestAskingFirst(t *testing.T) {
	run := []Effect{RunQuery{ID: 1, Connection: 1, Statement: "delete\nfrom users", Limit: queryLimit}}
	play := func(state State, events ...Event) (State, []Effect) {
		state, effects := play(state, events)
		return state, slicesWithout[ResizeEditor](effects)
	}

	asked, effects := play(careful(), remove)
	if effects != nil || !Asking(asked) || asked.Run.Status != NotRun || KeyContext(asked) != keymap.Confirming {
		t.Fatalf("before the answer: %#v, asking %v", effects, Asking(asked))
	}
	if asked.Confirmation.Summary != "delete from users" || asked.ResultsHidden != true {
		t.Errorf("asked %+v", asked.Confirmation)
	}
	state, effects := play(asked, keys("y")...)
	if !reflect.DeepEqual(effects, run) || Asking(state) || state.Run.Status != Running {
		t.Errorf("yes: %#v", effects)
	}
	if _, effects = play(state, keys("y")...); !reflect.DeepEqual(effects, []Effect{SendKeys{Keys: "y"}}) {
		t.Errorf("yes twice: %#v", effects)
	}

	// Enter most of all: it is what asked, and is easily pressed twice.
	for _, key := range []string{"n", "esc", "enter", "ctrl+c", "ctrl+w", "ctrl+q", "Y", "x", "space", ":"} {
		state, effects := play(asked, keys(key)...)
		if effects != nil || Asking(state) || state.PendingKeys != "" || state.Notice == "" || state.Focus != Query {
			t.Errorf("%s: %#v, asking %v, notice %q", key, effects, Asking(state), state.Notice)
		}
		if _, effects = play(state, keys("y")...); !reflect.DeepEqual(effects, []Effect{SendKeys{Keys: "y"}}) {
			t.Errorf("%s, then y: %#v", key, effects)
		}
	}
	if state, effects := play(asked, Pasted{Text: "y"}); effects != nil || !Asking(state) {
		t.Errorf("a paste: %#v", effects)
	}
}

func TestNotAsking(t *testing.T) {
	if state, _ := play(careful(), []Event{QueryRequested{Text: "select 1", Selected: true, For: ToRun}}); Asking(state) || state.Run.Status != Running {
		t.Error("asks before a select")
	}
	bold := careful()
	bold.PromptForMutations = false
	if state, _ := play(bold, []Event{remove}); Asking(state) || state.Run.Status != Running {
		t.Error("asks although it was told not to")
	}
	// What can't run anyway is not worth a question.
	busy, _ := play(careful(), []Event{QueryRequested{Text: "select 1", Selected: true, For: ToRun}, remove})
	if Asking(busy) || !strings.Contains(busy.Notice, "still running") {
		t.Errorf("busy: notice %q", busy.Notice)
	}
}

// Things go on while the question is there.
func TestAskingWhileThingsHappen(t *testing.T) {
	asked, _ := play(careful(), []Event{remove})
	other, _ := play(asked, []Event{QueryRequested{Text: "drop table users", Selected: true, For: ToRun}})
	if other.Confirmation != asked.Confirmation {
		t.Errorf("another statement slipped under the answer: %+v", other.Confirmation)
	}
	if other, _ = play(asked, []Event{QueryRequested{Text: "select 1", Selected: true, For: ToRun}}); other.Run.Status != NotRun || !Asking(other) {
		t.Errorf("a query overtook the question")
	}

	pending, _ := play(careful(), append(keys("ctrl+w"), remove))
	if state, effects := play(pending, keys("h")); Asking(state) || state.Focus != Query || state.PendingKeys != "" || effects != nil {
		t.Errorf("half a sequence went on: focus %s, %#v", state.Focus, effects)
	}

	lost := asked
	lost.Connection.Status = ConnectionFailed
	if state, effects := play(lost, keys("y")); effects != nil || !strings.Contains(state.Notice, "Not connected") {
		t.Errorf("without a connection: %#v, notice %q", effects, state.Notice)
	}
	moved := asked
	moved.Connection.ID = 2
	if state, effects := play(moved, keys("y")); effects != nil || state.Notice == "" {
		t.Errorf("on another database: %#v, notice %q", effects, state.Notice)
	}
}
