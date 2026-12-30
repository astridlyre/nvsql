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

// samples are what a user could fill in.
var samples = strings.NewReplacer("<table>", "nvsql_nothing", "<new>", "nvsql_nothing", "<columns>", "a, b", "<values>", "1, 2",
	"<column>", "c", "<value>", "1", "<condition>", "1 = 1", "<type>", "int",
	"<arguments>", "a int", "<body>", "select 1")

// Snippets checks that each one is SQL once it is filled in, and that the
// database refuses it before that: an empty field must not become data.
func Snippets(t *testing.T, syntax sqltext.Syntax, parse func(sql string) error) {
	t.Helper()
	if len(syntax.Snippets) == 0 {
		t.Error("there are no snippets")
	}
	for _, snippet := range syntax.Snippets {
		for _, after := range snippet.After {
			words := strings.Fields(after)
			slot, start := words[len(words)-1], strings.Join(words[:len(words)-1], " ")
			if slot != "<table>" && slot != "<new>" || !strings.HasPrefix(snippet.Text, slot) {
				t.Errorf("%q has to end in the name that the text starts with: %q", after, snippet.Text)
			}
			filled := samples.Replace(start + " " + snippet.Text)
			if err := parse(filled); err != nil || strings.ContainsAny(filled, "<>") || strings.Count(filled, "(") != strings.Count(filled, ")") {
				t.Errorf("%q: %v", filled, err)
			}
			empty := strings.NewReplacer(slot, "nvsql_nothing", "<columns>", "a, b", "<values>", "<a>, <b>").Replace(start + " " + snippet.Text)
			if parse(empty) == nil {
				t.Errorf("runs without being filled in: %q", empty)
			}
		}
	}
}
