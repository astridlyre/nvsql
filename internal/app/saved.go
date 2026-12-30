package app

import (
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/grid"
	"flat9.dev/nvsql/internal/keymap"
	"flat9.dev/nvsql/internal/sqltext"
)

// SavedQuery is a file with SQL that the user gave a name.
type SavedQuery struct {
	Name    string
	Text    string
	Problem string // why it can't be read
	Changed time.Time
}

// Titled is what the prompt for a name is about to save.
type Titled struct {
	Text   string // empty if it is about something else
	Folder string // settled when the prompt opens
}

// SavedEnding is that of the files. The rest is the name.
const SavedEnding = ".sql"

// savedColumns are those of the list.
var savedColumns = []string{savedName: "name", savedText: "query", savedChanged: "changed"}

const (
	savedName = iota
	savedText
	savedChanged
)

func noFolder(state State) string {
	if state.SavedDir == "" {
		return "There is no folder for saved queries."
	}
	return ""
}

// savedFolder is where those of this connection are. A dot at the start of its
// name would hide the folder, or lead out of it.
func savedFolder(state State) string {
	path := fileFor(state, "", "")
	if strings.HasPrefix(path, ".") {
		path = "%2E" + path[1:]
	}
	return filepath.Join(state.SavedDir, path)
}

// requestSave saves what the user pointed at in the editor.
func requestSave(state State, event SaveRequested) (State, []Effect) {
	if Asking(state) || state.Saving.Open {
		return state, nil
	}
	switch {
	case !state.Connection.familiar():
		state.Notice = "Not connected. Choose a connection in the sidebar."
		return state, nil
	case outdated(state, event.Queries):
		state.Notice = "Nothing saved: that was for the connection before."
		return state, nil
	}
	syntax := currentProfile(state).Syntax
	text := event.Text
	if !event.Selected {
		text, _ = sqltext.Find(event.Text, event.Cursor, syntax)
	}
	switch {
	case len(sqltext.Pieces(text, syntax)) == 0:
		state.Notice = "No statement here to save."
		return state, nil
	case noFolder(state) != "":
		state.Notice = noFolder(state)
		return state, nil
	}
	name := strings.TrimSpace(event.Name)
	state = askForTitle(state, text, name)
	if name == "" {
		return state, nil
	}
	return checkTitle(state)
}

// saveEntry saves what is selected in a list, under a name yet to be typed.
func saveEntry(state State) State {
	chosen, ok := pick(state)
	switch {
	case !ok:
		return state
	case chosen.problem != "":
		state.Notice = chosen.problem
		return state
	case noFolder(state) != "":
		state.Notice = noFolder(state)
		return state
	}
	return askForTitle(state, chosen.text, chosen.name)
}

func askForTitle(state State, text, name string) State {
	text = strings.TrimLeft(closed(state, text), "\r\n")
	state.Saving = Saving{Open: true, Query: Titled{Text: text, Folder: savedFolder(state)}, Name: Line{Text: name, Cursor: len(name)}}
	state.PendingKeys, state.Notice = "", ""
	return state
}

// title is the name without what the user may have typed around it.
func title(typed string) string {
	return strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(typed), SavedEnding))
}

func (q Titled) path(name string) string { return filepath.Join(q.Folder, name+SavedEnding) }

// checkTitle asks the shell about a name, if it can be one at all.
func checkTitle(state State) (State, []Effect) {
	name := title(state.Saving.Name.Text)
	switch {
	case name == "":
		state.Saving.Problem = "It needs a name."
		return state, nil
	case strings.HasPrefix(name, "."):
		state.Saving.Problem = "It can't start with a dot."
		return state, nil
	case strings.ContainsFunc(name, func(r rune) bool { return r == '/' || unicode.IsControl(r) }):
		state.Saving.Problem = "It can't have a / in it."
		return state, nil
	}
	state = question(rename(state, state.Saving.Name))
	return state, []Effect{CheckFile{ID: state.Saving.Asked, Path: state.Saving.Query.path(name), Private: true}}
}

func saveQuery(state State, replace bool) (State, []Effect) {
	query, name := state.Saving.Query, title(state.Saving.Name.Text)
	state.Saving = Saving{}
	return state, []Effect{SaveQuery{Path: query.path(name), Name: name, Text: query.Text, Replace: replace}}
}

func querySaved(state State, event QuerySaved) (State, []Effect) {
	if event.Problem != "" {
		state.Notice = "Not saved. " + event.Problem
		return state, nil
	}
	state.Notice = "Saved " + event.Name + ". " + keymap.First(Bindings(state), keymap.ShowSaved) + " lists what is saved."
	if state.Detail.Open && state.Detail.List == SavedQueries { // it is out of date
		return state, []Effect{lists[SavedQueries].load(state, state.Detail.Run.ID)}
	}
	return state, nil
}

func queriesLoaded(state State, event QueriesLoaded) State {
	run := &state.Detail.Run // our own copy
	if !state.Detail.Open || state.Detail.List != SavedQueries || run.ID != event.ID {
		return state
	}
	if event.Problem != "" {
		run.Status, run.Problem = Failed, event.Problem
		return state
	}
	return showQueries(state, event.Queries, event.Now)
}

// showQueries makes the table. The same query stays selected, if it is still there.
func showQueries(state State, queries []SavedQuery, now time.Time) State {
	syntax := currentProfile(state).Syntax
	result := db.Result{Columns: savedColumns, Rows: make([][]db.Value, len(queries))}
	for i, query := range queries {
		text := sqltext.OneLine(query.Text, syntax)
		if query.Problem != "" {
			text = "can't be read: " + query.Problem
		}
		result.Rows[i] = []db.Value{{Kind: db.Text, Text: query.Name}, {Kind: db.Text, Text: text}, {Kind: db.Text, Text: moment(query.Changed, now)}}
	}
	run := &state.Detail.Run // our own copy
	before := state.Detail.Queries
	state.Detail.Queries = queries
	run.Status, run.HideNull, run.Widest = Succeeded, true, widestPast
	run.Widths = grid.WidthsUpTo(result, widestPast)
	state.Detail = state.Detail.refill(result, func(place int) int {
		if place < len(before) {
			if i := slices.IndexFunc(queries, func(q SavedQuery) bool { return q.Name == before[place].Name }); i >= 0 {
				return i
			}
		}
		return place
	})
	return state
}

// askDelete asks before a file goes for good.
func askDelete(state State) State {
	if len(state.Detail.Run.Result.Rows) == 0 || state.Detail.List != SavedQueries {
		return state
	}
	name := state.Detail.Queries[state.Detail.selected()].Name
	state.Confirmation = Confirmation{Deleting: Titled{Folder: savedFolder(state)}.path(name), Summary: name}
	state.PendingKeys, state.Notice = "", "" // the next key is the answer
	return state
}

func queryDeleted(state State, event QueryDeleted) State {
	if event.Problem != "" {
		state.Notice = "Not deleted. " + event.Problem
		return state
	}
	state.Notice = "Deleted " + event.Name + "."
	if !state.Detail.Open || state.Detail.List != SavedQueries {
		return state
	}
	i := slices.IndexFunc(state.Detail.Queries, func(q SavedQuery) bool { return q.Name == event.Name })
	if i < 0 {
		return state
	}
	state.Detail.Queries = slices.Delete(slices.Clone(state.Detail.Queries), i, i+1)
	rest := db.Result{Columns: savedColumns, Rows: slices.Delete(slices.Clone(state.Detail.Rows), i, i+1)}
	state.Detail = state.Detail.refill(rest, func(place int) int {
		if place > i {
			return place - 1
		}
		return place
	})
	return state
}
