package cli

import (
	"slices"
	"strings"
	"testing"
)

func TestSuggestions(t *testing.T) {
	for typed, want := range map[string]string{
		"":                    "password completion",
		"pass":                "password completion",
		"-":                   "-h --help --man --example-config --example-keys --example-theme --version",
		"--ver":               "-h --help --man --example-config --example-keys --example-theme --version",
		"password ":           "set delete",
		"password s":          "set delete",
		"password set ":       "work home",
		"password delete w":   "work home",
		"password set work ":  "",
		"password -":          "set delete", // which the shell then finds not to fit
		"completion ":         "bash fish zsh",
		"completion zsh ":     "",
		"stray ":              "",
		"--version ":          "",
		"password password ":  "",
		"password set work a": "",
	} {
		asked := false
		got := Suggestions(strings.Split(typed, " "), func() []Suggestion {
			asked = true
			return []Suggestion{{"work", "mysql"}, {"home", "sqlite"}}
		})
		var words []string
		for _, s := range got {
			words = append(words, s.Word)
		}
		if strings.Join(words, " ") != want {
			t.Errorf("%q: %q, want %q", typed, words, want)
		}
		if asked != strings.Contains(want, "work") {
			t.Errorf("%q: reads the config: %v", typed, asked)
		}
	}
	if got := Suggestions(nil, nil); len(got) != 0 {
		t.Errorf("without a word: %v", got)
	}
}

// Whatever is suggested has to be accepted, and what is accepted suggested.
func TestSuggestionsLeadToCommands(t *testing.T) {
	names := func() []Suggestion { return []Suggestion{{"work", ""}} }
	found := 0
	var follow func(words []string)
	follow = func(words []string) {
		for _, s := range Suggestions(append(slices.Clone(words), ""), names) {
			next := append(slices.Clone(words), s.Word)
			if len(Suggestions(append(slices.Clone(next), ""), names)) > 0 {
				follow(next)
				continue
			}
			found++
			if _, err := Parse(next); err != nil {
				t.Errorf("%q: %v", next, err)
			}
		}
	}
	follow(nil)
	if want := 2 + len(scripts); found != want {
		t.Errorf("%d commands, want %d", found, want)
	}
	for _, s := range Suggestions([]string{"-"}, nil) {
		if _, err := Parse([]string{s.Word}); err != nil {
			t.Errorf("%s: %v", s.Word, err)
		}
	}
}

// Each suggestion is a line. A name that would break out of it can't be offered.
func TestLines(t *testing.T) {
	got := Lines([]Suggestion{{"a b", "mysql"}, {"x\ny", "z"}, {"x\ty", "z"}, {"\x1b[31m", "z"}, {"", "z"}, {"é", ""}, {"c", "two\nlines"}})
	if want := "a b\tmysql\né\t\nc\ttwolines\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
