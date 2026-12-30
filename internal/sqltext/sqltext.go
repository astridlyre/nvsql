// Package sqltext finds statements in SQL text. What counts as a quote or a
// comment differs between databases, so each adapter describes that as data.
package sqltext

import (
	"cmp"
	"slices"
	"strings"
)

// Syntax describes how a database writes the parts of SQL that can hide a
// semicolon.
type Syntax struct {
	Quotes       []Quote
	LineComments []LineComment
	// DollarQuotes allows texts such as $$it's$$ and $tag$ … $tag$.
	DollarQuotes bool
	// NestedComments allows /* a /* comment */ in another */.
	NestedComments bool
	// LiveComment starts a comment that the database runs, such as "/*!". It
	// ends like any other. Empty if there are none.
	LiveComment string
	// Compound are the things that CREATE makes out of other statements, such
	// as "procedure". Semicolons between their BEGIN and END don't count.
	Compound []string
	// DelimiterCommand allows lines like "DELIMITER //", which change what
	// ends a statement.
	DelimiterCommand bool

	Keywords []string // suggested
	// Reserved are the words that need quotes as a name. Without any, all Keywords do.
	Reserved []string
	// SmallNames says that names without quotes are read in small letters, so that one
	// with capitals needs them.
	SmallNames bool
	Types      []string // suggested after ::
	Functions  []string // suggested
	// Overloading says that several routines can share a name. Lists then have the types
	// of the arguments behind it.
	Overloading bool
	// Implicit are namespaces whose tables need no prefix, besides the current one.
	Implicit []string
	// Namespace is what those are called, if not "database".
	Namespace string
	// Phrases are the words that follow each other, such as "show create table
	// <table>". The names in Slots stand for what the user has to name. A phrase
	// that starts with "..." can be anywhere in a statement, others only at its
	// start.
	Phrases  []string
	Snippets []Snippet
	// Reshaping are the statements that can change which tables and columns
	// there are, or which database is the current one.
	Reshaping []string
	// Reading are the statements that change nothing, by their first word or
	// two, each with the words that make an exception of it.
	Reading map[string][]string
	// BackslashVaries says that a setting of the server, which we don't know, can keep
	// a backslash from escaping anything.
	BackslashVaries bool
	// Secret are parts of words that come with a password.
	Secret []string
	// Browse reads all rows of <table>, in whatever order is quickest. It ends
	// so that a WHERE can follow.
	Browse string
	// Bytes writes a binary value, with its bytes as <hex>.
	Bytes string
	// Explained are the statements that have a plan, by their first word.
	Explained []string
	// Measured are those that can also run to see how the plan works out.
	Measured []string
	// MeasuresSafely says that nothing can change meanwhile, whatever a function does.
	MeasuresSafely bool
	// Traced are those whose columns can be followed back to a table.
	Traced []string
	// TracesUnrun says that the database does so without working out any part of them.
	TracesUnrun bool
	// Familiar are the other functions that change nothing, and words that can
	// stand before a bracket. They are not suggested.
	Familiar []string
}

// Snippet is a piece of SQL to fill in.
type Snippet struct {
	After []string // the words it follows, ending in <table> or <new>, which it replaces
	// Text can use these: <table> or <new> is the name, <columns> are those of
	// the table that the user has to give, and <values> a field for each. All
	// other words in <> are fields. One left empty stays as it is written here,
	// so that no database takes it for SQL.
	Text string
}

// Slots are what a phrase can have in the place of a name. <new> is for a name
// that doesn't exist yet.
var Slots = []string{"<table>", "<view>", "<matview>", "<function>", "<procedure>", "<event>", "<database>", "<new>"}

// Quote is a pair of characters around a text or a name.
type Quote struct {
	Open, Close byte
	// Prefix are letters that belong to it, in either case, such as the "e" of E'\n'.
	// They also count for a text on a line below, which continues this one.
	Prefix    string
	Backslash bool // a backslash escapes the next character
	Names     bool // it can go around a name
}

// LineComment starts a comment that ends with the line.
type LineComment struct {
	Start      string
	NeedsSpace bool // only counts when followed by a space or the end
	Return     bool // a carriage return ends it as well
}

// span is a statement's place in a text: its body, and the end of whatever
// ends it.
type span struct{ start, bodyEnd, end int }

// At returns the statement at a byte offset, without what ends it. It returns
// "" when the cursor isn't clearly on one: running the wrong statement is worse
// than running none.
func At(text string, cursor int, syntax Syntax) string {
	statement, _ := Find(text, cursor, syntax)
	return statement
}

// Find is At, and also tells where the statement starts.
func Find(text string, cursor int, syntax Syntax) (statement string, start int) {
	cursor = min(max(cursor, 0), len(text))
	spans := split(text, syntax)
	behind := slices.IndexFunc(spans, func(s span) bool { return cursor < s.end }) // the first that isn't above the cursor
	if behind < 0 {
		behind = len(spans)
	}
	var near []span // the best one first
	if behind < len(spans) && spans[behind].start <= cursor {
		near = append(near, spans[behind])
	}
	if behind > 0 && sameLine(text[spans[behind-1].end:cursor]) {
		near = append(near, spans[behind-1])
	}
	if behind < len(spans) && cursor < spans[behind].start && sameLine(text[cursor:spans[behind].start]) {
		near = append(near, spans[behind])
	}
	if len(near) == 0 {
		return "", 0
	}
	return text[near[0].start:near[0].bodyEnd], near[0].start
}

func sameLine(text string) bool { return !strings.Contains(text, "\n") }

// Tokens splits text into all its pieces.
func Tokens(text string, syntax Syntax) []Token {
	var tokens []Token
	for at := 0; at < len(text); {
		t := next(text, at, "", syntax)
		tokens = append(tokens, t)
		at = t.End
	}
	return tokens
}

// Around returns what comes before and after the cursor within its statement,
// even if that is far from finished. A word or quoted name under the cursor
// ends up in before, up to the cursor; the rest of it is left out.
//
// Every delimiter counts, also inside a procedure: it is the inner statement
// that is being typed.
func Around(text string, cursor int, syntax Syntax) (before, after string) {
	cursor = min(max(cursor, 0), len(text))
	left, right := text[:cursor], text[cursor:]
	delimiter, start, fresh := ";", 0, true
	var last Token
	for at := 0; at < len(left); {
		if strings.HasPrefix(left[at:], delimiter) {
			at += len(delimiter)
			start, fresh, last = at, true, Token{}
			continue
		}
		last = next(left, at, delimiter, syntax)
		at = last.End
		if fresh && last.Kind == Word && syntax.DelimiterCommand && strings.EqualFold(left[last.Start:last.End], "delimiter") {
			line, _, _ := strings.Cut(left[at:], "\n")
			at += len(line)
			start, last = at, Token{}
			delimiter = cmp.Or(delimiterIn(line), delimiter)
			continue
		}
		fresh = fresh && (last.Kind == Blank || last.Kind == Comment)
	}

	if !last.Open || last.Kind == Quoted && nameQuote(left[last.Start], syntax) {
		n := 0
		for n < len(right) && isWord(right[n]) && !strings.HasPrefix(right[n:], delimiter) {
			n++
		}
		right = right[n:]
		if last.Open && right != "" && right[0] == closing(left[last.Start], syntax) {
			right = right[1:]
		}
	}
	for at := 0; at < len(right); {
		if strings.HasPrefix(right[at:], delimiter) {
			return left[start:], right[:at]
		}
		at = next(right, at, delimiter, syntax).End
	}
	return left[start:], right
}

func nameQuote(open byte, syntax Syntax) bool {
	return slices.ContainsFunc(syntax.Quotes, func(q Quote) bool { return q.Open == open && q.Names })
}

func closing(open byte, syntax Syntax) byte {
	for _, q := range syntax.Quotes {
		if q.Open == open {
			return q.Close
		}
	}
	return 0
}

// FirstWord returns the first word that isn't in a comment, in lower case. One
// in a comment that the database runs counts, but not the version before it.
func FirstWord(text string, syntax Syntax) string {
	for at := 0; at < len(text); {
		t := next(text, at, ";", syntax)
		if t.Kind == Word {
			return strings.ToLower(text[t.Start:t.End])
		}
		if t.Kind == Live {
			inside := strings.TrimSuffix(text[t.Start+len(syntax.LiveComment):t.End], "*/")
			if word := FirstWord(strings.TrimLeft(inside, "0123456789"), syntax); word != "" {
				return word
			}
		}
		at = t.End
	}
	return ""
}

// split finds every statement. Comments directly above a statement belong to
// it. Those behind the previous one, or set apart by a blank line, belong to
// none.
func split(text string, syntax Syntax) []span {
	var spans []span
	delimiter := ";"
	s := statement{}
	for at := 0; at < len(text); {
		if s.depth == 0 && strings.HasPrefix(text[at:], delimiter) {
			end := at + len(delimiter)
			if s.code {
				spans = append(spans, span{s.start, s.end, end})
			}
			s, at = statement{}, end
			continue
		}
		t := next(text, at, delimiter, syntax)
		at = t.End
		piece := text[t.Start:t.End]
		switch {
		case t.Kind == Blank:
			if !s.code && strings.Count(piece, "\n") > 1 {
				s = statement{}
			}
		case t.Kind == Comment && !s.begun && len(spans) > 0 && sameLine(text[spans[len(spans)-1].end:t.Start]):
			// It explains the statement before it.
		case t.Kind == Word && !s.code && syntax.DelimiterCommand && strings.EqualFold(piece, "delimiter"):
			line, _, _ := strings.Cut(text[at:], "\n")
			at += len(line)
			delimiter = cmp.Or(delimiterIn(line), delimiter)
			s = statement{}
		default:
			s = s.add(t, strings.ToLower(piece), syntax)
		}
	}
	if s.code {
		spans = append(spans, span{s.start, s.end, s.end})
	}
	return spans
}

// delimiterIn reads what follows DELIMITER as the mysql client does: one word,
// maybe in quotes. The rest of the line means nothing.
func delimiterIn(line string) string {
	word, _, _ := strings.Cut(strings.TrimSpace(line), " ")
	if n := len(word); n > 2 && word[0] == word[n-1] && strings.ContainsRune("'\"`", rune(word[0])) {
		return word[1 : n-1]
	}
	return word
}

// beforeNames are the words that neither BEGIN nor END can follow. After them, and
// after a comma, a bracket or an operator, it is the name of a column, for example.
var beforeNames = strings.Fields(`
	select distinct set where and or not xor by as from update table into join on having between like in is div mod interval
	when case if elseif while until return declare out inout trigger procedure function event exists`)

// names says whether a word like BEGIN is a name, by what is before it.
func names(word, before string) bool {
	switch {
	case before == "":
		return false
	case strings.Contains(",(=<>+-/%|&!~^", before[len(before)-1:]):
		return true
	case word == "end" && (before == "then" || before == "else"):
		return true
	}
	return slices.Contains(beforeNames, before)
}

// statement is what we know of a statement halfway through reading it.
type statement struct {
	begun      bool // there is something, if only a comment
	code       bool // there is more than comments
	start, end int

	creating bool   // it starts with CREATE
	compound bool   // it creates something with a body
	depth    int    // how many BEGINs and CASEs are open
	ended    bool   // the last word was END
	last     string // the piece before, in lower case, unless it was a comment
}

func (s statement) add(t Token, text string, syntax Syntax) statement {
	if !s.begun {
		s.begun, s.start = true, t.Start
	}
	if t.Kind == Comment {
		return s
	}
	first, before := !s.code, s.last
	s.code, s.end, s.last = true, t.End, text
	if t.Kind != Word {
		s.ended = false
		return s
	}
	s.creating = s.creating || first && text == "create"
	s.compound = s.compound || s.creating && slices.Contains(syntax.Compound, text)
	if !s.compound || (text == "begin" || text == "end") && names(text, before) {
		return s
	}
	ended := s.ended
	s.ended = text == "end"
	switch text {
	case "end":
		s.depth = max(s.depth-1, 0)
	case "begin":
		s.depth++
	case "case":
		if !ended { // END CASE closes one
			s.depth++
		}
	case "if", "loop", "while", "repeat":
		if ended { // we don't count these, so take back their END
			s.depth++
		}
	}
	return s
}

// Kind is the sort of a token.
type Kind uint8

const (
	Other Kind = iota
	Blank
	Comment
	Live // a comment that the database runs
	Quoted
	Word
)

// Token is a piece of SQL text, from Start up to End.
type Token struct {
	Kind       Kind
	Start, End int
	Open       bool // a quote without its end
}

// next reads the Token at a position before the end of the text.
func next(text string, at int, delimiter string, syntax Syntax) Token {
	rest := text[at:]
	found := func(kind Kind, length int) Token { return Token{Kind: kind, Start: at, End: at + length} }

	if n := len(rest) - len(strings.TrimLeft(rest, " \t\r\n\f\v")); n > 0 {
		return found(Blank, n)
	}
	if strings.HasPrefix(rest, "/*") {
		kind := Comment
		if syntax.LiveComment != "" && strings.HasPrefix(rest, syntax.LiveComment) {
			kind = Live
		}
		length, finished := commentLength(rest, syntax.NestedComments)
		t := found(kind, length)
		t.Open = !finished
		return t
	}
	for _, c := range syntax.LineComments {
		after, ok := strings.CutPrefix(rest, c.Start)
		if ok && (!c.NeedsSpace || after == "" || after[0] <= ' ') {
			ends := "\n"
			if c.Return {
				ends = "\r\n"
			}
			if n := strings.IndexAny(rest, ends); n >= 0 {
				return found(Comment, n)
			}
			return found(Comment, len(rest))
		}
	}
	for _, q := range syntax.Quotes {
		n := len(q.Prefix)
		if len(rest) > n && rest[n] == q.Open && strings.EqualFold(rest[:n], q.Prefix) {
			length, finished := quotedLength(rest[n:], q)
			for finished && q.Prefix != "" {
				gap := gapBefore(rest[n+length:], q.Open, syntax)
				if gap == 0 {
					break
				}
				var more int
				more, finished = quotedLength(rest[n+length+gap:], q)
				length += gap + more
			}
			t := found(Quoted, n+length)
			t.Open = !finished
			return t
		}
	}
	if tag := dollarTag(rest); tag != "" && syntax.DollarQuotes {
		if i := strings.Index(rest[len(tag):], tag); i >= 0 {
			return found(Quoted, i+2*len(tag))
		}
		t := found(Quoted, len(rest))
		t.Open = true
		return t
	}
	n := 0
	for n < len(rest) && isWord(rest[n]) && (delimiter == "" || !strings.HasPrefix(rest[n:], delimiter)) {
		n++
	}
	if n > 0 {
		return found(Word, n)
	}
	return found(Other, 1)
}

// commentLength includes the marks at both ends.
func commentLength(text string, nested bool) (length int, finished bool) {
	depth := 1
	for at := 2; at+1 < len(text); {
		switch mark := text[at : at+2]; {
		case mark == "*/":
			at += 2
			if depth--; depth == 0 {
				return at, true
			}
		case nested && mark == "/*":
			at += 2
			depth++
		default:
			at++
		}
	}
	return len(text), false
}

// dollarTag returns what a text in dollars starts and ends with, such as $$ or
// $body$. In $1 the number belongs to a parameter.
func dollarTag(text string) string {
	if text[0] != '$' {
		return ""
	}
	n := 1
	for n < len(text) && text[n] != '$' && text[n] != '.' && isWord(text[n]) {
		n++
	}
	if n == len(text) || text[n] != '$' || '0' <= text[1] && text[1] <= '9' {
		return ""
	}
	return text[:n+1]
}

// quotedLength includes both quotes. A doubled quote inside reads as two texts
// next to each other, which makes no difference here.
func quotedLength(text string, q Quote) (length int, finished bool) {
	for i := 1; i < len(text); i++ {
		switch {
		case q.Backslash && text[i] == '\\':
			i++
		case text[i] == q.Close:
			return i + 1, true
		}
	}
	return len(text), false
}

// gapBefore returns how many blanks and comments there are before a quote that is on
// a line below, or 0 if none follows.
func gapBefore(text string, open byte, syntax Syntax) int {
	at, below := 0, false
	for at < len(text) {
		t := next(text, at, "", Syntax{LineComments: syntax.LineComments, NestedComments: syntax.NestedComments})
		if t.Kind != Blank && t.Kind != Comment {
			break
		}
		below = below || t.Kind == Blank && strings.ContainsAny(text[t.Start:t.End], "\r\n")
		at = t.End
	}
	if !below || at == len(text) || text[at] != open {
		return 0
	}
	return at
}

// isWord counts the dot as well, so that a column like new.end is not an END.
func isWord(c byte) bool {
	return c == '_' || c == '$' || c == '.' || c >= 0x80 || '0' <= c && c <= '9' || 'a' <= c|0x20 && c|0x20 <= 'z'
}
