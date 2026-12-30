package complete

import (
	"strings"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/grid"
)

// joins suggests the conditions that foreign keys give for the table that was
// just joined, with each of those before it.
func (s *suggester) joins() {
	if len(s.statement.joining) < 2 || s.typed.quoted {
		return
	}
	last := len(s.statement.joining) - 1
	joined, others := s.statement.joining[last], s.statement.joining[:last]
	table := s.resolved(joined)
	for _, other := range others {
		if strings.EqualFold(other.name(), joined.name()) {
			continue // nothing tells them apart
		}
		with := s.resolved(other)
		for _, key := range keys(table, with, s.syntax.SmallNames) {
			s.condition(joined, key.From, other, key.To)
		}
		for _, key := range keys(with, table, s.syntax.SmallNames) {
			s.condition(joined, key.To, other, key.From)
		}
	}
}

// keys returns the foreign keys that lead from one table to another.
func keys(from, to db.Table, exact bool) []db.Reference {
	var found []db.Reference
	for _, key := range from.RefersTo {
		if key.Complete() && sameTable(key.Other, to, exact) {
			found = append(found, key)
		}
	}
	return found
}

// sameTable compares names, for which capitals count only in some databases.
func sameTable(a db.Object, b db.Table, exact bool) bool {
	if exact {
		return a.Name == b.Name && a.Namespace == b.Namespace
	}
	return strings.EqualFold(a.Name, b.Name) && strings.EqualFold(a.Namespace, b.Namespace)
}

// condition suggests that columns of two tables are the same. It starts with the
// joined table, unless the user has started with the other one.
func (s *suggester) condition(joined source, columns []string, other source, same []string) {
	sides := func(a source, first []string, b source, second []string) string {
		pairs := make([]string, len(first))
		for i := range first {
			pairs[i] = s.quote(a.name()) + "." + s.quote(first[i]) + " = " + s.quote(b.name()) + "." + s.quote(second[i])
		}
		return strings.Join(pairs, s.cased(" and "))
	}
	typed := strings.Join(s.typed.parts, ".")
	options := []string{sides(joined, columns, other, same)}
	if typed != "" {
		options = append(options, sides(other, same, joined, columns))
	}
	// Only the part after the last dot gets replaced.
	kept := len(typed) - len(s.typed.parts[len(s.typed.parts)-1])
	for _, text := range options {
		if len(text) > len(typed) && strings.EqualFold(text[:len(typed)], typed) {
			text = text[kept:]
			s.add(Item{Kind: Join, Label: grid.Clean(text), Match: text, Insert: text})
		}
	}
}
