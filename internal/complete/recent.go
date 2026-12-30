package complete

import (
	"slices"
	"strings"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/sqltext"
)

// Name is that of a table, in lower case.
type Name struct{ Namespace, Table string }

// nameOf reads a path as in SQL. Without a namespace it is in the current one.
func nameOf(path []string, current string) Name {
	if len(path) > 1 {
		current = path[len(path)-2]
	}
	return Name{strings.ToLower(current), strings.ToLower(path[len(path)-1])}
}

// Tables returns the tables that a statement names, each once.
func Tables(statement, current string, syntax sqltext.Syntax) []Name {
	items, _ := read(statement, syntax)
	found := scan(items, len(items))
	var names []Name
	for _, source := range found.sources {
		if len(source.path) == 0 {
			continue
		}
		if name := nameOf(source.path, current); !found.isWith(source.path) && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return names
}

// RecentFirst puts the tables that were used last before the others. Among those
// that fit equally well, the first is suggested first.
func RecentFirst(schema db.Schema, recent []Name) db.Schema {
	if len(recent) == 0 {
		return schema
	}
	turn := make(map[Name]int, len(recent))
	for i, name := range recent {
		turn[name] = i
	}
	first := make([]db.Table, len(recent))
	rest := make([]db.Table, 0, len(schema.Tables))
	for _, table := range schema.Tables {
		if i, ok := turn[nameOf([]string{table.Name}, table.Namespace)]; ok && first[i].Name == "" {
			first[i] = table
		} else {
			rest = append(rest, table)
		}
	}
	first = slices.DeleteFunc(first, func(table db.Table) bool { return table.Name == "" })
	schema.Tables = append(first, rest...)
	return schema
}
