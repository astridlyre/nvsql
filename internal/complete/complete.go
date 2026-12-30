// Package complete works out which names fit at the cursor in a piece of SQL.
// It copes with unfinished statements, since those are the ones being typed.
package complete

import (
	"cmp"
	"slices"
	"strings"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/grid"
	"flat9.dev/nvsql/internal/match"
	"flat9.dev/nvsql/internal/sqltext"
)

// Kind is what a suggestion stands for.
type Kind string

const (
	Column    Kind = "column"
	Table     Kind = "table"
	View      Kind = "view"
	Alias     Kind = "alias" // a name given in the statement itself
	Namespace Kind = "database"
	Function  Kind = "function"
	Keyword   Kind = "keyword"
	Procedure Kind = "procedure"
	Event     Kind = "event"
	Join      Kind = "join"    // a whole condition, from a foreign key
	Snippet   Kind = "snippet" // Insert is in the notation of language servers
)

// Completions are the suggestions for one place, the best ones first.
type Completions struct {
	Replace int // how many bytes before the cursor they replace
	Items   []Item
}

// Item is one suggestion.
type Item struct {
	Kind   Kind
	Label  string // what to show
	Match  string // the name that the typed letters are compared with
	Insert string
	Detail string
}

// MaxItems is the most suggestions given at once. Typing on narrows them down.
const MaxItems = 200

const maxType = 30

// At returns the suggestions for the cursor, a byte offset in text.
func At(text string, cursor int, syntax sqltext.Syntax, schema db.Schema) Completions {
	text, cursor = innermost(text, min(max(cursor, 0), len(text)), syntax)
	before, after := sqltext.Around(text, cursor, syntax)
	left, inText := read(before, syntax)
	if inText {
		return Completions{}
	}
	typed := item{parts: []string{""}, meant: []string{""}, lastStart: len(before), end: len(before)}
	if n := len(left); n > 0 && left[n-1].end == len(before) && left[n-1].parts != nil {
		typed, left = left[n-1], left[:n-1]
	}
	if typed.quoted && !typed.open { // the name is finished
		return Completions{}
	}
	if n := len(left); n > 0 && left[n-1].symbol == "@" { // a variable
		return Completions{}
	}
	right, _ := read(after, syntax)
	statement := scan(slices.Concat(left, right), len(left))
	next := following(left, syntax.Phrases)
	if len(next) == 0 && statement.position == expression && typed.lastStart == len(before) && len(typed.parts) == 1 && endsValue(left, syntax) {
		return Completions{} // an operator or a clause comes next, not a name
	}

	first := typed
	if len(left) > 0 {
		first = left[0]
	}
	s := suggester{
		syntax: syntax, schema: schema, statement: statement, typed: typed,
		upper:    len(first.parts) > 0 && first.parts[0] != "" && first.parts[0] == strings.ToUpper(first.parts[0]),
		sameLine: !strings.HasSuffix(strings.TrimRight(before, " \t\r"), "\n"),
		closed:   typed.open && isClosed(text[cursor:], before[typed.lastStart], syntax),
		pattern:  match.Parse(strings.ToLower(typed.last())),
	}
	if statement.position == expression && len(typed.parts) == 1 && endsValue(left, syntax) {
		s.pattern = match.Pattern{} // more likely an operator or a clause
	}
	if casts(left) {
		if len(typed.parts) == 1 {
			s.words(Keyword, syntax.Types)
		}
		return Completions{Replace: len(before) - typed.lastStart, Items: s.best()}
	}
	// What is on the next lines may be another statement, still without its
	// semicolon. But when the line goes on, the snippet is filled in already.
	line, _, _ := strings.Cut(after, "\n")
	if rest, _ := read(line, syntax); len(rest) == 0 {
		s.snippets(paragraph(before, left), strings.HasPrefix(strings.TrimLeft(text[cursor:], " \t"), ";"))
	}
	s.joins()
	if len(next) > 0 {
		s.phrase(next)
	} else {
		s.suggest()
	}
	return Completions{Replace: len(before) - typed.lastStart, Items: s.best()}
}

// casts says whether a type comes next: after "::".
func casts(left []item) bool {
	n := len(left)
	return n > 1 && left[n-1].symbol == ":" && left[n-2].symbol == ":"
}

// innermost returns the text that the cursor is in, which may be a function written between
// dollars.
func innermost(text string, cursor int, syntax sqltext.Syntax) (string, int) {
	if !syntax.DollarQuotes {
		return text, cursor
	}
	for _, token := range sqltext.Tokens(text, syntax) {
		if token.End < cursor || token.Kind != sqltext.Quoted || text[token.Start] != '$' {
			continue
		}
		piece := text[token.Start:token.End]
		tag := 2 + strings.IndexByte(piece[1:], '$')
		end := len(piece)
		if !token.Open {
			end -= tag
		}
		before, _ := sqltext.Around(text, token.Start, syntax)
		at := cursor - token.Start
		if at < tag || at > end || !slices.Contains([]string{"create", "do"}, sqltext.FirstWord(before, syntax)) {
			break
		}
		return innermost(piece[tag:end], at-tag, syntax)
	}
	return text, cursor
}

// isClosed says whether the quote around the cursor has its end already.
func isClosed(rest string, open byte, syntax sqltext.Syntax) bool {
	for _, quote := range syntax.Quotes {
		if quote.Open == open {
			end := strings.IndexByte(rest, quote.Close)
			return end >= 0 && !strings.ContainsAny(rest[:end], " \t\r\n,;()")
		}
	}
	return false
}

// suggester gathers suggestions for one place.
type suggester struct {
	syntax    sqltext.Syntax
	schema    db.Schema
	statement statement
	typed     item          // the name under the cursor, up to the cursor
	upper     bool          // the statement is written in capitals
	sameLine  bool          // as whatever comes before the cursor
	closed    bool          // the name under the cursor is in quotes, both of them
	pattern   match.Pattern // for names that only contain what is typed; empty if they don't belong here
	items     []Item        // start with it
	loose     []looseItem   // only contain it
	finished  *Item         // is exactly that
}

// looseItem is a suggestion that doesn't start with what was typed.
type looseItem struct {
	Item
	rank match.Rank
}

// maxLoose is how many of them we compare. It is more than we give, because the
// best may be among the last.
const maxLoose = 2000

// looseFrom says how many letters it takes for each way to fit. The menu opens by
// itself, so a few letters must not bring up half of the names.
var looseFrom = map[match.Rank]int{match.Whole: 2, match.Start: 2, match.Part: 2, match.Initials: 2, match.Inside: 3}

// best returns what starts with the typed letters, and then the rest. The first
// one is selected. So if only the rest fits, a name that is finished comes before
// it, or accepting that would put in another one.
func (s *suggester) best() []Item {
	if s.finished != nil && len(s.items) == 0 && len(s.loose) > 0 {
		s.items = append(s.items, *s.finished)
	}
	slices.SortStableFunc(s.loose, func(a, b looseItem) int { return cmp.Compare(a.rank, b.rank) })
	for _, item := range s.loose[:min(len(s.loose), MaxItems-len(s.items))] {
		s.items = append(s.items, item.Item)
	}
	return s.items
}

func (s *suggester) suggest() {
	path, prefix := s.typed.parts[:len(s.typed.parts)-1], s.typed.parts[len(s.typed.parts)-1]
	switch {
	case s.statement.position == nowhere:
	case len(path) > 0:
		s.within(s.typed.meant[:len(path)])
	case s.statement.position == namespaces:
		s.namespaces("")
	case s.statement.position == tables:
		for _, source := range s.statement.withs {
			s.name(Alias, source.alias, "")
		}
		s.tables(s.schema.Current)
		s.implicit()
		s.namespaces(s.schema.Current)
	case s.statement.position == expression:
		s.columns(prefix)
		for _, source := range s.statement.sources {
			s.name(Alias, source.name(), "")
		}
		if len(s.statement.refused) > 0 && s.fits(excluded) {
			s.words(Alias, []string{excluded})
		}
		if prefix != "" {
			s.routines(Function, db.Function, s.schema.Current, false)
			s.words(Function, s.syntax.Functions)
			s.words(Keyword, s.syntax.Keywords)
		}
	case prefix != "": // keywords only
		s.words(Keyword, s.syntax.Keywords)
	}
}

// within suggests what comes after a name and a dot.
func (s *suggester) within(path []string) {
	last := path[len(path)-1]
	if len(path) == 1 && s.statement.position != tables {
		for _, source := range s.statement.sources {
			if strings.EqualFold(source.name(), last) {
				s.columnsOf(source)
				return
			}
		}
	}
	if len(path) == 1 && len(s.statement.refused) > 0 && strings.EqualFold(last, excluded) {
		s.columnsOf(s.statement.refused[0])
		return
	}
	namespace := s.schema.Current
	if len(path) > 1 {
		namespace = path[len(path)-2]
	}
	if table, ok := s.find(namespace, last); ok && s.statement.position != tables {
		for _, column := range table.Columns {
			s.name(Column, column.Name, detail(column, table.Name))
		}
		return
	}
	if len(path) == 1 {
		s.tables(last)
	}
}

// excluded is what a statement calls the row that it could not add.
const excluded = "excluded"

// find looks for a table with exactly that name first, as another may differ only in its
// capitals. Whatever is not in the current namespace may be in one that needs no mention.
func (s *suggester) find(namespace, name string) (db.Table, bool) {
	var similar, implicit db.Table
	for _, table := range s.schema.Tables {
		switch {
		case !strings.EqualFold(table.Name, name):
		case table.Namespace == namespace && table.Name == name:
			return table, true
		case strings.EqualFold(table.Namespace, namespace):
			if similar.Name == "" {
				similar = table
			}
		case namespace == s.schema.Current && slices.Contains(s.syntax.Implicit, table.Namespace):
			implicit = table
		}
	}
	found := similar
	if found.Name == "" {
		found = implicit
	}
	return found, found.Name != ""
}

// minImplicit is how many letters it takes for the tables of implicit namespaces, as there
// are many, and few people want them.
const minImplicit = 3

func (s *suggester) implicit() {
	if len(s.typed.last()) < minImplicit {
		return
	}
	for _, table := range s.schema.Tables {
		if slices.Contains(s.syntax.Implicit, table.Namespace) && table.Namespace != s.schema.Current && s.fits(table.Name) {
			s.name(tableKind(table), table.Name, table.Namespace)
		}
	}
}

func tableKind(table db.Table) Kind {
	if table.View {
		return View
	}
	return Table
}

// routines suggests functions or procedures. Several can share a name: with their arguments
// each is another one, without them they are all the same.
func (s *suggester) routines(kind Kind, wanted db.ObjectKind, namespace string, arguments bool) {
	seen := map[string]bool{}
	for _, object := range s.schema.Objects {
		if object.Kind != wanted || !strings.EqualFold(object.Namespace, namespace) {
			continue
		}
		name, types := object.Name, ""
		if at := strings.LastIndexByte(name, '('); s.syntax.Overloading && at > 0 {
			name, types = name[:at], name[at:]
		}
		if !arguments {
			if seen[name] {
				continue
			}
			seen[name] = true
			s.name(kind, name, "")
			continue
		}
		if s.may(name) && !s.typed.quoted {
			s.add(Item{Kind: kind, Label: grid.Clean(name + types), Match: name, Insert: s.quote(name) + types})
		}
	}
}

func (s *suggester) tables(namespace string) {
	for _, table := range s.schema.Tables {
		if strings.EqualFold(table.Namespace, namespace) {
			s.name(tableKind(table), table.Name, "")
		}
	}
}

func (s *suggester) namespaces(except string) {
	seen := map[string]bool{except: true, "": true}
	for _, table := range s.schema.Tables {
		if !seen[table.Namespace] {
			seen[table.Namespace] = true
			s.name(Kind(cmp.Or(s.syntax.Namespace, string(Namespace))), table.Namespace, "")
		}
	}
}

// resolved returns the table that a statement means. It is empty if there is no
// such table.
func (s *suggester) resolved(source source) db.Table {
	if len(source.path) == 0 {
		return db.Table{Name: source.alias, Columns: source.columns}
	}
	last := source.path[len(source.path)-1]
	if len(source.path) == 1 {
		for _, with := range s.statement.withs {
			if strings.EqualFold(with.alias, last) {
				return db.Table{Name: with.alias, Columns: with.columns}
			}
		}
	}
	namespace := s.schema.Current
	if len(source.path) > 1 {
		namespace = source.path[len(source.path)-2]
	}
	table, _ := s.find(namespace, last)
	return table
}

func (s *suggester) columnsOf(source source) {
	table := s.resolved(source)
	for _, column := range table.Columns {
		s.name(Column, column.Name, detail(column, table.Name))
	}
}

// columns suggests the columns of every table in the statement. Those that
// several tables have need the table's name in front.
func (s *suggester) columns(prefix string) {
	if len(s.statement.sources) == 0 {
		if prefix != "" {
			s.anyColumn()
		}
		return
	}
	count := map[string]int{}
	for _, source := range s.statement.sources {
		for _, column := range s.resolved(source).Columns {
			count[strings.ToLower(column.Name)]++
		}
	}
	for _, source := range s.statement.sources {
		table := s.resolved(source)
		for _, column := range table.Columns {
			if count[strings.ToLower(column.Name)] == 1 {
				s.name(Column, column.Name, detail(column, table.Name))
			} else if !s.typed.quoted {
				s.add(Item{
					Kind: Column, Label: grid.Clean(source.name() + "." + column.Name), Match: column.Name,
					Insert: s.quote(source.name()) + "." + s.quote(column.Name), Detail: detail(column, table.Name),
				})
			}
		}
	}
}

// anyColumn is for when the tables are not typed yet.
func (s *suggester) anyColumn() {
	seen := map[string]bool{}
	for _, table := range s.schema.Tables {
		if table.Namespace != s.schema.Current {
			continue
		}
		for _, column := range table.Columns {
			if !seen[column.Name] && s.may(column.Name) {
				seen[column.Name] = true
				s.name(Column, column.Name, detail(column, table.Name))
			}
		}
		if len(s.items) == MaxItems {
			return
		}
	}
}

func detail(column db.Column, table string) string {
	if column.Type == "" {
		return grid.Clean(table)
	}
	return grid.Clean(shorten(column.Type, maxType) + " · " + table)
}

// shorten is for types: an enum lists all its values.
func shorten(text string, length int) string {
	if runes := []rune(text); len(runes) > length {
		return string(runes[:length-1]) + "…"
	}
	return text
}

// name suggests a name, in quotes if it needs them or has one already.
func (s *suggester) name(kind Kind, name, detail string) {
	if !s.may(name) {
		return
	}
	item := Item{Kind: kind, Label: grid.Clean(name), Match: name, Insert: s.quote(name), Detail: detail}
	if s.typed.quoted {
		quote := s.typed.quote
		item.Match = string(quote.Open) + name
		item.Insert = quote.Around(name)
		if s.closed {
			item.Insert = item.Insert[:len(item.Insert)-1]
		}
	}
	s.add(item)
}

func (s *suggester) words(kind Kind, words []string) {
	if s.typed.quoted {
		return
	}
	for _, word := range words {
		if s.upper {
			word = strings.ToUpper(word)
		}
		if s.fits(word) && !slices.ContainsFunc(s.items, func(i Item) bool { return i.Insert == word }) { // or a column is called so
			s.add(Item{Kind: kind, Label: word, Match: word, Insert: word})
		}
	}
}

// add leaves out what is there already: a menu with only that would be in the
// way.
func (s *suggester) add(item Item) {
	name := strings.TrimPrefix(item.Match, s.typed.opening())
	if item.Insert == s.typed.last() {
		s.finished = &item
		return
	}
	if s.fits(name) {
		if len(s.items) < MaxItems {
			s.items = append(s.items, item)
		}
		return
	}
	if rank, ok := s.contains(name); ok {
		s.loose = append(s.loose, looseItem{item, rank})
	}
}

// may says whether a name is worth a suggestion, while there is room.
func (s *suggester) may(name string) bool {
	if s.fits(name) {
		return true
	}
	_, ok := s.contains(name)
	return ok
}

// contains says how well a name fits that doesn't start with what was typed.
func (s *suggester) contains(name string) (match.Rank, bool) {
	if s.pattern.Empty() || len(s.loose) >= maxLoose {
		return 0, false
	}
	rank, ok := s.pattern.Rank(name)
	return rank, ok && len(s.typed.last()) >= looseFrom[rank]
}

func (s *suggester) fits(name string) bool {
	prefix := s.typed.last()
	return name != "" && len(name) >= len(prefix) && strings.EqualFold(name[:len(prefix)], prefix)
}

func (s *suggester) quote(name string) string {
	reserved := s.syntax.Reserved
	if len(reserved) == 0 {
		reserved = s.syntax.Keywords
	}
	small := strings.ToLower(name)
	if isPlain(name) && !slices.Contains(reserved, small) && (name == small || !s.syntax.SmallNames) {
		return name
	}
	return s.syntax.Quoted(name)
}

func isPlain(name string) bool {
	for i, r := range name {
		letter := r == '_' || 'a' <= r|0x20 && r|0x20 <= 'z'
		if !letter && (i == 0 || r < '0' || r > '9') {
			return false
		}
	}
	return true
}
