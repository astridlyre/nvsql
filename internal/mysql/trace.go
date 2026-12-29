package mysql

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/sqltext"
)

// traced are the statements that Trace can follow.
var traced = []string{"select", "with", "table"}

// rewritten is the number of the note with which EXPLAIN says how the server
// understood a statement.
const rewritten = "1003"

// Trace implements db.Tracer. The server sends the origin of each column with
// every result, but the driver drops it. EXPLAIN leaves a note with the statement
// as the server understood it, all names in full.
//
// Limit 0 matters: without it the server first replaces columns by their values
// where it can, as in "where id = 5", and nothing is left to be read.
func (s *session) Trace(ctx context.Context, statement string, columns int) ([]db.Origin, error) {
	names := make([]string, columns) // of our own, as those of the result may be the same
	for i := range names {
		names[i] = fmt.Sprintf("c%d", i)
	}
	statement = "explain select * from (" + sqltext.Bare(statement, syntax) + "\n) as r (" + strings.Join(names, ",") + ") limit 0"
	if _, err := s.run(ctx, statement, planLimit); err != nil {
		return nil, err
	}
	notes, err := s.run(ctx, "show warnings", planLimit)
	if err != nil {
		return nil, err
	}
	for _, row := range notes.Rows {
		if len(row) == 3 && row[1].Text == rewritten {
			return readOrigins(row[2].Text, columns), nil
		}
	}
	return make([]db.Origin, columns), nil
}

// readOrigins finds out where the columns of a statement are from, as the server
// writes it. Whatever we don't know the form of leaves an origin empty.
func readOrigins(text string, columns int) []db.Origin {
	origins := make([]db.Origin, columns)
	statement := readSelect(words(text))
	if len(statement.items) != columns {
		return origins
	}
	for i := range origins {
		origins[i] = statement.origin(i)
	}
	return origins
}

// word is a piece of what the server wrote.
type word struct {
	text string
	name bool // it is quoted, and text is what the quotes hold
}

func (w word) is(texts ...string) bool { return !w.name && slices.Contains(texts, w.text) }

func words(text string) []word {
	var all []word
	for _, t := range sqltext.Tokens(text, syntax) {
		piece := text[t.Start:t.End]
		switch {
		case t.Kind == sqltext.Blank || t.Kind == sqltext.Comment:
		case t.Kind == sqltext.Quoted && !t.Open && piece[0] != '\'': // " with the SQL mode ANSI_QUOTES
			quote, inside := piece[:1], piece[1:len(piece)-1]
			if last := len(all) - 1; last >= 0 && all[last].name && t.Start > 0 && text[t.Start-1] == piece[0] { // a doubled quote
				all[last].text += quote + inside
				continue
			}
			all = append(all, word{inside, true})
		default:
			all = append(all, word{strings.ToLower(piece), false})
		}
	}
	return all
}

// selection is a SELECT.
type selection struct {
	items   [][]word // without their new names
	names   []string // which are these
	sources map[string][]source
}

// source is something in a FROM, known there by an alias. It is a table or
// another SELECT.
type source struct {
	namespace, table string
	inner            *selection
	columns          []string // of inner, if they have other names here
}

// modifiers can stand before the first column.
var modifiers = []string{
	"all", "distinct", "high_priority", "straight_join",
	"sql_small_result", "sql_big_result", "sql_buffer_result", "sql_no_cache", "sql_calc_found_rows",
}

// readSelect gives nothing for a UNION or anything else that isn't one SELECT.
func readSelect(all []word) selection {
	for len(all) > 1 && all[0].is("(") && all[len(all)-1].is(")") && closes(all, 0) == len(all)-1 {
		all = all[1 : len(all)-1]
	}
	if len(all) == 0 || !all[0].is("select") {
		return selection{}
	}
	if slices.ContainsFunc(outermost(all), func(at int) bool { return all[at].is("union", "intersect", "except") }) {
		return selection{}
	}
	from, end := len(all), len(all)
	for _, at := range outermost(all) {
		switch {
		case indexHint(all, at): // USE INDEX FOR ORDER BY
		case all[at].is("from") && from == len(all):
			from = at
		case from < at && end == len(all) && all[at].is("where", "group", "having", "window", "order", "limit", "for", "lock", "into"):
			end = at
		}
	}
	first := 1
	for first < from && all[first].is(modifiers...) {
		first++
	}
	read := selection{sources: map[string][]source{}}
	for _, item := range split(all[first:from]) {
		name := ""
		if n := len(item); n >= 2 && item[n-1].name && item[n-2].is("as") {
			item, name = item[:n-2], item[n-1].text
		}
		read.items, read.names = append(read.items, item), append(read.names, name)
	}
	if from < end {
		read.addSources(all[from+1 : end])
	}
	return read
}

// indexHint says whether a word is one of FOR JOIN, FOR ORDER BY and FOR GROUP BY,
// which don't end a FROM.
func indexHint(all []word, at int) bool {
	kinds := []string{"join", "order", "group"}
	return all[at].is("for") && at+1 < len(all) && all[at+1].is(kinds...) || all[at].is(kinds...) && at > 0 && all[at-1].is("for")
}

// closes returns where the bracket at a position ends, or the last position.
func closes(all []word, open int) int {
	depth := 0
	for i := open; i < len(all); i++ {
		switch {
		case all[i].is("("):
			depth++
		case all[i].is(")"):
			if depth--; depth == 0 {
				return i
			}
		}
	}
	return len(all) - 1
}

// outermost are the positions outside of all brackets.
func outermost(all []word) []int {
	var found []int
	for i := 0; i < len(all); i++ {
		if all[i].is("(") {
			i = closes(all, i)
			continue
		}
		found = append(found, i)
	}
	return found
}

// split cuts a list at its commas.
func split(list []word) [][]word {
	var parts [][]word
	start := 0
	for _, at := range outermost(list) {
		if list[at].is(",") {
			parts, start = append(parts, list[start:at]), at+1
		}
	}
	return append(parts, list[start:])
}

// addSources reads what a FROM lists, however it is joined and bracketed.
func (s *selection) addSources(all []word) {
	add := func(alias string, found source) { s.sources[alias] = append(s.sources[alias], found) }
	for i := 0; i < len(all); i++ {
		switch {
		case all[i].is("on", "partition", "index", "key") && i+1 < len(all) && all[i+1].is("("):
			i = closes(all, i+1) // names in there are no tables
		case all[i].is("(") && isSelect(all[i:]):
			end := closes(all, i)
			inner := readSelect(all[i : end+1])
			i = end
			if i+1 >= len(all) || !all[i+1].name {
				continue
			}
			i++
			alias, columns := all[i].text, []string(nil)
			if i+1 < len(all) && all[i+1].is("(") {
				end := closes(all, i+1)
				for _, w := range all[min(i+2, end):end] {
					if w.name {
						columns = append(columns, w.text)
					}
				}
				i = end
			}
			add(alias, source{inner: &inner, columns: columns})
		case i+2 < len(all) && all[i].name && all[i+1].is(".") && all[i+2].name:
			found := source{namespace: all[i].text, table: all[i+2].text}
			i += 2
			if i+2 < len(all) && all[i+1].is("partition") && all[i+2].is("(") {
				i = closes(all, i+2)
			}
			alias := found.table
			if i+1 < len(all) && all[i+1].name {
				i++
				alias = all[i].text
			}
			add(alias, found)
		}
	}
}

// isSelect tells a SELECT in brackets, or several, from tables in brackets.
func isSelect(all []word) bool {
	if len(all) < 2 {
		return false
	}
	if !all[1].is("(") {
		return all[1].is("select", "values", "with")
	}
	after := closes(all, 1) + 1
	return isSelect(all[1:]) && after < len(all) && all[after].is(")", "union", "intersect", "except", "order", "limit")
}

// origin says where a column of the SELECT is from.
func (s selection) origin(column int) db.Origin {
	item := s.items[column]
	size := len(item)
	if size != 3 && size != 5 || !item[0].name || !item[1].is(".") || !item[2].name || size == 5 && (!item[3].is(".") || !item[4].name) {
		return db.Origin{} // worked out
	}
	alias, name := item[size-3].text, item[size-1].text
	found := s.sources[alias]
	if len(found) == 0 {
		return db.Origin{}
	}
	// The table of a view goes by its own name here, so there may be two of them.
	first, certain := found[0], len(found) == 1
	if size == 5 {
		same := func(other source) bool {
			return other.inner == nil && other.namespace == first.namespace && other.table == first.table
		}
		if first.namespace != item[0].text || slices.ContainsFunc(found, func(other source) bool { return !same(other) }) {
			return db.Origin{}
		}
		origin := db.Origin{Namespace: first.namespace, Table: first.table, Column: name}
		if certain {
			origin.Source = alias
		}
		return origin
	}
	if first.inner == nil || !certain {
		return db.Origin{}
	}
	names := first.columns
	if names == nil {
		names = first.inner.names
	}
	at := slices.Index(names, name)
	if at < 0 || len(names) != len(first.inner.items) || slices.Contains(names[at+1:], name) {
		return db.Origin{}
	}
	origin := first.inner.origin(at)
	if origin.Source != "" {
		origin.Source = alias + "\x00" + origin.Source
	}
	return origin
}
