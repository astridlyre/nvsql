package app

import (
	"strings"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/grid"
)

// Aspect is something to show about a table.
type Aspect string

const (
	Indexes    Aspect = "indexes"
	Definition Aspect = "definition"
	Rows       Aspect = "rows"
)

// Question is the last one about a table. It tells late answers apart.
type Question struct {
	ID       int
	Node     Node
	Aspect   Aspect
	Answered bool
}

// Detail is what the results pane shows about a table or a statement, in place
// of the last result, which stays as it is.
type Detail struct {
	Open  bool
	Title string
	From  Pane // where the user asked for it
	Hid   bool // the results were out of sight before
	Run   Run

	List    List         // what it lists, if it isn't about a table or a statement
	Entries []Entry      // of the history, one for each row
	Queries []SavedQuery // the same for those
}

// Shown returns what is in the results pane.
func Shown(state State) Run { return *shown(&state) }

func shown(state *State) *Run {
	if state.Detail.Open {
		return &state.Detail.Run
	}
	if state.Batch.Shown {
		return &state.Batch.View
	}
	return &state.Run
}

// inspect asks about the selected table, procedure and so on.
func inspect(state State, aspect Aspect) (State, []Effect) {
	node := state.Selected
	node.Column = ""
	if node.Name == "" {
		return state, nil
	}
	if aspect == Definition && state.Editor.Status != EditorRunning {
		state.Notice = "Neovim is not running, so it can't show this."
		return state, nil
	}
	if again, effects, ok := reopenFor(state, Next{Aspect: aspect, Node: state.Selected}); ok {
		return again, effects
	}
	object := db.Object{Namespace: node.Namespace, Kind: groupOf(node).kind, Name: node.Name}
	if aspect == Rows {
		return lookInto(state, object)
	}
	state.Asked = Question{ID: state.Asked.ID + 1, Node: node, Aspect: aspect}
	effects := []Effect{Inspect{ID: state.Asked.ID, Connection: state.Connection.ID, Object: object, Aspect: aspect}}
	if aspect == Indexes {
		planning, stop := stopPlanning(state)
		state, effects = openDetail(planning, object), append(effects, stop...)
	}
	return state, effects
}

// openDetail makes room for the answer.
func openDetail(state State, object db.Object) State {
	state.Detail = Detail{Open: true, Title: object.Name + "  indexes", From: Sidebar, Run: Run{ID: state.Asked.ID, Status: Running}}
	return showResults(state)
}

// expectsDefinition says whether a definition may take the focus. If the user
// has moved on, their next keys are meant for something else.
func expectsDefinition(state State, id int) bool {
	at := state.Selected
	at.Column = ""
	return state.Asked.ID == id && !state.Asked.Answered && state.Asked.Aspect == Definition && state.Asked.Node == at &&
		state.Focus == Sidebar && !state.Keys && !state.Search.Open && state.Editor.Status == EditorRunning
}

func answered(state State, id int) State {
	if state.Asked.ID == id {
		state.Asked.Answered = true
	}
	return state
}

func inspected(state State, event Inspected) (State, []Effect) {
	expected := expectsDefinition(state, event.ID)
	state = answered(state, event.ID)
	switch {
	case expected:
		return focus(state, Query), []Effect{ShowDefinition{Name: state.Asked.Node.Name, Text: strings.ReplaceAll(event.Text, "\r\n", "\n")}}
	case state.Detail.Run.ID == event.ID:
		run := &state.Detail.Run // our own copy
		run.Status, run.Result, run.Widths = Succeeded, event.Result, grid.Widths(event.Result)
	}
	return state, nil
}

func inspectionFailed(state State, event InspectionFailed) State {
	expected := expectsDefinition(state, event.ID)
	state = answered(state, event.ID)
	switch {
	case expected:
		state.Notice = state.Asked.Node.Name + ": " + event.Problem
	case state.Detail.Run.ID == event.ID:
		state.Detail.Run.Status, state.Detail.Run.Problem = Failed, event.Problem
	}
	return state
}

// closeDetail goes back to what was in the results pane before.
func closeDetail(state State) (State, []Effect) {
	switch {
	case !state.Detail.Open && state.Run.Title != "":
		return endLook(state)
	case !state.Detail.Open && inBatch(state) && !state.Batch.Shown:
		return closeStatement(state), nil
	case !state.Detail.Open:
		return state, nil
	case state.Detail.List != "":
		return closeList(state), nil
	}
	state, effects := stopPlanning(state)
	state.Detail.Open = false
	if state.Run.Status != NotRun {
		return state, effects
	}
	return hideResults(state, state.Detail.From), effects
}
