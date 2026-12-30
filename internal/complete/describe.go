package complete

import (
	"fmt"
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/grid"
	"flat9.dev/nvsql/internal/sqltext"
)

// maxDescribed is the longest type in a description.
const maxDescribed = 60

// Describe tells about the table or column under the cursor, a byte offset in
// text. It returns "" for anything else.
func Describe(text string, cursor int, syntax sqltext.Syntax, schema db.Schema) string {
	text, cursor = innermost(text, min(max(cursor, 0), len(text)), syntax)
	end := endOfName(text, cursor, syntax)
	if end < 0 {
		return ""
	}
	before, after := sqltext.Around(text, end, syntax)
	left, inText := read(before, syntax)
	at := len(left) - 1
	if inText || at < 0 || left[at].parts == nil {
		return ""
	}
	right, _ := read(after, syntax)
	s := suggester{syntax: syntax, schema: schema, statement: scan(slices.Concat(left, right), at), typed: left[at]}
	return s.describe()
}

// endOfName returns where the part of a name under the cursor ends, or -1.
func endOfName(text string, cursor int, syntax sqltext.Syntax) int {
	for _, token := range sqltext.Tokens(text, syntax) {
		if cursor < token.Start || cursor >= token.End {
			continue
		}
		piece := text[token.Start:token.End]
		_, isName := nameQuote(piece, syntax)
		switch {
		case token.Kind == sqltext.Quoted && isName:
			return token.End
		case token.Kind != sqltext.Word:
			return -1
		}
		if dot := strings.IndexByte(text[cursor:token.End], '.'); dot >= 0 {
			return cursor + dot
		}
		return token.End
	}
	return -1
}

func (s *suggester) describe() string {
	name, path := s.typed.meant[len(s.typed.meant)-1], s.typed.meant[:len(s.typed.meant)-1]
	if s.statement.position == tables {
		return s.describeTable(source{path: s.typed.meant})
	}
	if len(path) > 0 {
		return s.describeColumn(name, s.owners(path))
	}
	for _, source := range s.statement.sources {
		if strings.EqualFold(source.name(), name) {
			return s.describeTable(source)
		}
	}
	return s.describeColumn(name, s.statement.sources)
}

// owners returns what the names in front of a column stand for.
func (s *suggester) owners(path []string) []source {
	for _, known := range s.statement.sources {
		if strings.EqualFold(known.name(), path[len(path)-1]) {
			return []source{known}
		}
	}
	if len(s.statement.refused) > 0 && strings.EqualFold(path[len(path)-1], excluded) {
		return s.statement.refused
	}
	return []source{{path: path}}
}

func (s *suggester) describeTable(source source) string {
	table := s.resolved(source)
	if table.Name == "" {
		return ""
	}
	kind := string(table.Object().Kind)
	if _, ok := s.find(table.Namespace, table.Name); !ok {
		kind = "from this statement"
	}
	count := fmt.Sprintf("%d columns", len(table.Columns))
	if len(table.Columns) == 1 {
		count = "1 column"
	}
	heading := grid.Clean(s.fullName(table)) + " · " + kind + " · " + count
	return strings.TrimSpace(heading + "\n\n" + aligned(table.Columns))
}

// describeColumn has a line for each table with that column.
func (s *suggester) describeColumn(name string, sources []source) string {
	var found []db.Column
	for _, owner := range sources {
		table := s.resolved(owner)
		for _, column := range table.Columns {
			if strings.EqualFold(column.Name, name) {
				found = append(found, db.Column{Name: s.fullName(table) + "." + column.Name, Type: column.Type})
			}
		}
	}
	return aligned(found)
}

// fullName has the namespace in front, unless it is the current one.
func (s *suggester) fullName(table db.Table) string {
	if table.Namespace == "" || table.Namespace == s.schema.Current {
		return table.Name
	}
	return table.Namespace + "." + table.Name
}

// aligned writes a line for each column, with the types below each other.
func aligned(columns []db.Column) string {
	width := 0
	for _, column := range columns {
		width = max(width, ansi.StringWidth(grid.Clean(column.Name)))
	}
	lines := make([]string, len(columns))
	for i, column := range columns {
		name := grid.Clean(column.Name)
		gap := strings.Repeat(" ", width-ansi.StringWidth(name)+2)
		lines[i] = strings.TrimRight(name+gap+grid.Clean(shorten(column.Type, maxDescribed)), " ")
	}
	return strings.Join(lines, "\n")
}
