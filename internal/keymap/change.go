package keymap

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"flat9.dev/nvsql/internal/vimkey"
)

const (
	likeNeovim = "ctrl+w works as in Neovim"
	stops      = "ctrl+c always stops what is going on"
)

// fixed says why some actions keep their keys, though they belong to no prompt.
var fixed = map[Action]string{
	FocusLeft:       likeNeovim,
	FocusDown:       likeNeovim,
	FocusUp:         likeNeovim,
	FocusRight:      likeNeovim,
	FocusPrevious:   likeNeovim,
	ToggleZoom:      likeNeovim,
	HidePane:        likeNeovim,
	ShowKeys:        likeNeovim,
	OpenCommandLine: "it is as in Neovim",
	CancelQuery:     stops,
	GiveUp:          stops,
}

// Change gives actions other keys, in place of all they had. Prompts and questions
// keep theirs. It reports every problem it finds, not just the first.
func Change(bindings []Binding, keys map[string][]string) ([]Binding, []error) {
	var problems []error
	wanted := map[Action][]string{}
	for _, name := range slices.Sorted(maps.Keys(keys)) {
		sequences, errs := parse(keys[name])
		if why := unchangeable(bindings, Action(name)); why != "" {
			errs = []error{errors.New(why)}
		}
		if len(errs) == 0 && inEditor(bindings, Action(name)) {
			errs = checkForVim(sequences, usually(bindings, Action(name)))
		}
		for _, err := range errs {
			problems = append(problems, fmt.Errorf(err.Error(), name))
		}
		if len(errs) == 0 {
			wanted[Action(name)] = sequences
		}
	}
	var changed []Binding
	for _, binding := range bindings {
		sequences, found := wanted[binding.Action]
		if !found {
			changed = append(changed, binding)
			continue
		}
		ours, asked := split(binding.In)
		if len(asked) > 0 {
			binding.In = asked
			changed = append(changed, binding)
		}
		if len(ours) > 0 {
			binding.In, binding.Keys = ours, sequences
			changed = append(changed, binding)
		}
	}
	return changed, append(problems, clashes(changed, wanted)...)
}

// split tells where keys can change from the prompts and questions.
func split(contexts []Context) (ours, asked []Context) {
	for _, in := range contexts {
		if slices.Contains(asking, in) {
			asked = append(asked, in)
		} else {
			ours = append(ours, in)
		}
	}
	return ours, asked
}

// inEditor says whether Neovim has to act on the action.
func inEditor(bindings []Binding, action Action) bool {
	return slices.ContainsFunc(bindings, func(b Binding) bool { return b.Action == action && len(b.Inside) > 0 })
}

// usually returns all keys an action has.
func usually(bindings []Binding, action Action) []string {
	var keys []string
	for _, binding := range bindings {
		if binding.Action == action {
			keys = append(keys, binding.Keys...)
		}
	}
	return keys
}

// unchangeable says why an action can't have other keys, or "". Its %q stands for
// the name.
func unchangeable(bindings []Binding, action Action) string {
	known, movable := false, false
	for _, binding := range bindings {
		if binding.Action == action {
			ours, _ := split(binding.In)
			known, movable = true, movable || len(ours) > 0
		}
	}
	switch {
	case !known:
		return "there is no action %q; nvsql --example-keys lists them all"
	case fixed[action] != "":
		return "%q can't have other keys: " + fixed[action]
	case !movable:
		return "%q can't have other keys: it belongs to a prompt or a question"
	}
	return ""
}

// modifiers are in the order in which the terminal's keys have them.
var modifiers = []string{"ctrl+", "alt+", "shift+", "meta+", "hyper+", "super+"}

// twins send the same as a key with a name of its own.
var twins = map[string]string{"ctrl+i": "tab", "ctrl+m": "enter", "ctrl+[": "esc"}

// parse checks key sequences and writes them as they arrive from the terminal. The
// errors have a %q for the name of the action.
func parse(written []string) ([]string, []error) {
	var sequences []string
	var errs []error
	for _, text := range written {
		typed := strings.Fields(text)
		for i, key := range typed {
			name, err := parseKey(key)
			if err != nil {
				errs = append(errs, err)
			}
			typed[i] = name
		}
		if len(typed) == 0 {
			return nil, []error{errors.New("%q needs a key")}
		}
		if sequence := strings.Join(typed, " "); !slices.Contains(sequences, sequence) {
			sequences = append(sequences, sequence)
		}
	}
	if len(sequences) == 0 {
		return nil, []error{errors.New("%q needs a key")}
	}
	return sequences, errs
}

func parseKey(written string) (string, error) {
	base, held := written, map[string]bool{}
	for again := true; again; {
		again = false
		for _, modifier := range modifiers {
			if rest, ok := strings.CutPrefix(base, modifier); ok {
				base, held[modifier], again = rest, true, true
			}
		}
	}
	key := base
	for _, modifier := range slices.Backward(modifiers) {
		if held[modifier] {
			key = modifier + key
		}
	}
	letter, size := utf8.DecodeRuneInString(base)
	single := size > 0 && size == len(base) && unicode.IsPrint(letter)
	switch upper := strings.ToUpper(base); {
	case !single && (strings.ContainsFunc(base, func(r rune) bool { return r >= utf8.RuneSelf }) || vimkey.Notation(base) == ""):
		return "", quoting(`there is no key %s; write keys like "ctrl+x", "f5" or "enter", and a space between keys that follow each other`, written)
	case twins[key] != "":
		return "", quoting("write %s instead of %s: most terminals can't tell them apart", twins[key], written)
	case single && held["ctrl+"] && unicode.IsUpper(letter):
		return "", quoting("write %s instead of %s", strings.TrimSuffix(key, base)+strings.ToLower(base), written)
	case single && key == "shift+"+base && upper != base:
		return "", quoting("write %s instead of %s", upper, written)
	case single && key == "shift+"+base:
		return "", quoting("write the character that %s types", written)
	}
	return key, nil
}

// quoting is an error that begins with a %q for the name of the action.
func quoting(format string, keys ...string) error {
	quoted := make([]any, len(keys))
	for i, key := range keys {
		quoted[i] = strings.ReplaceAll(fmt.Sprintf("%q", key), "%", "%%")
	}
	return errors.New("%q: " + fmt.Sprintf(format, quoted...))
}

// use is a key sequence of an action.
type use struct {
	action Action
	keys   string
}

// clashes finds keys that can't do what they should, because they already do
// something else, or something longer begins with them.
func clashes(bindings []Binding, wanted map[Action][]string) []error {
	var problems []error
	for _, action := range slices.Sorted(maps.Keys(wanted)) {
		for _, keys := range wanted[action] {
			var hidden []string
			for _, other := range alongside(bindings, action) {
				_, both := wanted[other.action]
				switch {
				case other.action == action && other.keys == keys:
				case other.keys == keys:
					if !both || action < other.action { // once is enough
						problems = append(problems, fmt.Errorf("%q and %q can't both be %q", action, other.action, keys))
					}
				case strings.HasPrefix(other.keys, keys+" "):
					hidden = append(hidden, fmt.Sprintf("%q (%s)", other.keys, other.action))
				case strings.HasPrefix(keys, other.keys+" ") && !both:
					problems = append(problems, fmt.Errorf("%q: %q would be hidden by %q (%s)", action, keys, other.keys, other.action))
				}
			}
			if len(hidden) > 0 {
				problems = append(problems, fmt.Errorf("%q: %q would hide %s", action, keys, list(hidden)))
			}
		}
	}
	return problems
}

// alongside lists what is bound where an action is, itself included.
func alongside(bindings []Binding, action Action) []use {
	var here []Context
	for _, binding := range bindings {
		if binding.Action == action {
			ours, _ := split(binding.In)
			here = append(here, ours...)
		}
	}
	var uses []use
	for _, binding := range bindings {
		if !slices.ContainsFunc(here, binding.appliesIn) {
			continue
		}
		for _, keys := range binding.Keys {
			if u := (use{binding.Action, keys}); !slices.Contains(uses, u) {
				uses = append(uses, u)
			}
		}
	}
	return uses
}

func list(items []string) string {
	last := len(items) - 1
	if last == 0 {
		return items[0]
	}
	return strings.Join(items[:last], ", ") + " and " + items[last]
}

// changeable are the actions that can have other keys, in the order of the table.
func changeable() []Action {
	var actions []Action
	for _, binding := range Default {
		if !slices.Contains(actions, binding.Action) && unchangeable(Default, binding.Action) == "" {
			actions = append(actions, binding.Action)
		}
	}
	return actions
}

const exampleHead = `# The keys of nvsql. Copy what you want to change into
# ~/.config/nvsql/config.toml, without the # in front of it.
#
# An action gets these keys instead of all it had. It can have several, as here,
# and keys that follow each other have a space in between. The rest stays as it is:
# ctrl+w, ctrl+c, the colon, and the keys in prompts and questions.
#
# What works in the query pane can't have Vim's own keys. Free there are, among
# others, "f5", "alt+x", and any key after "space", "," or "\\".

[keys]
`

// Example lists all actions that can have other keys, as a part of a config file.
func Example() string {
	var text strings.Builder
	text.WriteString(exampleHead)
	for _, action := range changeable() {
		keys := usual(action)
		quoted := make([]string, len(keys))
		for i, key := range keys {
			quoted[i] = fmt.Sprintf("%q", key)
		}
		value := quoted[0]
		if len(quoted) > 1 {
			value = "[" + strings.Join(quoted, ", ") + "]"
		}
		fmt.Fprintf(&text, "# %q = %s\n", action, value)
	}
	return text.String()
}

// usual returns the most keys that an action has by default and can have wherever
// it applies.
func usual(action Action) []string {
	var most []string
	for _, binding := range Default {
		if binding.Action != action || len(binding.Keys) <= len(most) {
			continue
		}
		if _, problems := Change(Default, map[string][]string{string(action): binding.Keys}); len(problems) == 0 {
			most = binding.Keys
		}
	}
	return most
}

// First returns the first of an action's key sequences.
func First(bindings []Binding, action Action) string {
	for _, binding := range bindings {
		if binding.Action == action {
			return binding.Keys[0]
		}
	}
	return ""
}

// Short returns the keys that begin an action, for a message: "y" if what follows
// only says of what, and otherwise all of them.
func Short(bindings []Binding, action Action) string {
	for _, binding := range bindings {
		if binding.Action == action {
			if first, _ := family(bindings, binding.In[0], binding.Keys[0]); first != "" {
				return first
			}
			return binding.Keys[0]
		}
	}
	return ""
}
