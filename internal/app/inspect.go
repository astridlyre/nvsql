package app

import (
	"strings"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/grid"
)

// Aspect is something to show about a table.
type Aspect string

const (
	About      Aspect = "about"
	Definition Aspect = "definition"
	Rows       Aspect = "rows"
)

// Question is the last one about a table. It tells late answers apart.
type Question struct {
	ID       int
	Node     Node // the line of the sidebar it belongs to
	Object   db.Object
	From     Pane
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
	Links []db.Object // what each row leads to, if anything
	Last  *step       // where a link was followed to get here; never changed

	List    List         // what it lists, if it isn't about a table or a statement
	Entries []Entry      // of the history, one for each row
	Queries []SavedQuery // the same for those
	Rows    [][]db.Value // of all, though the filter may leave out some
	Places  []int        // of the rows that show, among all; nil if nothing is left out
	Filter  Filter
}

// Shown returns what is in the results pane.
func Shown(state State) Run { return *shown(&state) }

// Passing says whether q closes what is in a pane, and leads back to what was
// there before.
func Passing(state State, pane Pane) bool {
	switch pane {
	case Results:
		return InRecord(state) || state.Detail.Open || !state.Batch.Shown && (state.Run.Title != "" || inBatch(state))
	case Query:
		return state.Editor.Reading
	case Sidebar:
	}
	return false
}

func shown(state *State) *Run {
	if state.Detail.Open {
		return &state.Detail.Run
	}
	if state.Batch.Shown {
		return &state.Batch.View
	}
	return &state.Run
}

// inspect asks about the selected table, procedure and so on. With enter, the
// focus goes to the pane with the answer.
func inspect(state State, aspect Aspect, enter bool) (State, []Effect) {
	node := state.Selected
	node.Column = ""
	if node.Name == "" {
		return state, nil
	}
	object := db.Object{Namespace: node.Namespace, Kind: groupOf(node).kind, Name: node.Name}
	if enter && showsAbout(state, object) {
		return focus(state, Results), nil
	}
	asked := state.Asked.ID
	state, effects := lookUp(state, Question{Node: node, Object: object, Aspect: aspect, From: Sidebar}, Next{Aspect: aspect, Node: state.Selected, Enter: enter})
	if enter && state.Asked.ID != asked && state.Focus != Results { // or it has to connect first
		state = focus(state, Results)
	}
	return state, effects
}

// showsAbout says whether the results pane tells about a table, or is about to.
func showsAbout(state State, table db.Object) bool {
	// Whatever else opens there asks something else, or resets the question.
	return state.Detail.Open && state.Detail.Run.Status != Failed &&
		state.Asked.Aspect == About && state.Asked.Object == table
}

// lookUp asks a question, connecting again first if need be. next is what to do
// after that.
func lookUp(state State, question Question, next Next) (State, []Effect) {
	if question.Aspect == Definition && state.Editor.Status != EditorRunning {
		state.Notice = "Neovim is not running, so it can't show this."
		return state, nil
	}
	if again, effects, ok := reopenFor(state, next); ok {
		return again, effects
	}
	if question.Aspect == Rows {
		return lookInto(state, question.Object)
	}
	question.ID = state.Asked.ID + 1
	state.Asked = question
	effects := []Effect{Inspect{ID: question.ID, Connection: state.Connection.ID, Object: question.Object, Aspect: question.Aspect}}
	if question.Aspect == About {
		planning, stop := stopPlanning(state)
		state, effects = openDetail(planning, question.Object), append(effects, stop...)
	}
	return state, effects
}

// openDetail makes room for the answer.
func openDetail(state State, object db.Object) State {
	state.Detail = Detail{Open: true, Title: object.Name + "  about", From: Sidebar, Run: Run{ID: state.Asked.ID, Status: Running}}
	return showResults(state)
}

// expectsDefinition says whether a definition may take the focus. If the user
// has moved on, their next keys are meant for something else.
func expectsDefinition(state State, id int) bool {
	asked := state.Asked
	if asked.ID != id || asked.Answered || asked.Aspect != Definition || state.Focus != asked.From ||
		state.Keys || state.Search.Open || state.Editor.Status != EditorRunning {
		return false
	}
	if asked.From == Results {
		return linked(state) == asked.Object
	}
	at := state.Selected
	at.Column = ""
	return asked.Node == at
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
		state.Reader = state.Asked.From
		return focus(state, Query), []Effect{ShowDefinition{Name: state.Asked.Object.Name, Text: strings.ReplaceAll(event.Text, "\r\n", "\n")}}
	case state.Detail.Run.ID == event.ID:
		run := &state.Detail.Run                                  // our own copy
		run.Status, run.HideNull, run.Column = Succeeded, true, 1 // on the name
		run.Result, state.Detail.Links = aboutTable(event.About, state.Asked.Object.Namespace)
		run.Widths = grid.Widths(run.Result)
	}
	return state, nil
}

func inspectionFailed(state State, event InspectionFailed) State {
	expected := expectsDefinition(state, event.ID)
	state = answered(state, event.ID)
	switch {
	case expected:
		state.Notice = state.Asked.Object.Name + ": " + event.Problem
	case state.Detail.Run.ID == event.ID:
		state.Detail.Run.Status, state.Detail.Run.Problem = Failed, event.Problem
	}
	return state
}

// step is a place that the user has left by following a link.
type step struct {
	Detail   Detail
	Asked    Question
	Selected Node
}

// retrace goes back to where the last link was followed. The questions go on counting,
// so that a late answer isn't taken for one to the next.
func retrace(state State) State {
	last, id := *state.Detail.Last, state.Asked.ID
	state.Detail, state.Asked = last.Detail, last.Asked
	state.Asked.ID, state.Asked.Answered = id, true
	return reveal(state, last.Selected)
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
	case state.Detail.Last != nil:
		return retrace(state), nil
	}
	state, effects := stopPlanning(state)
	state.Detail.Open = false
	if state.Run.Status != NotRun {
		if state.Focus == Results && state.Detail.From == Sidebar { // it was opened from there
			state = focus(state, Sidebar)
		}
		return state, effects
	}
	return hideResults(state, state.Detail.From), effects
}
