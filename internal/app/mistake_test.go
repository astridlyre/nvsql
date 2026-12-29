package app

import (
	"reflect"
	"slices"
	"testing"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/sqltext"
)

func marks(effects []Effect) []Effect {
	return slices.DeleteFunc(slices.Clone(effects), func(e Effect) bool { _, ok := e.(MarkMistake); return !ok })
}

func TestMistakesAreMarked(t *testing.T) {
	syntax := planner().Profiles[0].Syntax
	syntax.Measured, syntax.Keywords = []string{"select"}, []string{"DELETE"}
	start := func(change func(*State)) State {
		state := connected()
		state.Profiles[0].Syntax = syntax
		if change != nil {
			change(&state)
		}
		return state
	}
	text := "select 1; select nme;"
	ask := func(purpose Purpose) QueryRequested {
		return QueryRequested{Text: text, Cursor: 12, For: purpose, Place: Place{Buffer: 3, At: 0}}
	}
	unknown := sqltext.Mistake{Message: "Unknown column\n'nme'\x1b[31m", Name: "nme"}
	marked := MarkMistake{Place: Place{Buffer: 3, At: 10}, Statement: "select nme", Start: 7, End: 10, Message: "Unknown column␊'nme'␛[31m"}
	failed := QueryFailed{ID: 1, Problem: "Error 1054", Mistake: unknown}
	dropped := start(func(s *State) { s.Connection.Status = Dropped })

	with := func(change func(*MarkMistake)) []Effect {
		m := marked
		change(&m)
		return []Effect{m}
	}
	for _, tt := range []struct {
		name   string
		start  State
		events []Event
		want   []Effect
	}{
		{"running", start(nil), []Event{ask(ToRun), failed}, []Effect{marked}},
		{"explaining", start(nil), []Event{ask(ToExplain), ExplainFailed{ID: 1, Mistake: unknown}}, []Effect{marked}},
		{"measuring", start(nil), []Event{ask(ToMeasure), ExplainFailed{ID: 1, Mistake: unknown}}, []Effect{marked}},
		{"after a yes", start(func(s *State) { s.PromptForMutations = true }), []Event{
			QueryRequested{Text: "delete nme", For: ToRun, Place: Place{Buffer: 3, At: 0}}, KeyPressed{Key: "y"}, failed,
		}, with(func(m *MarkMistake) { m.Place.At, m.Statement = 0, "delete nme" })},
		{"after connecting again", dropped, []Event{ask(ToRun), ConnectionOpened{ID: 2}, failed}, []Effect{marked}},
		{"a plan after connecting again", dropped, []Event{ask(ToExplain), ConnectionOpened{ID: 2}, ExplainFailed{ID: 1, Mistake: unknown}}, []Effect{marked}},
		{"a selection", start(nil), []Event{
			QueryRequested{Text: " \n select nme ", Selected: true, For: ToRun, Place: Place{Buffer: 3, At: 40}}, failed,
		}, with(func(m *MarkMistake) { m.Place.At = 43 })},
		{"only the line is known", start(nil), []Event{ask(ToRun), QueryFailed{ID: 1, Problem: "Duplicate\tentry"}},
			with(func(m *MarkMistake) { m.Start, m.End, m.Message = 0, 0, "Duplicate␉entry" })},

		{"nobody knows where it was", start(nil), []Event{QueryRequested{Text: "select nme", Selected: true, For: ToRun}, failed}, nil},
		{"an old answer", start(nil), []Event{ask(ToRun), QueryFailed{ID: 9, Mistake: unknown}}, nil},
		{"cancelled", start(nil), []Event{ask(ToRun), QueryFailed{ID: 1, Problem: "x", Cancelled: true}}, nil},
		{"a cancelled plan", start(nil), []Event{ask(ToExplain), ExplainFailed{ID: 1, Problem: "x", Cancelled: true}}, nil},
		{"not the statement's fault", start(nil), []Event{ask(ToRun), QueryFailed{ID: 1, Problem: "gone", ConnectionLost: true}}, nil},
		{"it worked", start(nil), []Event{ask(ToRun), QueryFinished{ID: 1, Result: db.Result{}}}, nil},
	} {
		if _, effects := play(tt.start, tt.events); !reflect.DeepEqual(marks(effects), tt.want) && len(marks(effects))+len(tt.want) > 0 {
			t.Errorf("%s:\ngot  %+v\nwant %+v", tt.name, marks(effects), tt.want)
		}
	}
}
