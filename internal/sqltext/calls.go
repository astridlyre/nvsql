package sqltext

import (
	"slices"
	"strings"
)

// Unfamiliar returns the name of a function that the statement calls and the
// syntax doesn't know, or "". Someone may have written it, to do anything.
func Unfamiliar(statement string, syntax Syntax) string {
	for _, s := range readings(statement, syntax) {
		if name := unfamiliar(statement, s); name != "" {
			return name
		}
	}
	return ""
}

func unfamiliar(statement string, syntax Syntax) string {
	code := slices.DeleteFunc(Tokens(statement, syntax), func(t Token) bool { return t.Kind == Blank || t.Kind == Comment })
	text := func(i int) string {
		if i < 0 || i >= len(code) {
			return ""
		}
		return strings.ToLower(statement[code[i].Start:code[i].End])
	}
	for i, t := range code {
		name, before := text(i), text(i-1)
		switch {
		case text(i+1) != "(" || t.Kind != Word && (t.Kind != Quoted || !nameQuote(statement[t.Start], syntax)):
		case slices.Contains(syntax.Functions, name) || slices.Contains(syntax.Keywords, name) || slices.Contains(syntax.Familiar, name):
		case before == "as" || before == ")": // the names of columns follow: "(select 1) as r (c)"
		case text(closingBracket(text, i+1, len(code))+1) == "as" && text(closingBracket(text, i+1, len(code))+2) == "(": // "with r (c) as (select 1)"
		default:
			return statement[t.Start:t.End]
		}
	}
	return ""
}

// closingBracket finds the end of the bracket that opens at a position.
func closingBracket(text func(int) string, open, size int) int {
	depth := 0
	for i := open; i < size; i++ {
		switch text(i) {
		case "(":
			depth++
		case ")":
			if depth--; depth == 0 {
				return i
			}
		}
	}
	return size
}
