package app

import (
	"strings"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/keymap"
	"flat9.dev/nvsql/internal/sqltext"
)

// List is something to choose from in the results pane, and to put into the
// editor.
type List string

const (
	PastRuns     List = "history"
	SavedQueries List = "saved queries"
)

// picked is what a row of a list stands for.
type picked struct {
	name    string // empty if it has none yet
	text    string
	problem string // why there is no text
}

// lists says what is particular about each.
var lists = map[List]struct {
	keys keymap.Context
	off  func(State) string // why there is none, or ""
	load func(state State, id int) Effect
	pick func(detail Detail, place int) picked
	// What the filter looks at, the most important first, and how it shows some of
	// the rows.
	filtered []int
	latest   bool // comes first among those that fit equally well
	rows     func(detail Detail, places []int) [][]db.Value
}{
	PastRuns: {
		keys: keymap.History,
		off: func(s State) string {
			if !currentProfile(s).History || s.HistoryDir == "" {
				return "The history of this connection is turned off."
			}
			return ""
		},
		load:     func(s State, id int) Effect { return LoadHistory{ID: id, Path: historyPath(s)} },
		filtered: []int{pastStatement, pastDatabase, pastOutcome}, latest: true, rows: rebracketed,
		pick: func(d Detail, place int) picked {
			if entry := d.Entries[place]; entry.LeftOut != "" {
				return picked{problem: leftOut(entry)}
			}
			return picked{text: d.Entries[place].Statement}
		},
	},
	SavedQueries: {
		keys:     keymap.Saved,
		off:      noFolder,
		load:     func(s State, id int) Effect { return LoadQueries{ID: id, Folder: savedFolder(s)} },
		filtered: []int{savedName, savedText}, rows: Detail.picked,
		pick: func(d Detail, place int) picked {
			query := d.Queries[place]
			if query.Problem != "" {
				return picked{problem: "Can't read " + query.Name + ": " + query.Problem}
			}
			return picked{name: query.Name, text: query.Text}
		},
	},
}

// openList shows a list for this connection, in place of the results.
func openList(state State, list List) (State, []Effect) {
	kind := lists[list]
	switch {
	case Asking(state) || state.Saving.Open:
		return state, nil
	case !state.Connection.familiar():
		state.Notice = "Not connected. Choose a connection in the sidebar."
		return state, nil
	case kind.off(state) != "":
		state.Notice = kind.off(state)
		return state, nil
	}
	from, hid := state.Focus, state.ResultsHidden
	if state.Detail.Open { // that goes, so esc leads back to where it came from
		from, hid = state.Detail.From, state.Detail.Hid
	}
	state, effects := stopPlanning(state)
	state.Asked = Question{ID: state.Asked.ID + 1, Answered: true} // nothing about a table
	state.Detail = Detail{Open: true, List: list, Title: string(list), From: from, Hid: hid, Run: Run{ID: state.Asked.ID, Status: Running}}
	state.ResultsHidden = false
	return focus(state, Results), append(effects, kind.load(state, state.Asked.ID))
}

// pick returns what is selected in the list, if anything is.
func pick(state State) (picked, bool) {
	detail := state.Detail
	if !detail.Open || detail.List == "" || len(detail.Run.Result.Rows) == 0 {
		return picked{}, false
	}
	return lists[detail.List].pick(detail, detail.selected()), true
}

// putSelected puts what is selected where the user writes. It never runs
// anything.
func putSelected(state State) (State, []Effect) {
	chosen, ok := pick(state)
	switch {
	case !ok:
		return state, nil
	case chosen.problem != "":
		state.Notice = chosen.problem
		return state, nil
	}
	return putText(state, closed(state, chosen.text))
}

// closed makes a text ready to have others below it.
func closed(state State, text string) string {
	return strings.TrimRight(sqltext.Closed(text, currentProfile(state).Syntax), " \t\r\n") + "\n"
}

func putText(state State, text string) (State, []Effect) {
	if state.Editor.Status != EditorRunning {
		state.Notice = "Neovim is not running, so it can't take this."
		return state, nil
	}
	state = focus(closeList(state), Query)
	return state, []Effect{PutText{Path: queriesPath(state), Adapter: currentProfile(state).Adapter, Text: text}}
}

// closeList goes back to where the user was, unless they have moved on.
func closeList(state State) State {
	state.Detail.Open = false
	to := state.Detail.From
	if state.Run.Status == NotRun || state.Detail.Hid {
		if to == Results { // that goes out of sight
			to = Query
		}
		return hideResults(state, to)
	}
	if state.Focus == Results {
		return focus(state, to)
	}
	return state
}
