package complete

import (
	"slices"
	"strings"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/sqltext"
)

// item is a name, with its parts between the dots, or a symbol.
type item struct {
	parts  []string // as they are written
	meant  []string // what the database makes of them
	symbol string
	end    int // where it ends in the text

	// About the last part:
	lastStart int
	quoted    bool
	open      bool // its quote has no end yet
	quote     sqltext.Quote
}

// word returns a plain word in lower case, or "" for anything else.
func (i item) word() string {
	if len(i.parts) == 1 && !i.quoted {
		return strings.ToLower(i.parts[0])
	}
	return ""
}

// last is the part after the last dot, which gets replaced.
func (i item) last() string { return i.parts[len(i.parts)-1] }

func (i item) opening() string {
	if i.quoted {
		return string(i.quote.Open)
	}
	return ""
}

// read splits SQL into names and symbols. It also says whether the end of the
// text is inside a comment or a text, where no names belong.
func read(text string, syntax sqltext.Syntax) (items []item, inText bool) {
	for _, token := range sqltext.Tokens(text, syntax) {
		piece := text[token.Start:token.End]
		atEnd := token.End == len(text)
		quote, isName := nameQuote(piece, syntax)
		switch {
		case token.Kind == sqltext.Blank:
		case token.Kind == sqltext.Comment, token.Kind == sqltext.Live:
			if atEnd && (token.Open || !strings.HasPrefix(piece, "/*")) {
				return items, true
			}
		case token.Kind == sqltext.Quoted && isName:
			name := piece[1:]
			if !token.Open {
				name = name[:len(name)-1]
			}
			last := joinable(items, token.Start)
			switch {
			case last == nil:
				items = append(items, item{parts: []string{name}, meant: []string{name}, lastStart: token.Start})
				last = &items[len(items)-1]
			case last.quoted: // a doubled quote stands for one
				last.extend(string(quote.Close)+name, string(quote.Close)+name)
			default:
				last.extend(name, name)
				last.lastStart = token.Start
			}
			last.quoted, last.open, last.quote, last.end = true, token.Open, quote, token.End
		case token.Kind == sqltext.Quoted:
			if atEnd && token.Open {
				return items, true
			}
			items = append(items, item{symbol: "text", end: token.End})
		case token.Kind == sqltext.Word && piece[0] >= '0' && piece[0] <= '9':
			items = append(items, item{symbol: "number", end: token.End})
			if atEnd {
				return items, true
			}
		case token.Kind == sqltext.Word:
			parts := strings.Split(piece, ".")
			meant := parts
			if syntax.SmallNames {
				meant = strings.Split(strings.ToLower(piece), ".")
			}
			last := joinable(items, token.Start)
			if last == nil {
				items = append(items, item{parts: parts, meant: slices.Clone(meant)})
				last = &items[len(items)-1]
			} else {
				last.extend(parts[0], meant[0])
				last.parts, last.meant = append(last.parts, parts[1:]...), append(last.meant, meant[1:]...)
			}
			last.quoted, last.open, last.end = false, false, token.End
			last.lastStart = token.End - len(parts[len(parts)-1])
		default:
			items = append(items, item{symbol: piece, end: token.End})
		}
	}
	return items, false
}

// extend adds to the last part.
func (i *item) extend(written, meant string) {
	i.parts[len(i.parts)-1] += written
	i.meant[len(i.meant)-1] += meant
}

// joinable returns the last item if it is a name that goes on at a position.
func joinable(items []item, at int) *item {
	if len(items) == 0 || items[len(items)-1].end != at || items[len(items)-1].parts == nil {
		return nil
	}
	return &items[len(items)-1]
}

func nameQuote(piece string, syntax sqltext.Syntax) (sqltext.Quote, bool) {
	for _, quote := range syntax.Quotes {
		if piece[0] == quote.Open {
			return quote, quote.Names
		}
	}
	return sqltext.Quote{}, false
}

// values are the keywords that can end a value, or stand for one.
var values = []string{"null", "true", "false", "end", "asc", "desc"}

// endsValue says whether the last item completes a value, so that no other can
// follow it directly.
func endsValue(items []item, syntax sqltext.Syntax) bool {
	if len(items) == 0 {
		return false
	}
	last, before := items[len(items)-1], items[:len(items)-1]
	switch word := last.word(); {
	case last.symbol == "*": // all columns, or times
		return !endsValue(before, syntax)
	case last.parts == nil:
		return slices.Contains([]string{"text", "number", ")"}, last.symbol)
	default:
		return word == "" || slices.Contains(values, word) || !slices.Contains(syntax.Keywords, word)
	}
}

// position is what can come at the cursor.
type position uint8

const (
	expression position = iota // columns, functions and so on
	keywords                   // the next clause, or the start of a statement
	tables
	namespaces
	nowhere // a new name, which only the user knows
)

// source is something with rows that the statement mentions.
type source struct {
	path    []string    // its name; empty for a subquery
	alias   string      // what the statement calls it, if not by its name
	columns []db.Column // only for WITH
}

func (s source) name() string {
	if s.alias != "" || len(s.path) == 0 {
		return s.alias
	}
	return s.path[len(s.path)-1]
}

// statement is what we make of the text around the cursor.
type statement struct {
	position position
	calls    bool // it begins with CALL
	sources  []source
	withs    []source
	refused  []source // the table that EXCLUDED has the columns of, after ON CONFLICT
	joining  []source // right after ON: the tables it can be about, the joined one last
}

// isWith says whether a name is one that WITH gives.
func (s statement) isWith(path []string) bool {
	return len(path) == 1 && slices.ContainsFunc(s.withs, func(with source) bool { return strings.EqualFold(with.alias, path[0]) })
}

// follows says what comes after a word, as far as that differs from an
// expression.
var follows = map[string]position{
	"from": tables, "join": tables, "straight_join": tables, "update": tables, "into": tables, "table": tables, "references": tables,
	"left": keywords, "right": keywords, "inner": keywords, "outer": keywords, "cross": keywords, "full": keywords, "natural": keywords,
	"as": nowhere,
}

// leads does the same for the first word of a statement.
var leads = map[string]position{"describe": tables, "desc": tables, "truncate": tables, "use": namespaces}

var (
	// skipped may stand between a word like TABLE and the name.
	skipped = []string{"if", "not", "exists", "only", "ignore", "low_priority", "quick", "lateral"}
	// listed start a list of tables, where a comma leads to another one.
	listed = []string{"from", "update"}
	// clauses are the words that end such a list. The others in reserved
	// don't, but can't be an alias either.
	clauses  = []string{"where", "group", "order", "having", "limit", "union", "except", "intersect", "select", "set", "values", "value", "window", "into", "for", "returning"}
	reserved = slices.Concat(clauses, []string{"on", "using", "use", "force", "partition", "when", "and", "or"})
)

// place is where in a statement we are, for one level of parentheses.
type place struct {
	position position
	inList   bool  // in a list of tables
	named    bool  // a table was just named, so an alias may follow
	sources  []int // the tables of this SELECT so far, among those of the statement
}

// scan reads a statement and finds out about the position before items[at].
func scan(items []item, at int) statement {
	found := statement{withs: findWiths(items), calls: len(items) > 0 && items[0].word() == "call"}
	now := place{position: keywords}
	var outer []place
	previous := ""
	var joining []int
	arrive := func() {
		found.position = now.position
		if previous == "on" {
			joining = now.sources
		}
	}
	for i, it := range items {
		if i == at {
			arrive()
		}
		word := it.word()
		next, special := follows[word]
		if lead, ok := leads[word]; ok && i == 0 {
			next, special = lead, true
		}
		if word == "update" && slices.Contains([]string{"key", "for", "on"}, previous) {
			next = expression // ON DUPLICATE KEY UPDATE and the like
		}
		if word == "using" && slices.Contains([]string{"merge", "delete"}, items[0].word()) && len(outer) == 0 && len(found.sources) == 1 {
			next, special = tables, true
		}
		if word == "conflict" && previous == "on" && len(found.sources) > 0 {
			found.refused = found.sources[:1:1]
		}
		switch {
		case it.symbol == "(":
			outer = append(outer, now)
			now = place{}
		case it.symbol == ")" && len(outer) > 0:
			now, outer = outer[len(outer)-1], outer[:len(outer)-1]
			if now.position == tables { // that was a subquery
				now.sources = append(now.sources, len(found.sources))
				found.sources = append(found.sources, source{})
				now.position, now.named = keywords, true
			}
		case it.symbol == "," && now.inList:
			now.position, now.named = tables, false
		case it.parts == nil:
			now.position, now.named = expression, false
		case word == "as" && now.named:
			now.position = nowhere
		case now.position == tables && slices.Contains(skipped, word):
		case special:
			if slices.Contains(clauses, word) {
				now.inList = false
			}
			now.position, now.named = next, false
			now.inList = now.inList || slices.Contains(listed, word) && next == tables
		case slices.Contains(reserved, word):
			now.position, now.named = expression, false
			now.inList = now.inList && !slices.Contains(clauses, word)
			if word == "select" { // also after UNION
				now.sources = nil
			}
		case now.position == tables:
			now.sources = append(now.sources, len(found.sources))
			found.sources = append(found.sources, source{path: it.meant})
			now.position, now.named = keywords, true
		case now.named:
			found.sources[len(found.sources)-1].alias = it.meant[len(it.meant)-1]
			now.position, now.named = keywords, false
		default:
			now.position = expression
		}
		previous = word
	}
	if at >= len(items) {
		arrive()
	}
	for _, i := range joining {
		found.joining = append(found.joining, found.sources[i])
	}
	// A subquery without a name can't be referred to.
	found.sources = slices.DeleteFunc(found.sources, func(s source) bool { return s.name() == "" })
	return found
}

// findWiths returns the names that WITH gives to queries: "a AS (" and
// "a (x, y) AS (".
func findWiths(items []item) []source {
	if !slices.ContainsFunc(items, func(i item) bool { return i.word() == "with" }) {
		return nil
	}
	var found []source
	for i, it := range items {
		if it.parts == nil {
			continue
		}
		rest := items[i+1:]
		var columns []db.Column
		if len(rest) > 0 && rest[0].symbol == "(" {
			end := slices.IndexFunc(rest, func(i item) bool { return i.symbol == ")" })
			if end < 0 {
				continue
			}
			for _, column := range rest[1:end] {
				if column.parts != nil {
					columns = append(columns, db.Column{Name: column.meant[0]})
				}
			}
			rest = rest[end+1:]
		}
		if len(rest) > 1 && rest[0].word() == "as" && rest[1].symbol == "(" {
			found = append(found, source{alias: it.meant[len(it.meant)-1], columns: columns})
		}
	}
	return found
}
