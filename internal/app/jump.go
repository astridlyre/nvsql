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

// jumpFrom says where the selected value leads, or why it leads nowhere.
func jumpFrom(state State) (Jump, string) {
	run := state.Run
	switch {
	case state.Detail.Open || run.Table == (db.Object{}):
		return Jump{}, "Only the rows of a table, opened with p, lead to others."
	case run.Profile != currentProfile(state).Name:
		return Jump{}, "These rows are from another connection."
	case run.Status != Succeeded || run.Row >= len(run.Result.Rows) || run.Column >= len(run.Result.Columns):
		return Jump{}, "There is no value here."
	}
	column := run.Result.Columns[run.Column]
	key, ok := keyOf(state.Schema, run.Table, column)
	if !ok {
		return Jump{}, column + " doesn't refer to another table."
	}
	syntax := currentProfile(state).Syntax
	var conditions []string
	for i, from := range key.From {
		at := indexFold(run.Result.Columns, from)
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
	var best db.Reference
	for _, key := range schema.Tables[at].RefersTo {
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
