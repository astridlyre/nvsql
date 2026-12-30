package app

import (
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/export"
	"flat9.dev/nvsql/internal/grid"
	"flat9.dev/nvsql/internal/keymap"
	"flat9.dev/nvsql/internal/sqltext"
)

// Saving is the prompt for the name of a file. While it is open it gets every
// key.
type Saving struct {
	Open    bool
	Format  export.Format
	Source  Source
	Query   Titled // to save instead of exporting something
	Name    Line
	Folders []string // those that fit, if tab can't choose
	Problem string   // why the name won't do
	Exists  bool     // ask whether to replace that file
	Asked   int      // the question the shell has yet to answer, or 0
}

// Source is what gets exported. It is settled when the prompt opens.
type Source struct {
	Run        int // whose rows these are, or 0
	Connection int
	Statement  string // to run again for all rows; empty if the result will do
	Result     db.Result
}

// Exporting is an export on its way.
type Exporting struct {
	ID         int
	Active     bool
	Run        int // whose rows they are, if the statement runs again
	Connection int // the one it keeps busy, or 0
	Rows       int // written so far
	Total      int // the rows there are; 0 if we don't know
}

// Progress says how far an export is. The total is 0 if we don't know it, or if it
// has turned out to be wrong.
func (e Exporting) Progress() (rows, total int) {
	if e.Rows > e.Total {
		return e.Rows, 0
	}
	return e.Rows, e.Total
}

// exported notes how far an export is. We never count only for that.
func exported(state State, event Ticked) State {
	if state.Exporting.awaits(event.Export) {
		state.Exporting.Rows = max(state.Exporting.Rows, event.Rows)
	}
	return state
}

// exports says which format each action writes.
var exports = map[keymap.Action]export.Format{
	keymap.ExportJSON: export.JSONFile,
	keymap.ExportCSV:  export.CSVFile,
}

// countPatience is how long counting the rows of a result may take.
const countPatience = 10 * time.Second

// askForName opens the prompt, with the ending filled in after the cursor.
func askForName(state State, format export.Format) State {
	run := Shown(state)
	switch {
	case state.Exporting.Active:
		state.Notice = "An export is still running. ctrl+c cancels it."
		return state
	case run.Status != Succeeded || len(run.Result.Rows) == 0:
		state.Notice = "There is nothing here to export."
		return state
	}
	state.Saving = Saving{Open: true, Format: format, Source: source(state, run), Name: Line{Text: "." + string(format)}}
	return state
}

// source decides whether to run a statement again. That needs a result with
// rows missing, the same database, and a statement that does no harm.
func source(state State, run Run) Source {
	again := run.Result.Truncated && state.Connection.awaits(run.Connection, Connected) &&
		sqltext.Repeatable(run.Statement, currentProfile(state).Syntax)
	if !again {
		return Source{Result: run.Result}
	}
	return Source{Run: run.ID, Connection: run.Connection, Statement: run.Statement, Result: run.Result}
}

// pressNaming handles a key while the prompt is open. To the question whether
// to replace a file, any key but a yes means no.
func pressNaming(state State, event KeyPressed) (State, []Effect) {
	context := KeyContext(state)
	action := keymap.Resolve(Bindings(state), context, "", event.Key).Action
	switch {
	case action != "":
		return act(state, action)
	case context == keymap.Replacing:
		return act(state, keymap.KeepFile)
	}
	return typeName(state, event.Text), nil
}

func typeName(state State, text string) State {
	return rename(state, state.Saving.Name.insert(text))
}

func editName(state State, action keymap.Action) State {
	return rename(state, edits[action](state.Saving.Name))
}

// rename changes the name. What we knew or asked about the old one is void.
func rename(state State, name Line) State {
	s := state.Saving
	state.Saving = Saving{Open: true, Format: s.Format, Source: s.Source, Query: s.Query, Name: name}
	return state
}

// question numbers the next question to the shell about the name.
func question(state State) State {
	state.Questions++
	state.Saving.Asked = state.Questions
	return state
}

func checkName(state State) (State, []Effect) {
	if state.Saving.Query.Text != "" {
		return checkTitle(state)
	}
	path := state.Saving.Name.Text
	file := path[strings.LastIndex(path, "/")+1:]
	if name := strings.TrimSuffix(file, "."+string(state.Saving.Format)); strings.TrimSpace(name) == "" {
		state.Saving.Problem = "It needs a name."
		return state, nil
	}
	state = question(rename(state, state.Saving.Name))
	return state, []Effect{CheckFile{ID: state.Saving.Asked, Path: path}}
}

func fileChecked(state State, event FileChecked) (State, []Effect) {
	if !state.Saving.awaits(event.ID) {
		return state, nil
	}
	state.Saving.Asked, state.Saving.Problem, state.Saving.Exists = 0, event.Problem, event.Exists && event.Problem == ""
	if event.Problem != "" || event.Exists {
		return state, nil
	}
	return finishNaming(state, false)
}

// finishNaming does what the name was for.
func finishNaming(state State, replace bool) (State, []Effect) {
	if state.Saving.Query.Text != "" {
		return saveQuery(state, replace)
	}
	return startExport(state, replace)
}

func (s Saving) awaits(id int) bool { return s.Open && s.Asked != 0 && s.Asked == id }

func startExport(state State, replace bool) (State, []Effect) {
	saving := state.Saving
	from := saving.Source
	if from.Statement != "" && !state.Connection.awaits(from.Connection, Connected) {
		state.Saving.Exists, state.Saving.Problem = false, "Not connected any more."
		return state, nil
	}
	if use := using(state); from.Statement != "" && use != "" {
		state.Saving.Exists, state.Saving.Problem = false, use
		return state, nil
	}
	total := len(from.Result.Rows)
	if from.Statement != "" {
		from.Result, total = db.Result{}, 0 // it will be read again
		if from.Run == state.Run.ID {
			total = state.Run.Total
		}
	}
	state.Questions++
	state.Saving = Saving{}
	state.Exporting = Exporting{ID: state.Questions, Active: true, Run: from.Run, Connection: from.Connection, Total: total}
	return state, []Effect{Export{
		ID: state.Questions, Path: saving.Name.Text, Replace: replace, Format: saving.Format,
		Connection: from.Connection, Statement: from.Statement, Result: from.Result,
	}}
}

func exportFinished(state State, event ExportFinished) State {
	if !state.Exporting.awaits(event.ID) {
		return state
	}
	state.Exporting.Active = false
	if state.Exporting.Run == state.Run.ID {
		state.Run.Total = event.Rows
	}
	state.Notice = "Exported " + grid.Count(event.Rows, "row") + " to " + event.Path
	return state
}

func exportFailed(state State, event ExportFailed) (State, []Effect) {
	if !state.Exporting.awaits(event.ID) {
		return state, nil
	}
	state.Exporting.Active = false
	state.Notice = "Not exported. " + event.Problem
	if event.Cancelled {
		state.Notice = "Export cancelled. There is no file."
	}
	if event.ConnectionLost && state.Connection.awaits(state.Exporting.Connection, Connected) {
		return loseConnection(state, event.Problem)
	}
	return state, nil
}

func (e Exporting) awaits(id int) bool { return e.Active && e.ID == id }

// shortcuts are names of folders that no list contains.
var shortcuts = []string{"~", ".."}

// completeFolder completes the folder before the cursor. The file itself has no
// name yet that could be completed.
func completeFolder(state State) (State, []Effect) {
	name := state.Saving.Name
	parent, begun := cutFolder(name)
	if slices.Contains(shortcuts, begun) && (begun != "~" || parent == "") {
		return typeName(state, "/"), nil
	}
	state = question(rename(state, name))
	return state, []Effect{ListFolders{ID: state.Saving.Asked, Path: parent}}
}

// cutFolder splits what is before the cursor after the last slash.
func cutFolder(name Line) (parent, begun string) {
	before := name.before()
	at := strings.LastIndex(before, "/") + 1
	return before[:at], before[at:]
}

func foldersListed(state State, event FoldersListed) State {
	if !state.Saving.awaits(event.ID) {
		return state
	}
	state.Saving.Asked = 0
	_, begun := cutFolder(state.Saving.Name)
	fitting := slices.DeleteFunc(slices.Clone(event.Names), func(folder string) bool {
		hidden := strings.HasPrefix(folder, ".") && begun == ""
		return hidden || !strings.HasPrefix(folder, begun)
	})
	switch {
	case event.Problem != "":
		state.Saving.Problem = event.Problem
		return state
	case len(fitting) == 0:
		state.Saving.Problem = "No such folder."
		return state
	case len(fitting) == 1:
		return typeName(state, fitting[0][len(begun):]+"/")
	}
	state = typeName(state, sharedStart(fitting)[len(begun):])
	state.Saving.Folders = fitting
	return state
}

// sharedStart returns what all texts start with, in whole letters.
func sharedStart(texts []string) string {
	shared := texts[0]
	for _, text := range texts[1:] {
		for !strings.HasPrefix(text, shared) {
			_, size := utf8.DecodeLastRuneInString(shared)
			shared = shared[:len(shared)-size]
		}
	}
	return shared
}
