package sqltext

import (
	"slices"
	"strings"
)

// Mistake is what a database tells about an error in a statement.
type Mistake struct {
	Message string // short, or "" if there is only the error itself
	// Found says that At is known: a byte offset into the statement, or its
	// length if something is missing at the end.
	Found bool
	At    int
	// Name is what the error is about, without quotes. A database may put its
	// own name before that of a table.
	Name   string
	Clause Clause // where the name is, if known
	Owner  bool   // Name may also be the start of a longer one, as in name.column
}

// Clause is a part of a statement.
type Clause string

const (
	Tables   Clause = "tables" // after FROM, JOIN, UPDATE and so on
	Fields   Clause = "fields" // after SELECT and SET, and the columns of an INSERT
	Filter   Clause = "where"
	Joining  Clause = "on"
	Grouping Clause = "group by"
	Having   Clause = "having"
	Ordering Clause = "order by"
)

// clauses are the words that begin one.
var clauses = map[string]Clause{
	"select": Fields, "set": Fields, "values": Fields,
	"from": Tables, "join": Tables, "update": Tables, "into": Tables, "table": Tables, "call": Tables,
	"where": Filter, "on": Joining, "group": Grouping, "having": Having, "order": Ordering,
}

// mention is a name in a statement, or anything else that could be one.
type mention struct {
	start, end int
	owner      int    // the end of its first part, if there are more
	text       string // without quotes
	clause     Clause
	query      int // tells the queries within a statement apart
}

// Locate finds the words that a mistake is about, at most up to the end of their
// line. If it isn't sure, both offsets are those of the first word.
func Locate(statement string, mistake Mistake, syntax Syntax) (start, end int) {
	tokens := Tokens(statement, syntax)
	code := slices.DeleteFunc(slices.Clone(tokens), func(t Token) bool { return t.Kind == Blank || t.Kind == Comment })
	if len(code) == 0 {
		return 0, 0
	}
	all := mentions(statement, code, syntax)
	line := func(start, end int) (int, int) {
		first, _, _ := strings.Cut(statement[start:end], "\n")
		return start, start + len(first)
	}
	if mistake.Found && mistake.At >= 0 && mistake.At <= len(statement) {
		for _, m := range all {
			if m.start <= mistake.At && mistake.At < m.end {
				return line(m.start, m.end)
			}
		}
		at := code[len(code)-1] // for what is missing at the end
		for _, t := range slices.Backward(code) {
			if mistake.At < t.End {
				at = t
			}
		}
		return line(at.Start, at.End)
	}
	if m, ok := named(all, mistake); ok {
		if mistake.Owner && m.owner > 0 && !strings.EqualFold(m.text, mistake.Name) {
			return line(m.start, m.owner)
		}
		return line(m.start, m.end)
	}
	return code[0].Start, code[0].Start
}

// named picks the mention that a mistake is about, unless it could as well be
// another one.
func named(all []mention, mistake Mistake) (mention, bool) {
	if mistake.Name == "" {
		return mention{}, false
	}
	for _, fits := range []func(text string) bool{
		func(text string) bool { return strings.EqualFold(text, mistake.Name) },
		func(text string) bool { // the database put its own name before it
			before := len(mistake.Name) - len(text) - 1
			return text != "" && before > 0 && mistake.Name[before] == '.' && strings.EqualFold(mistake.Name[before+1:], text)
		},
		func(text string) bool {
			n := len(mistake.Name)
			return mistake.Owner && len(text) > n && text[n] == '.' && strings.EqualFold(text[:n], mistake.Name)
		},
	} {
		found := slices.DeleteFunc(slices.Clone(all), func(m mention) bool { return !fits(m.text) })
		there := slices.DeleteFunc(slices.Clone(found), func(m mention) bool { return m.clause != mistake.Clause })
		if len(there) > 0 {
			found = there
		}
		if len(found) == 0 {
			continue
		}
		// What is missing is missing everywhere. But a column that one query
		// lacks can be fine in another.
		other := slices.ContainsFunc(found, func(m mention) bool { return m.query != found[0].query || m.clause != found[0].clause })
		return found[0], !other || mistake.Clause == Tables
	}
	return mention{}, false
}

// mentions lists the names in a statement, without those that it gives to
// something itself, as in "id AS name" and "id name".
func mentions(statement string, code []Token, syntax Syntax) []mention {
	type level struct {
		clause Clause
		query  int
	}
	var (
		found    []mention
		outside  []level // of the parentheses we are in
		now      level
		queries  int
		previous string // the token before, in lower case
		named    bool   // whether what comes before can be given a name
		into     bool   // whether the columns of an INSERT may follow
	)
	for i := 0; i < len(code); i++ {
		t := code[i]
		text := strings.ToLower(statement[t.Start:t.End])
		isName := t.Kind == Word || t.Kind == Quoted && nameQuote(statement[t.Start], syntax)
		switch {
		case text == "(":
			outside = append(outside, now)
			if into {
				now.clause = Fields
			}
			into, named = false, false
		case text == ")":
			if len(outside) > 0 {
				now, outside = outside[len(outside)-1], outside[:len(outside)-1]
			}
			named = true
		case !isName:
			named = t.Kind == Quoted
		case t.Kind == Word && keyword(text, syntax):
			if clause, ok := clauses[text]; ok {
				now.clause = clause
				if text == "update" && previous == "key" { // ON DUPLICATE KEY UPDATE
					now.clause = Fields
					queries++ // these may differ from the columns of a SELECT
					now.query = queries
				}
			}
			if text == "select" {
				queries++
				now.query = queries
			}
			into = text == "into"
			named = text == "end"
		default:
			m := mention{start: t.Start, end: t.End, text: unquoted(statement, t, syntax), clause: now.clause, query: now.query}
			if owner, _, more := strings.Cut(text, "."); more && t.Kind == Word {
				m.owner = t.Start + len(owner)
			}
			for i+1 < len(code) && code[i+1].Start == m.end && (code[i+1].Kind == Word || code[i+1].Kind == Quoted && nameQuote(statement[m.end], syntax)) {
				i++
				piece := unquoted(statement, code[i], syntax)
				if code[i].Kind == Quoted && statement[m.end-1] == statement[m.end] {
					piece = statement[m.end:m.end+1] + piece // a doubled quote stands for one
				} else if m.owner == 0 {
					m.owner = m.end
				}
				m.text, m.end = m.text+piece, code[i].End
			}
			if !named && previous != "as" {
				found = append(found, m)
			}
			named = true
		}
		previous = text
	}
	return found
}

func keyword(text string, syntax Syntax) bool {
	_, known := clauses[text]
	return known || slices.ContainsFunc(syntax.Keywords, func(k string) bool { return strings.EqualFold(k, text) })
}

// unquoted returns a word, or what is between the quotes of a name.
func unquoted(statement string, t Token, syntax Syntax) string {
	text := statement[t.Start:t.End]
	if t.Kind != Quoted {
		return text
	}
	if t.Open {
		return text[1:]
	}
	return text[1 : len(text)-1]
}
