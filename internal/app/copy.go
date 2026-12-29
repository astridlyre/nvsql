package app

import (
	"flat9.dev/nvsql/internal/export"
	"flat9.dev/nvsql/internal/grid"
	"flat9.dev/nvsql/internal/keymap"
)

// copies says what each action takes from a result with rows. To copy something
// else, add a binding and a row.
var copies = map[keymap.Action]func(Run) Copy{
	keymap.CopyValue: copyValue,
	keymap.CopyJSON: func(run Run) Copy {
		return Copy{What: "the row as JSON", Text: export.JSON(run.Result.Columns, run.Result.Rows[run.Row])}
	},
	keymap.CopyCSV: func(run Run) Copy {
		return Copy{What: "the row as CSV", Text: export.CSV(run.Result.Rows[run.Row])}
	},
	keymap.CopyNamedCSV: func(run Run) Copy {
		return Copy{What: "the row as CSV with names", Text: export.CSVNames(run.Result.Columns) + "\n" + export.CSV(run.Result.Rows[run.Row])}
	},
}

// NeedsRows says whether an action does something with the rows of a result.
func NeedsRows(action keymap.Action) bool {
	return copies[action] != nil || exports[action] != "" || action == keymap.OpenRecord || action == keymap.PutStatement || action == keymap.PutBlock || action == keymap.Follow || action == keymap.SaveEntry || action == keymap.DeleteQuery
}

// copyValue takes the selected value whole, though the pane may show only the
// beginning.
func copyValue(run Run) Copy {
	return Copy{What: run.Result.Columns[run.Column], Text: grid.Whole(run.Result.Rows[run.Row][run.Column])}
}

func copyResults(state State, action keymap.Action) (State, []Effect) {
	run := Shown(state)
	if run.Status != Succeeded || len(run.Result.Rows) == 0 {
		state.Notice = "There is nothing here to copy."
		return state, nil
	}
	return state, []Effect{copies[action](run)}
}

func copied(state State, event Copied) State {
	state.Notice = "Copied " + event.What + "."
	if event.Unsure {
		state.Notice = "Asked the terminal to copy " + event.What + ". Not every terminal does."
	}
	return state
}
