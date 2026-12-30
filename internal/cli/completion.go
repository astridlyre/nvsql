package cli

import (
	_ "embed" // for the scripts
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode"
)

//go:embed scripts/nvsql.bash
var bash string

//go:embed scripts/nvsql.zsh
var zsh string

//go:embed scripts/nvsql.fish
var fish string

// scripts make a shell ask us what fits. They know nothing about our commands,
// so one that was installed long ago still tells what there is today.
var scripts = map[string]string{"bash": bash, "zsh": zsh, "fish": fish}

// asking is the word with which the scripts call us. It isn't in the usage text,
// because it isn't for people.
const asking = "__complete"

// Suggestion is a word that fits, with a few words about it.
type Suggestion struct{ Word, Help string }

// Suggestions returns what fits as the last of the words after the program's
// name. That one may be empty or half typed; the shell compares the letters.
// connections is only called if they matter.
func Suggestions(words []string, connections func() []Suggestion) []Suggestion {
	if len(words) == 0 {
		return nil
	}
	before, typed := words[:len(words)-1], words[len(words)-1]
	if len(before) == 0 && strings.HasPrefix(typed, "-") {
		return allOptions()
	}
	var found []Suggestion
	for _, c := range commands {
		path := strings.Fields(c.words)
		if len(before) > len(path) || !slices.Equal(path[:len(before)], before) {
			continue
		}
		if len(before) == len(path) {
			return choices(c.argument, connections)
		}
		next := Suggestion{path[len(before)], c.help}
		if len(before)+1 < len(path) {
			next.Help = "" // the help is about the whole command
		}
		if !slices.ContainsFunc(found, func(s Suggestion) bool { return s.Word == next.Word }) {
			found = append(found, next)
		}
	}
	return found
}

func allOptions() []Suggestion {
	var found []Suggestion
	for _, option := range options {
		for _, name := range option.names {
			found = append(found, Suggestion{dashed(name), option.help})
		}
	}
	return found
}

func choices(argument argument, connections func() []Suggestion) []Suggestion {
	if argument == connection {
		return connections()
	}
	var found []Suggestion
	for _, name := range slices.Sorted(maps.Keys(scripts)) {
		found = append(found, Suggestion{Word: name})
	}
	return found
}

// Lines writes suggestions down for the scripts: a word, a tab and its help on
// each line. It leaves out a word that a line can't hold.
func Lines(suggestions []Suggestion) string {
	var lines strings.Builder
	for _, s := range suggestions {
		if s.Word != "" && !strings.ContainsFunc(s.Word, unicode.IsControl) {
			fmt.Fprintf(&lines, "%s\t%s\n", s.Word, strings.Map(printable, s.Help))
		}
	}
	return lines.String()
}

func printable(r rune) rune {
	if unicode.IsControl(r) {
		return -1
	}
	return r
}
