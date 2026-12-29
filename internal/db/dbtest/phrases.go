package dbtest

import (
	"slices"
	"strings"
	"testing"

	"flat9.dev/nvsql/internal/sqltext"
)

// Phrases checks each of an adapter's phrases with a parser of that database,
// which returns an error unless the text is SQL or the start of it.
func Phrases(t *testing.T, syntax sqltext.Syntax, parse func(sql string) error) {
	t.Helper()
	if len(syntax.Phrases) == 0 {
		t.Error("there are none")
	}
	if parse("show nonsense from from") == nil {
		t.Fatal("this parser accepts anything")
	}
	for i, phrase := range syntax.Phrases {
		words := strings.Fields(phrase)
		for j, word := range words {
			if strings.HasPrefix(word, "<") {
				if !slices.Contains(sqltext.Slots, word) {
					t.Errorf("%q: %s is not in Slots", phrase, word)
				}
				words[j] = "nvsql_nothing"
			}
		}
		if slices.Contains(syntax.Phrases[:i], phrase) {
			t.Errorf("%q is there twice", phrase)
		}
		if words[0] == "..." { // needs a statement around it
			// It would hide the columns after every "join x on".
			if words[1] == "on" {
				t.Errorf("%q: start it one word later", phrase)
			}
			continue
		}
		if err := parse(strings.Join(words, " ")); err != nil {
			t.Errorf("%q: %v", phrase, err)
		}
	}
}
