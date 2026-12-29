// Package sqltext finds statements in SQL text. What counts as a quote or a
// comment differs between databases, so each adapter describes that as data.
package sqltext

import (
	"slices"
	"strings"
)

// Syntax describes how a database writes the parts of SQL that can hide a
// semicolon.
type Syntax struct {
	Quotes       []Quote
	LineComments []LineComment
	// Compound are the things that CREATE makes out of other statements, such
	// as "procedure". Semicolons between their BEGIN and END don't count.
	Compound []string
	// DelimiterCommand allows lines like "DELIMITER //", which change what
	// ends a statement.
	DelimiterCommand bool
}

// Quote is a pair of characters around a text or a name.
type Quote struct {
	Open, Close byte
	Backslash   bool // a backslash escapes the next character
}

// LineComment starts a comment that ends with the line.
type LineComment struct {
	Start      string
	NeedsSpace bool // only counts when followed by a space or the end
}

// span is a statement's place in a text: its body, and the end of whatever
// ends it.
type span struct{ start, bodyEnd, end int }

// At returns the statement at a byte offset, without what ends it. It returns
// "" when the cursor isn't clearly on one: running the wrong statement is worse
// than running none.
func At(text string, cursor int, syntax Syntax) string {
	cursor = min(max(cursor, 0), len(text))
	spans := split(text, syntax)
	for _, near := range []func(span) bool{
		func(s span) bool { return s.start <= cursor && cursor < s.end },
		func(s span) bool { return s.end <= cursor && sameLine(text[s.end:cursor]) },
		func(s span) bool { return cursor < s.start && sameLine(text[cursor:s.start]) },
	} {
		// The last one, for when several end on the cursor's line.
		for _, s := range slices.Backward(spans) {
			if near(s) {
				return text[s.start:s.bodyEnd]
			}
		}
	}
	return ""
}

func sameLine(text string) bool { return !strings.Contains(text, "\n") }

// FirstWord returns the first word that isn't in a comment, in lower case.
func FirstWord(text string, syntax Syntax) string {
	for at := 0; at < len(text); {
		t := next(text, at, ";", syntax)
		if t.kind == word {
			return strings.ToLower(text[t.start:t.end])
		}
		at = t.end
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
		at = t.end
		piece := text[t.start:t.end]
		switch {
		case t.kind == blank:
			if !s.code && strings.Count(piece, "\n") > 1 {
				s = statement{}
			}
		case t.kind == comment && !s.begun && len(spans) > 0 && sameLine(text[spans[len(spans)-1].end:t.start]):
			// It explains the statement before it.
		case t.kind == word && !s.code && syntax.DelimiterCommand && strings.EqualFold(piece, "delimiter"):
			line, _, _ := strings.Cut(text[at:], "\n")
			at += len(line)
			if chosen := strings.TrimSpace(line); chosen != "" {
				delimiter = chosen
			}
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

// statement is what we know of a statement halfway through reading it.
type statement struct {
	begun      bool // there is something, if only a comment
	code       bool // there is more than comments
	start, end int

	creating bool // it starts with CREATE
	compound bool // it creates something with a body
	depth    int  // how many BEGINs and CASEs are open
	ended    bool // the last word was END
}

func (s statement) add(t token, text string, syntax Syntax) statement {
	if !s.begun {
		s.begun, s.start = true, t.start
	}
	if t.kind == comment {
		return s
	}
	first := !s.code
	s.code, s.end = true, t.end
	if t.kind != word {
		s.ended = false
		return s
	}
	s.creating = s.creating || first && text == "create"
	s.compound = s.compound || s.creating && slices.Contains(syntax.Compound, text)
	if !s.compound {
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

type tokenKind uint8

const (
	other tokenKind = iota
	blank
	comment
	quoted
	word
)

type token struct {
	kind       tokenKind
	start, end int
}

// next reads the token at a position before the end of the text.
func next(text string, at int, delimiter string, syntax Syntax) token {
	rest := text[at:]
	found := func(kind tokenKind, length int) token { return token{kind, at, at + length} }

	if n := len(rest) - len(strings.TrimLeft(rest, " \t\r\n\f\v")); n > 0 {
		return found(blank, n)
	}
	if strings.HasPrefix(rest, "/*") {
		if i := strings.Index(rest[2:], "*/"); i >= 0 {
			return found(comment, i+4)
		}
		return found(comment, len(rest))
	}
	for _, c := range syntax.LineComments {
		after, ok := strings.CutPrefix(rest, c.Start)
		if ok && (!c.NeedsSpace || after == "" || after[0] <= ' ') {
			line, _, _ := strings.Cut(rest, "\n")
			return found(comment, len(line))
		}
	}
	for _, q := range syntax.Quotes {
		if rest[0] == q.Open {
			return found(quoted, quotedLength(rest, q))
		}
	}
	n := 0
	for n < len(rest) && isWord(rest[n]) && (delimiter == "" || !strings.HasPrefix(rest[n:], delimiter)) {
		n++
	}
	if n > 0 {
		return found(word, n)
	}
	return found(other, 1)
}

// quotedLength includes both quotes. A doubled quote inside reads as two texts
// next to each other, which makes no difference here.
func quotedLength(text string, q Quote) int {
	for i := 1; i < len(text); i++ {
		switch {
		case q.Backslash && text[i] == '\\':
			i++
		case text[i] == q.Close:
			return i + 1
		}
	}
	return len(text)
}

// isWord counts the dot as well, so that a column like new.end is not an END.
func isWord(c byte) bool {
	return c == '_' || c == '$' || c == '.' || c >= 0x80 || '0' <= c && c <= '9' || 'a' <= c|0x20 && c|0x20 <= 'z'
}
