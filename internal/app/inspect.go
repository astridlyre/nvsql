package app

import (
	"slices"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/grid"
)

// Aspect is something to show about a table.
type Aspect string

const (
	Indexes    Aspect = "indexes"
	Definition Aspect = "definition"
)

// Question is the last one about a table. It tells late answers apart.
type Question struct {
	ID     int
	Node   Node
	Aspect Aspect
}

// Detail is what the results pane shows about a table, in place of the last
// result, which stays as it is.
type Detail struct {
	Open  bool
	Title string
	Run   Run
}

// Shown returns what is in the results pane.
func Shown(state State) Run { return *shown(&state) }

func shown(state *State) *Run {
	if state.Detail.Open {
		return &state.Detail.Run
	}
	return &state.Run
}

// inspect asks about the selected table.
func inspect(state State, aspect Aspect) (State, []Effect) {
	node := state.Selected
	node.Column = ""
	at := slices.IndexFunc(state.Schema.Tables, func(t db.Table) bool {
		return t.Namespace == node.Namespace && t.Name == node.Table
	})
	if node.Table == "" || at < 0 {
		return state, nil
	}
	if aspect == Definition && state.Editor.Status != EditorRunning {
		state.Notice = "Neovim is not running, so it can't show this."
		return state, nil
	}
	table := state.Schema.Tables[at]
	table.Columns = nil
	state.Asked = Question{ID: state.Asked.ID + 1, Node: node, Aspect: aspect}
	if aspect == Indexes {
		state = openDetail(state, table)
	}
	return state, []Effect{InspectTable{ID: state.Asked.ID, Connection: state.Connection.ID, Table: table, Aspect: aspect}}
}

// openDetail makes room for the answer. The focus stays, so that the next table
// is only a key away.
func openDetail(state State, table db.Table) State {
	state.Detail = Detail{Open: true, Title: table.Name + "  indexes", Run: Run{ID: state.Asked.ID, Status: Running}}
	state.ResultsHidden = false
	if _, visible := insideOf(state, Results); !visible {
		return focus(state, Results)
	}
	return state
}

// expectsDefinition says whether a definition may take the focus. If the user
// has moved on, their next keys are meant for something else.
func expectsDefinition(state State, id int) bool {
	at := state.Selected
	at.Column = ""
	return state.Asked.ID == id && state.Asked.Aspect == Definition && state.Asked.Node == at &&
		state.Focus == Sidebar && !state.Keys && state.Editor.Status == EditorRunning
}

func tableInspected(state State, event TableInspected) (State, []Effect) {
	switch {
	case expectsDefinition(state, event.ID):
		return focus(state, Query), []Effect{ShowDefinition{Name: state.Asked.Node.Table, Text: event.Text}}
	case state.Detail.Run.ID == event.ID:
		run := &state.Detail.Run // our own copy
		run.Status, run.Result, run.Widths = Succeeded, event.Result, grid.Widths(event.Result)
	}
	return state, nil
}

func inspectionFailed(state State, event InspectionFailed) State {
	switch {
	case expectsDefinition(state, event.ID):
		state.Notice = state.Asked.Node.Table + ": " + event.Problem
	case state.Detail.Run.ID == event.ID:
		state.Detail.Run.Status, state.Detail.Run.Problem = Failed, event.Problem
	}
	return state
}

// closeDetail goes back to the last result. Without one the pane has nothing
// left to show.
func closeDetail(state State) State {
	if !state.Detail.Open {
		return state
	}
	state.Detail.Open = false
	if state.Run.Status != NotRun {
		return state
	}
	if state.Focus == Results {
		state = focus(state, Sidebar)
	}
	return setHidden(state, Results, true)
}
