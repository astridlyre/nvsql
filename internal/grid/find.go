package grid

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Find returns where a pattern is in a text, or -1. A pattern without capitals
// also finds them, like Vim's smartcase.
func Find(text, pattern string) (start, end int) {
	if pattern == "" {
		return -1, -1
	}
	if strings.ContainsFunc(pattern, unicode.IsUpper) {
		if at := strings.Index(text, pattern); at >= 0 {
			return at, at + len(pattern)
		}
		return -1, -1
	}
	first, _ := utf8.DecodeRuneInString(pattern)
	either := string(first) + string(unicode.ToUpper(first))
	for at := 0; at < len(text); {
		next := strings.IndexAny(text[at:], either)
		if next < 0 {
			break
		}
		at += next
		if size := foldedPrefix(text[at:], pattern); size > 0 {
			return at, at + size
		}
		_, size := utf8.DecodeRuneInString(text[at:])
		at += size
	}
	return -1, -1
}

// foldedPrefix measures the start of a text that is the pattern, apart from
// capitals. It is 0 if there is none.
func foldedPrefix(text, pattern string) int {
	at := 0
	for _, want := range pattern {
		got, size := utf8.DecodeRuneInString(text[at:])
		if size == 0 || got != want && unicode.ToLower(got) != want {
			return 0
		}
		at += size
	}
	return at
}
