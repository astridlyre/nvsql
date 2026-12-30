package app

import (
	"slices"
	"strings"

	"flat9.dev/nvsql/internal/db"
)

// Jump leads from a value to the row it refers to.
type Jump struct {
	Table     db.Object
	Statement string // finds the row
}

// cellFrom returns the selected value, or says why there is none to jump from.
func cellFrom(state State) (db.Value, string) {
	run := state.Run
	switch {
	case state.Detail.Open || state.Batch.Shown:
		return db.Value{}, "Only the rows of a query or a table lead to others."
	case run.Status != Succeeded || run.Row >= len(run.Result.Rows) || run.Column >= len(run.Result.Columns):
		return db.Value{}, "There is no value here."
	case state.Connection.Status == Disconnected:
		return db.Value{}, "Not connected. Choose a connection in the sidebar."
	case run.Profile != currentProfile(state).Name:
		return db.Value{}, "These rows are from another connection."
	}
	value := run.Result.Rows[run.Row][run.Column]
	if value.Kind == db.Null {
		return value, run.Result.Columns[run.Column] + " is null, so this refers to nothing."
	}
	return value, ""
}

// originOf returns the table that the selected value is from, and which of its
// columns each column of the result is, as far as they are from the same row.
func originOf(run Run) (table db.Object, columns []string) {
	if run.Table != (db.Object{}) {
		return run.Table, run.Result.Columns
	}
	columns = make([]string, len(run.Result.Columns))
	if run.Column >= len(run.Origins) {
		return db.Object{}, columns
	}
	from := run.Origins[run.Column]
	for i, origin := range run.Origins {
		if i == run.Column || from.Source != "" && origin.Source == from.Source && origin.Namespace == from.Namespace && origin.Table == from.Table {
			columns[i] = origin.Column
		}
	}
	return db.Object{Namespace: from.Namespace, Kind: db.BaseTable, Name: from.Table}, columns
}

// jumpFrom says where the selected value leads, or why it leads nowhere.
func jumpFrom(state State) (Jump, string) {
	if _, reason := cellFrom(state); reason != "" {
		return Jump{}, reason
	}
	run := state.Run
	name := run.Result.Columns[run.Column]
	table, columns := originOf(run)
	if columns[run.Column] == "" {
		return Jump{}, name + " isn't known to be from a table."
	}
	if len(state.Schema.Tables) == 0 {
		return Jump{}, "The names of this database aren't loaded, and with them what " + name + " refers to."
	}
	key, ok := keyOf(state.Schema, table, columns[run.Column])
	if !ok {
		return Jump{}, name + " doesn't refer to another table."
	}
	syntax := currentProfile(state).Syntax
	var conditions []string
	for i, from := range key.From {
		at := indexFold(columns, from)
		if at < 0 {
			return Jump{}, "The key also needs " + from + ", which isn't here."
		}
		value := run.Result.Rows[run.Row][at]
		if value.Kind == db.Null {
			return Jump{}, from + " is null, so this refers to nothing."
		}
		literal, ok := db.Literal(value, syntax)
		if !ok {
			return Jump{}, "There is no way yet to look for this value in this database."
		}
		conditions = append(conditions, syntax.Quoted(key.To[i])+" = "+literal)
	}
	statement := syntax.Browsing(key.Other.Namespace, key.Other.Name) + " where " + strings.Join(conditions, " and ")
	return Jump{Table: key.Other, Statement: statement}, ""
}

// keyOf finds the foreign key that a column belongs to. If there are several, it
// is the one with the fewest columns, as that says the most about this one.
func keyOf(schema db.Schema, table db.Object, column string) (db.Reference, bool) {
	at := slices.IndexFunc(schema.Tables, func(t db.Table) bool { return t.Object() == table })
	if at < 0 {
		return db.Reference{}, false
	}
	return keyFrom(schema.Tables[at], column)
}

func keyFrom(table db.Table, column string) (db.Reference, bool) {
	var best db.Reference
	for _, key := range table.RefersTo {
		if key.Complete() && indexFold(key.From, column) >= 0 && (len(best.From) == 0 || len(key.From) < len(best.From)) {
			best = key
		}
	}
	return best, len(best.From) > 0
}

func indexFold(names []string, name string) int {
	return slices.IndexFunc(names, func(n string) bool { return strings.EqualFold(n, name) })
}

// jumpToRow shows the row that the selected value refers to. esc leads back to
// the value.
func jumpToRow(state State) (State, []Effect) {
	if _, reason := cellFrom(state); reason == "" && untraced(state.Run) {
		return trace(state)
	}
	jump, reason := jumpFrom(state)
	if reason != "" {
		state.Notice = reason
		return state, nil
	}
	if again, effects, ok := reopenFor(state, Next{Jump: jump}); ok {
		return again, effects
	}
	return lookAt(state, jump.Table, jump.Statement, append(slices.Clone(state.Behind), state.Run))
}
