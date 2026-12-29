package app

import (
	"strings"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/grid"
	"flat9.dev/nvsql/internal/keymap"
)

// Search finds text in the sidebar or the results. The selection moves while the
// user types, and goes back if they give up.
type Search struct {
	Open    bool   // the prompt is there, and gets every key
	Up      bool   // it looks backwards, as ? does
	Input   Line   // what is typed in it
	Missing bool   // it isn't there
	Pattern string // the last one, for n and N
	WentUp  bool   // the last one looked backwards, so n does too
	Lit     bool   // its matches are marked, until the next key
	Pane    Pane   // where we search
	From    Origin
}

// Origin is where a search began.
type Origin struct {
	Selected    Node
	Opened      map[Node]bool
	Run         int // whose row and column these are
	Row, Column int
	Line, Width int // of a whole row; a line is only the same in the same width
}

// Marked returns the text to mark in a pane, or "".
func Marked(state State, pane Pane) string {
	switch s := state.Search; {
	case s.Pane != pane:
	case s.Open && !s.Missing:
		return s.Input.Text
	case !s.Open && s.Lit:
		return s.Pattern
	}
	return ""
}

func openSearch(state State, up bool) State {
	run := Shown(state)
	if state.Focus == Results && (run.Status != Succeeded || len(run.Result.Rows) == 0) {
		state.Notice = "There is nothing here to search."
		return state
	}
	state.Search = Search{Open: true, Up: up, Pattern: state.Search.Pattern, WentUp: state.Search.WentUp, Pane: state.Focus, From: Origin{
		Selected: state.Selected, Opened: state.Opened, Run: run.ID, Row: run.Row, Column: run.Column, Line: state.Record.Line, Width: state.Record.Width,
	}}
	return state
}

// back returns to where the search began.
func back(state State) State {
	from := state.Search.From
	if state.Search.Pane == Sidebar {
		state.Selected, state.Opened = from.Selected, from.Opened
		return state
	}
	if run := shown(&state); run.ID == from.Run { // our own copy
		run.Row = clamp(from.Row, len(run.Result.Rows)-1)
		run.Column = clamp(from.Column, len(run.Result.Columns)-1)
		if state.Record.Width == from.Width {
			state.Record.Line = clamp(from.Line, len(state.Record.Lines)-1)
		} else {
			state.Record.Lines = nil // fitRecord makes them, and goes to the column
		}
	}
	return state
}

func pressSearch(state State, event KeyPressed) (State, []Effect) {
	action := keymap.Resolve(Bindings(state), keymap.Searching, "", event.Key).Action
	edit := edits[action]
	switch {
	case action == "":
		return typeSearch(state, event.Text), nil
	case action == keymap.EraseLetter && state.Search.Input.Text == "": // as in Vim
		return cancelSearch(state), nil
	case action == keymap.EraseWord:
		edit = Line.eraseWord
	case edit == nil:
		return act(state, action)
	}
	return look(state, edit(state.Search.Input)), nil
}

func typeSearch(state State, text string) State {
	return look(state, state.Search.Input.insert(text))
}

// look goes to the first match after where the search began.
func look(state State, input Line) State {
	changed := input.Text != state.Search.Input.Text
	state.Search.Input = input
	if !changed {
		return state
	}
	state, found := jump(back(state), input.Text, direction(state.Search.Up))
	state.Search.Missing = !found && input.Text != ""
	return state
}

func acceptSearch(state State) State {
	search := state.Search
	state.Search.Open, state.Search.From = false, Origin{}
	if search.Input.Text == "" { // the last one again
		if search.Pattern == "" {
			return state
		}
		state.Search.WentUp = search.Up
		return searchAgain(state, 1)
	}
	state.Search.Pattern, state.Search.WentUp, state.Search.Lit = search.Input.Text, search.Up, !search.Missing
	if search.Missing {
		state.Notice = notFound(search.Input.Text)
	}
	return state
}

func cancelSearch(state State) State {
	state = back(state)
	state.Search = Search{Pattern: state.Search.Pattern, WentUp: state.Search.WentUp}
	return state
}

func direction(up bool) int {
	if up {
		return -1
	}
	return 1
}

// searchAgain looks for the last pattern, the same way as then, or the other way
// if step is negative.
func searchAgain(state State, step int) State {
	pattern := state.Search.Pattern
	if pattern == "" {
		state.Notice = "Nothing to look for yet. " + keymap.First(Bindings(state), keymap.OpenSearch) + " starts a search."
		return state
	}
	state, found := jump(state, pattern, step*direction(state.Search.WentUp))
	state.Search.Pane, state.Search.Lit = state.Focus, found
	if !found {
		state.Notice = notFound(pattern)
	}
	return state
}

func notFound(pattern string) string { return "Not found: " + pattern }

// places are what a search goes through, one after the other.
type places struct {
	count, at int
	matches   func(place int, pattern string) bool
	reach     func(state State, place int) State
}

// jump goes to the next match in a direction, around the end if need be. The
// last place it tries is the current one.
func jump(state State, pattern string, step int) (State, bool) {
	if pattern == "" {
		return state, false
	}
	p := searched(state)
	for i := 1; i <= p.count; i++ {
		place := ((p.at+i*step)%p.count + p.count) % p.count
		if p.matches(place, pattern) {
			return p.reach(state, place), true
		}
	}
	return state, false
}

func searched(state State) places {
	switch {
	case state.Focus == Sidebar:
		return sidebarPlaces(state)
	case state.Focus == Results && InRecord(state):
		return recordPlaces(state)
	case state.Focus == Results:
		return cellPlaces(Shown(state))
	}
	return places{}
}

func contains(text, pattern string) bool {
	at, _ := grid.Find(text, pattern)
	return at >= 0
}

// sidebarPlaces are the names in the tree, also those in what is closed. The
// columns of a closed table are left out: there are too many alike.
func sidebarPlaces(state State) places {
	rows := tree(state, func(node Node) bool { return node.Name == "" || isOpen(state, node) })
	return places{
		count: len(rows), at: max(SelectedRow(state, rows), 0),
		matches: func(i int, pattern string) bool {
			heading := rows[i].Node.Group != "" && rows[i].Node.Name == ""
			return !heading && contains(rows[i].Label, pattern)
		},
		reach: func(state State, i int) State { return reveal(state, rows[i].Node) },
	}
}

// reveal selects a node, and opens what it is in.
func reveal(state State, node Node) State {
	state.Selected = node
	for above := parent(node, state.Schema); above != node; node, above = above, parent(above, state.Schema) {
		if !isOpen(state, above) {
			state = setOpen(state, above, true)
		}
	}
	return state
}

func cellPlaces(run Run) places {
	columns := len(run.Result.Columns)
	return places{
		count: len(run.Result.Rows) * columns, at: run.Row*columns + run.Column,
		matches: func(i int, pattern string) bool {
			return contains(searchable(run, run.Result.Rows[i/columns][i%columns]), pattern)
		},
		reach: func(state State, i int) State {
			run := shown(&state) // our own copy
			run.Row, run.Column = i/columns, i%columns
			return state
		},
	}
}

// searchable is a value as the user sees it, but whole, or nearly so.
func searchable(run Run, value db.Value) string {
	switch {
	case value.Kind == db.Null && run.HideNull:
		return ""
	case value.Kind == db.Text, value.Kind == db.Number:
		return value.Text[:min(len(value.Text), longestValue)]
	}
	text, _ := grid.Laid(value, aLittle)
	return text
}

// recordPlaces are the lines of a whole row, each with its name. A match may go
// on in the next lines, but belongs to the one where it starts.
func recordPlaces(state State) places {
	lines, columns := state.Record.Lines, Shown(state).Result.Columns
	return places{
		count: len(lines), at: state.Record.Line,
		matches: func(i int, pattern string) bool {
			line := lines[i]
			if line.More {
				return false
			}
			var text strings.Builder
			text.WriteString(line.Text)
			for _, next := range lines[i+1:] {
				if next.Column != line.Column || !next.Wrapped || text.Len() > len(line.Text)+4*len(pattern) {
					break
				}
				text.WriteString(next.Text)
			}
			at, _ := grid.Find(text.String(), pattern)
			return at >= 0 && at < max(len(line.Text), 1) || line.First && contains(columns[line.Column], pattern)
		},
		reach: func(state State, i int) State {
			state.Record.Line = i
			shown(&state).Column = lines[i].Column
			return state
		},
	}
}
