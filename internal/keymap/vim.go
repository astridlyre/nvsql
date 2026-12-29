package keymap

import (
	"slices"
	"strings"

	"flat9.dev/nvsql/internal/vimkey"
)

var (
	// vims are the keys that Vim needs in the query pane, besides all plain
	// characters. A test compares them with Neovim's manual.
	vims = strings.Fields(`esc tab insert delete home end pgup pgdown up down left right
		ctrl+a ctrl+b ctrl+d ctrl+e ctrl+f ctrl+j ctrl+k ctrl+l ctrl+o ctrl+r ctrl+t ctrl+u ctrl+v ctrl+w ctrl+x ctrl+y ctrl+z
		ctrl+] ctrl+^ ctrl+\`)
	// afterG are those that follow a g. The others are free.
	afterG = strings.Fields(`# $ % & ' * + , - 0 8 ; < ? @ D E F H I J M N O P Q R T U V ] ^ _ ` + "`" + `
		a c d e f g h i j k m n o p q r t u v w x ~
		tab home end up down left right ctrl+a ctrl+g ctrl+h ctrl+]`)
	// leaders begin the keys that people add to Vim themselves.
	leaders = []string{"space", ",", `\`}
)

// belongsToVim says whether Vim would lose something if keys did something else.
func belongsToVim(keys string) bool {
	first, rest, more := strings.Cut(keys, " ")
	switch {
	case more && slices.Contains(leaders, first):
		return false
	case more && first == "g":
		second, _, _ := strings.Cut(rest, " ")
		return slices.Contains(afterG, second)
	}
	return len(first) == 1 || slices.Contains(vims, first)
}

// checkForVim reports what is wrong with keys for the query pane. What an action
// has anyway is fine.
func checkForVim(keys, usual []string) []error {
	var problems []error
	for _, sequence := range keys {
		if slices.Contains(usual, sequence) {
			continue
		}
		if key := unknownToVim(sequence); key != "" {
			problems = append(problems, quoting("Neovim doesn't know %s", key))
			continue
		}
		if belongsToVim(sequence) {
			problems = append(problems, quoting(`%s is one of Vim's keys, and this works in the query pane too; "f5", "alt+x" and "space x" are free there`, sequence))
		}
	}
	return problems
}

func unknownToVim(sequence string) string {
	for key := range strings.SplitSeq(sequence, " ") {
		if vimkey.Notation(key) == "" {
			return key
		}
	}
	return ""
}

// ForNeovim returns the keys that Neovim acts on, in its notation, by action.
func ForNeovim(bindings []Binding) map[string][]string {
	inside := map[string][]string{}
	for _, binding := range bindings {
		if len(binding.Inside) == 0 {
			continue
		}
		keys := make([]string, len(binding.Keys))
		for i, sequence := range binding.Keys {
			for key := range strings.SplitSeq(sequence, " ") {
				keys[i] += vimkey.Notation(key)
			}
		}
		inside[string(binding.Action)] = keys
	}
	return inside
}
