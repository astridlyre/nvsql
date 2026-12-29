package sqltext

import (
	"slices"
	"strings"
)

// Changes says whether a statement may change what a database stores. When in
// doubt, it says so.
func Changes(statement string, syntax Syntax) bool {
	words, hidden := verbs(statement, syntax)
	if hidden || len(words) == 0 {
		return true
	}
	exceptions, reading := syntax.Reading[strings.Join(words[:min(len(words), 2)], " ")]
	if !reading {
		exceptions, reading = syntax.Reading[words[0]]
	}
	return !reading || slices.ContainsFunc(words, func(word string) bool { return slices.Contains(exceptions, word) })
}

// verbs returns the words of a statement in lower case, but not those that only
// look like a command: the function REPLACE(…) and the UPDATE of FOR UPDATE.
// Of a word with a dot, such as global.x, it returns the first part. Hidden
// means that there is a comment that MySQL runs.
func verbs(statement string, syntax Syntax) (words []string, hidden bool) {
	tokens := slices.DeleteFunc(Tokens(statement, syntax), func(t Token) bool {
		hidden = hidden || t.Kind == Comment && strings.HasPrefix(statement[t.Start:], "/*!")
		return t.Kind == Blank || t.Kind == Comment
	})
	before := ""
	for i, t := range tokens {
		if t.Kind != Word {
			before = ""
			continue
		}
		word, _, _ := strings.Cut(strings.ToLower(statement[t.Start:t.End]), ".")
		called := i > 0 && i+1 < len(tokens) && statement[tokens[i+1].Start] == '(' // the first word is never a function
		function := called && slices.Contains(alsoFunctions, word)
		lock := before == "for" && word == "update"
		if !function && !lock {
			words = append(words, word)
		}
		before = word
	}
	return words, hidden
}

// alsoFunctions are commands that are functions as well.
var alsoFunctions = []string{"insert", "replace", "truncate"}

// OneLine writes a statement on one line, without its comments.
func OneLine(statement string, syntax Syntax) string {
	var line strings.Builder
	for _, t := range Tokens(statement, syntax) {
		if t.Kind == Blank || t.Kind == Comment {
			if text := line.String(); text != "" && !strings.HasSuffix(text, " ") {
				line.WriteByte(' ')
			}
			continue
		}
		line.WriteString(statement[t.Start:t.End])
	}
	return strings.TrimSpace(line.String())
}

// Repeatable says whether running a statement again is harmless and means the
// same. When in doubt, it is not.
func Repeatable(statement string, syntax Syntax) bool {
	tokens := Tokens(statement, syntax)
	assigns := slices.ContainsFunc(tokens, func(t Token) bool { // SELECT @n := @n + 1
		return t.Kind == Other && strings.HasPrefix(statement[t.Start:], ":=")
	})
	return !assigns && !Changes(statement, syntax)
}

// Bare returns a statement without the comments, blanks and semicolons after
// it, so that it can become a part of another one.
func Bare(statement string, syntax Syntax) string {
	end := 0
	for _, t := range Tokens(statement, syntax) {
		if t.Kind != Blank && t.Kind != Comment && statement[t.Start:t.End] != ";" {
			end = t.End
		}
	}
	return statement[:end]
}
