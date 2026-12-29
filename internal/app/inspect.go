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

// inspect asks about the selected table and makes room for the answer. The
// focus stays, so that the next table is only a key away.
func inspect(state State, aspect Aspect) (State, []Effect) {
	node := state.Selected
	at := slices.IndexFunc(state.Schema.Tables, func(t db.Table) bool {
		return t.Namespace == node.Namespace && t.Name == node.Table
	})
	if node.Table == "" || at < 0 {
		return state, nil
	}
	table := state.Schema.Tables[at]
	table.Columns = nil
	id := state.Detail.Run.ID + 1
	state.Detail = Detail{Open: true, Title: table.Name + "  " + aspectTitle(aspect, table), Run: Run{ID: id, Status: Running}}
	state.ResultsHidden = false
	if _, visible := insideOf(state, Results); !visible {
		state = focus(state, Results)
	}
	return state, []Effect{InspectTable{ID: id, Connection: state.Connection.ID, Table: table, Aspect: aspect}}
}

func aspectTitle(aspect Aspect, table db.Table) string {
	switch {
	case aspect == Indexes:
		return "indexes"
	case table.View:
		return "create view"
	}
	return "create table"
}

func (d Detail) awaits(id int) bool { return d.Run.ID == id && d.Run.Status == Running }

func tableInspected(state State, event TableInspected) State {
	if state.Detail.awaits(event.ID) {
		run := &state.Detail.Run // our own copy
		run.Status, run.Result, run.Text, run.Widths = Succeeded, event.Result, event.Text, grid.Widths(event.Result)
	}
	return state
}

func inspectionFailed(state State, event InspectionFailed) State {
	if state.Detail.awaits(event.ID) {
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

// TextLines breaks the text in the results pane into lines that fit. They line
// up with the cells of a table.
func TextLines(run Run, width int) []string { return grid.Lines(run.Text, width-2*grid.Pad) }

// extent returns how many rows a run has to move through, and how many lines
// above them stay in place.
func (r Run) extent(width int) (rows, fixed int) {
	if r.Text != "" {
		return len(TextLines(r, width)), 0
	}
	return len(r.Result.Rows), HeaderHeight
}
