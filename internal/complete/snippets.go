package complete

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/grid"
	"flat9.dev/nvsql/internal/sqltext"
)

// maxLabel is as much of a snippet as the menu shows.
const maxLabel = 40

// maxSnippets leaves room for the names, which come after the snippets.
const maxSnippets = MaxItems / 2

// field is anything in a snippet that isn't SQL yet.
var field = regexp.MustCompile(`<\w+>`)

// blankLine separates statements for people, if not for databases.
var blankLine = regexp.MustCompile(`\n[ \t\r]*\n`)

// paragraph returns the items after the last blank line of the text they are from.
func paragraph(text string, items []item) []item {
	start := 0
	if places := blankLine.FindAllStringIndex(text, -1); len(places) > 0 {
		start = places[len(places)-1][1]
	}
	first := slices.IndexFunc(items, func(it item) bool { return it.end > start })
	if first < 0 {
		return nil
	}
	return items[first:]
}

// snippets suggests pieces of SQL that go on from the items before the cursor.
// ended says that there is a semicolon already.
func (s *suggester) snippets(before []item, ended bool) {
	if !s.typed.quoted {
		s.snippetsFor(before, s.typed, false, ended)
	}
	// After a space the name is finished, and only the rest is missing.
	if n := len(before); n > 0 && before[n-1].parts != nil && len(s.typed.parts) == 1 && s.typed.parts[0] == "" && s.sameLine {
		s.snippetsFor(before[:n-1], before[n-1], true, ended)
	}
}

// snippetsFor suggests the snippets that start with a name. If that is
// finished, they leave it out.
func (s *suggester) snippetsFor(before []item, name item, finished, ended bool) {
	path, typed := name.parts[:len(name.parts)-1], name.parts[len(name.parts)-1]
	namespace := s.schema.Current
	if len(path) > 0 {
		namespace = path[len(path)-1]
	}
	for _, snippet := range s.syntax.Snippets {
		next := following(before, snippet.After)
		if ended {
			snippet.Text = strings.TrimSuffix(snippet.Text, ";")
		}
		if finished {
			snippet.Text = strings.TrimSpace(field.ReplaceAllStringFunc(snippet.Text, withoutName))
		}
		if slices.Contains(next, "<new>") {
			s.fill(snippet, db.Table{Name: typed})
		}
		if !slices.Contains(next, "<table>") {
			continue
		}
		for _, table := range s.schema.Tables {
			fits := s.fits(table.Name)
			if finished {
				fits = strings.EqualFold(table.Name, typed)
			}
			if !table.View && len(s.items) < maxSnippets && fits && strings.EqualFold(table.Namespace, namespace) {
				s.fill(snippet, table)
			}
		}
	}
}

func withoutName(field string) string {
	if field == "<table>" || field == "<new>" {
		return ""
	}
	return field
}

// fill suggests a snippet with the names of a table filled in.
func (s *suggester) fill(snippet sqltext.Snippet, table db.Table) {
	var given []string
	for _, column := range table.Columns {
		if !column.Filled {
			given = append(given, column.Name)
		}
	}
	if strings.Contains(snippet.Text, "<columns>") && len(given) == 0 {
		return
	}
	var shown, inserted strings.Builder
	write := func(text string) {
		shown.WriteString(text)
		inserted.WriteString(escape(text))
	}
	fields := 0
	ask := func(name string) {
		fields++
		shown.WriteString("<" + name + ">")
		fmt.Fprintf(&inserted, "${%d:%s}", fields, escape("<"+name+">"))
	}
	list := func(each func(name string)) {
		for i, name := range given {
			if i > 0 {
				write(", ")
			}
			each(name)
		}
	}
	at := 0
	for _, place := range field.FindAllStringIndex(snippet.Text, -1) {
		write(s.cased(snippet.Text[at:place[0]]))
		at = place[1]
		switch name := snippet.Text[place[0]:place[1]]; {
		case name == "<columns>":
			list(func(name string) { write(s.quote(name)) })
		case name == "<values>":
			list(ask)
		case name == "<new>" && table.Name == "":
			ask("name")
		case name == "<table>", name == "<new>":
			write(s.quote(table.Name))
		default:
			ask(strings.Trim(name, "<>"))
		}
	}
	write(s.cased(snippet.Text[at:]))

	match := table.Name
	if !isSlot(snippet.Text) { // the name is there already
		match = strings.Fields(shown.String())[0]
	}
	label, _, more := strings.Cut(shown.String(), "\n")
	label = shorten(label, maxLabel)
	if more {
		label = strings.TrimSuffix(label, "…") + " …"
	}
	s.add(Item{Kind: Snippet, Label: grid.Clean(label), Match: cmp.Or(match, "name"), Insert: inserted.String() + "$0"})
}

func (s *suggester) cased(text string) string {
	if s.upper {
		return strings.ToUpper(text)
	}
	return text
}

// escape keeps the signs that mean something in a snippet from doing so.
func escape(text string) string { return escapes.Replace(text) }

var escapes = strings.NewReplacer(`\`, `\\`, `$`, `\$`, `}`, `\}`)
