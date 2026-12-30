package app

import (
	"slices"
	"strings"

	"flat9.dev/nvsql/internal/db"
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
	keymap.CopyMarkdown: func(run Run) Copy {
		return Copy{What: "the row as Markdown", Text: markdown(run, run.Result.Rows[run.Row:run.Row+1])}
	},
	keymap.CopyAllJSON: func(run Run) Copy {
		return copyAll(run, "JSON", export.Text(export.JSONFile, run.Result.Columns, run.Result.Rows))
	},
	keymap.CopyAllCSV: func(run Run) Copy {
		return copyAll(run, "CSV", export.Text(export.CSVFile, run.Result.Columns, run.Result.Rows))
	},
	keymap.CopyAllMarkdown: func(run Run) Copy {
		return copyAll(run, "Markdown", markdown(run, run.Result.Rows))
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

// copyAll copies the rows we have. If the result was cut off, it says so.
func copyAll(run Run, format, text string) Copy {
	rows := grid.Count(len(run.Result.Rows), "row")
	if run.Result.Truncated {
		return Copy{What: "only the first " + rows, Text: text, Rest: "The result has more."}
	}
	return Copy{What: rows + " as " + format, Text: text}
}

// markdown leaves cells empty where the pane does. NULL would say more there than
// we mean.
func markdown(run Run, rows [][]db.Value) string {
	if !run.HideNull {
		return export.Markdown(run.Result.Columns, rows)
	}
	shown := make([][]db.Value, len(rows))
	for i, row := range rows {
		shown[i] = slices.Clone(row)
		for j, value := range row {
			if value.Kind == db.Null {
				shown[i][j] = db.Value{Kind: db.Text}
			}
		}
	}
	return export.Markdown(run.Result.Columns, shown)
}

func exportsAll(state State) string {
	return keymap.Short(Bindings(state), keymap.ExportJSON) + " exports all."
}

func copyResults(state State, action keymap.Action) (State, []Effect) {
	run := Shown(state)
	if run.Status != Succeeded || len(run.Result.Rows) == 0 || len(run.Result.Columns) == 0 {
		state.Notice = "There is nothing here to copy."
		return state, nil
	}
	copy := copies[action](run)
	if copy.Rest != "" && source(state, run).Statement != "" { // an export can get them
		copy.Rest = exportsAll(state)
	}
	return state, []Effect{copy}
}

func copied(state State, event Copied) State {
	parts := []string{"Copied " + event.What + ".", event.Rest}
	if event.Unsure {
		parts = []string{"Asked the terminal to copy " + event.What + ".", event.Rest, "Not every terminal does."}
	}
	state.Notice = strings.Join(slices.DeleteFunc(parts, func(part string) bool { return part == "" }), " ")
	return state
}
