package keymap

import (
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"
)

// at says what keys do in a context, typed one after the other.
func at(bindings []Binding, in Context, keys string) Action {
	var match Match
	for key := range strings.SplitSeq(keys, " ") {
		match = Resolve(bindings, in, match.Pending, key)
	}
	return match.Action
}

func TestChange(t *testing.T) {
	got, problems := Change(Default, map[string][]string{
		"copy value":      {"Y"},
		"disconnect":      {"ctrl+x", "g x"},
		"back":            {"backspace"},
		"quit":            {"Q"},
		"show definition": {"alt+ctrl+d"}, // the terminal says ctrl first
		"search":          {"space"},
		"refresh":         {"f5"},
	})
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	for _, tt := range []struct {
		in   Context
		keys string
		want Action
	}{
		{Grid, "Y", CopyValue}, {Record, "Y", CopyValue}, {Grid, "y c", ""}, {Grid, "y j", CopyJSON},
		{Table, "ctrl+x", Disconnect}, {Branch, "g x", Disconnect}, {Table, "X", ""}, {Table, "g g", SelectFirst},
		{Looking, "backspace", Back}, {Record, "backspace", Back}, {Switching, "backspace", Back}, {Saved, "q", ""}, {Record, "esc", ""},
		{Table, "ctrl+alt+d", ShowDefinition}, {Routine, "ctrl+alt+d", ShowDefinition}, {Routine, "enter", ""}, {Branch, "enter", Toggle},
		{List, "space", OpenSearch}, {Grid, "?", OpenSearchUp}, {Table, "f5", Refresh},
		// A password may have a Q in it.
		{Grid, "Q", Quit}, {Grid, "ctrl+q", ""}, {Prompt, "Q", ""}, {Prompt, "ctrl+q", Quit}, {Stopped, "Q", Quit},
	} {
		if got := at(got, tt.in, tt.keys); got != tt.want {
			t.Errorf("%s in %s: %q, want %q", tt.keys, tt.in, got, tt.want)
		}
	}
	if at(Default, Grid, "y c") != CopyValue || at(Default, Table, "X") != Disconnect {
		t.Error("the default keymap has changed")
	}
}

func TestChangesThatDontWork(t *testing.T) {
	for name, tt := range map[string]struct {
		keys map[string][]string
		want []string
	}{
		"no such action": {map[string][]string{"copy valeu": {"Y"}}, []string{`there is no action "copy valeu"; nvsql --example-keys lists them all`}},
		"no keys":        {map[string][]string{"copy value": {}}, []string{`"copy value" needs a key`}},
		"an empty key":   {map[string][]string{"copy value": {" "}}, []string{`"copy value" needs a key`}},
		"a typo":         {map[string][]string{"copy value": {"ctl+x"}}, []string{`"copy value": there is no key "ctl+x"; write keys like "ctrl+x", "f5" or "enter", and a space between keys that follow each other`}},
		"no space":       {map[string][]string{"copy value": {"yc"}}, []string{`"copy value": there is no key "yc"; write keys like "ctrl+x", "f5" or "enter", and a space between keys that follow each other`}},
		"half a key":     {map[string][]string{"copy value": {"ctrl+"}}, []string{`"copy value": there is no key "ctrl+"; write keys like "ctrl+x", "f5" or "enter", and a space between keys that follow each other`}},
		"shift":          {map[string][]string{"copy value": {"shift+y"}}, []string{`"copy value": write "Y" instead of "shift+y"`}},
		"ctrl and shift": {map[string][]string{"copy value": {"ctrl+Y"}}, []string{`"copy value": write "ctrl+y" instead of "ctrl+Y"`}},
		"twins":          {map[string][]string{"copy value": {"ctrl+i"}}, []string{`"copy value": write "tab" instead of "ctrl+i": most terminals can't tell them apart`}},
		"taken":          {map[string][]string{"disconnect": {"s"}}, []string{`"disconnect" and "show definition" can't both be "s"`}},
		"both new":       {map[string][]string{"disconnect": {"f5"}, "refresh": {"f5"}}, []string{`"disconnect" and "refresh" can't both be "f5"`}},
		"hides others":   {map[string][]string{"copy value": {"e"}}, []string{`"copy value": "e" would hide "e j" (export JSON) and "e v" (export CSV)`}},
		"is hidden":      {map[string][]string{"copy value": {"n c"}}, []string{`"copy value": "n c" would be hidden by "n" (find next)`}},
		"hides itself":   {map[string][]string{"copy value": {"f5", "f5 c"}}, []string{`"copy value": "f5" would hide "f5 c" (copy value)`}},
		"windows":        {map[string][]string{"focus left": {"f5"}}, []string{`"focus left" can't have other keys: ctrl+w works as in Neovim`}},
		"stopping":       {map[string][]string{"cancel query": {"f5"}}, []string{`"cancel query" can't have other keys: ctrl+c always stops what is going on`}},
		"command line":   {map[string][]string{"open command line": {"f5"}}, []string{`"open command line" can't have other keys: it is as in Neovim`}},
		"an answer":      {map[string][]string{"confirm run": {"f5"}}, []string{`"confirm run" can't have other keys: it belongs to a prompt or a question`}},
		"Vim's":          {map[string][]string{"show history": {"x"}}, []string{`"show history": "x" is one of Vim's keys, and this works in the query pane too; "f5", "alt+x" and "space x" are free there`}},
		"Vim's g":        {map[string][]string{"run statement": {"g d"}}, []string{`"run statement": "g d" is one of Vim's keys, and this works in the query pane too; "f5", "alt+x" and "space x" are free there`}},
		"unknown to Vim": {map[string][]string{"run statement": {"meta+x"}}, []string{`"run statement": Neovim doesn't know "meta+x"`}},
		"over ctrl+c":    {map[string][]string{"back": {"ctrl+c"}}, []string{`"back" and "cancel query" can't both be "ctrl+c"`, `"back" and "give up connecting" can't both be "ctrl+c"`}},
		"over windows":   {map[string][]string{"back": {"ctrl+w x", ":"}}, []string{`"back" and "open command line" can't both be ":"`}},
		"all of them":    {map[string][]string{"b": {"x"}, "a": {"x"}, "quit": {"nope"}}, []string{`there is no action "a"; nvsql --example-keys lists them all`, `there is no action "b"; nvsql --example-keys lists them all`, `"quit": there is no key "nope"; write keys like "ctrl+x", "f5" or "enter", and a space between keys that follow each other`}},
	} {
		_, problems := Change(Default, tt.keys)
		got := make([]string, len(problems))
		for i, problem := range problems {
			got[i] = problem.Error()
		}
		if !slices.Equal(got, tt.want) {
			t.Errorf("%s:\n%s\nwant\n%s", name, strings.Join(got, "\n"), strings.Join(tt.want, "\n"))
		}
	}
}

// Keys that trade places are fine, as nothing is hidden in the end.
func TestKeysCanBeSwapped(t *testing.T) {
	got, problems := Change(Default, map[string][]string{"show about": {"I"}, "enter about": {"i"}})
	if len(problems) > 0 || at(got, Table, "I") != ShowAbout || at(got, Table, "i") != EnterAbout {
		t.Errorf("%v", problems)
	}
}

// Whatever is accepted must work: each action still has its keys wherever it had
// some, and prompts, questions and the query pane are as they were.
func TestAcceptedChangesWork(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2))
	keys := strings.Fields("a c d e f g j k n q x y z A P S X Y / ? - 0 space enter tab esc f5 ctrl+a ctrl+d ctrl+x alt+x")
	pick := func() string { return keys[random.IntN(len(keys))] }
	names := changeable()
	if len(names) < 30 {
		t.Fatalf("only %d actions can have other keys", len(names))
	}
	accepted := 0
	for range 2500 {
		wanted := map[string][]string{}
		for range 1 + random.IntN(3) {
			sequences := []string{pick()}
			if random.IntN(2) == 0 {
				sequences = append(sequences, pick()+" "+pick())
			}
			wanted[string(names[random.IntN(len(names))])] = sequences
		}
		got, problems := Change(Default, wanted)
		if len(problems) > 0 {
			continue
		}
		accepted++
		for _, binding := range Default {
			for _, in := range binding.In {
				expected := binding.Keys
				if sequences, found := wanted[string(binding.Action)]; found && !slices.Contains(asking, in) {
					expected = sequences
				}
				if slices.Contains(binding.Inside, in) {
					continue
				}
				for _, typed := range expected {
					if action := at(got, in, typed); action != binding.Action {
						t.Fatalf("%v: %s in %s is %q, want %q", wanted, typed, in, action, binding.Action)
					}
				}
			}
		}
		for _, in := range []Context{Prompt, Confirming, Naming, Replacing, Searching, Filtering, Titling, Deleting, Abandoning, Query, Reading, Typing} {
			for _, key := range keys {
				if a, b := Resolve(got, in, "", key), Resolve(Default, in, "", key); a != b {
					t.Fatalf("%v: %s in %s is %v, was %v", wanted, key, in, a, b)
				}
			}
		}
	}
	if accepted < 300 {
		t.Errorf("only %d were accepted", accepted)
	}
}

// People uncomment lines of it, one or all.
func TestExample(t *testing.T) {
	var all []string
	for line := range strings.SplitSeq(Example(), "\n") {
		if setting, ok := strings.CutPrefix(line, `# "`); ok {
			all = append(all, `"`+setting)
		}
	}
	if len(all) != len(changeable()) || !strings.Contains(Example(), "\n[keys]\n") {
		t.Fatalf("%d lines for %d actions:\n%s", len(all), len(changeable()), Example())
	}
	for _, lines := range append([][]string{all}, slices.Collect(slices.Chunk(all, 1))...) {
		var file struct{ Keys map[string]any }
		if err := toml.Unmarshal([]byte("[keys]\n"+strings.Join(lines, "\n")), &file); err != nil {
			t.Fatalf("%v: %q", err, lines)
		}
		wanted := map[string][]string{}
		for name, value := range file.Keys {
			several, _ := value.([]any)
			if one, ok := value.(string); ok {
				several = []any{one}
			}
			for _, keys := range several {
				wanted[name] = append(wanted[name], keys.(string))
			}
		}
		if _, problems := Change(Default, wanted); len(problems) > 0 || len(wanted) != len(lines) {
			t.Errorf("%q: %v", lines, problems)
		}
	}
}

func TestDescriptionsFollowTheKeys(t *testing.T) {
	changed, problems := Change(Default, map[string][]string{"copy value": {"Y"}, "export JSON": {"x j"}, "export CSV": {"x v"}, "back": {"f3"}, "refresh": {"x r"}})
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	for _, tt := range []struct {
		name      string
		got, want any
	}{
		{"default copy", Short(Default, CopyValue), "y"},
		{"default export", Short(Default, ExportJSON), "e"},
		{"not a family", Short(Default, ShowHistory), "g l"},
		{"one key", Short(changed, CopyValue), "Y"},
		{"the family moved", Short(changed, ExportJSON), "x"},
		{"a sequence", Short(changed, Refresh), "x r"},
		{"unknown", Short(changed, "nothing"), ""},
	} {
		if tt.got != tt.want {
			t.Errorf("%s: %v, want %v", tt.name, tt.got, tt.want)
		}
	}
	if hints := Hints(changed, Looking); !slices.Contains(hints, Entry{"x", "export"}) || !slices.Contains(hints, Entry{"Y", "copy value"}) || !slices.Contains(hints, Entry{"f3", "back"}) {
		t.Errorf("hints: %q", hints)
	}
	if next := Next(changed, Grid, "x"); !slices.Equal(next, []Entry{{"j v", "JSON, CSV"}}) {
		t.Errorf("after x: %q", next)
	}
	// In the sidebar x begins something else.
	if hints := Hints(changed, Branch); !slices.Contains(hints, Entry{"x r", "refresh names"}) {
		t.Errorf("hints: %q", hints)
	}
}

func TestKeysInTheQueryPane(t *testing.T) {
	usual := ForNeovim(Default)
	want := map[string][]string{"run statement": {"<CR>"}, "measure statement": {"g<CR>"}, "explain statement": {"gK"}, "show history": {"gl"}, "show saved": {"gs"}, "close definition": {"q"}}
	if !reflect.DeepEqual(usual, want) {
		t.Errorf("by default: %q", usual)
	}
	changed, problems := Change(Default, map[string][]string{"run statement": {"ctrl+enter", "space r"}, "show history": {"f5"}, "explain statement": {", <"}, "close definition": {"q", "backspace"}, "show saved": {"g s", "alt+s"}, "restart editor": {"r"}})
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	want = map[string][]string{"run statement": {"<C-CR>", "<Space>r"}, "measure statement": {"g<CR>"}, "explain statement": {",<lt>"}, "show history": {"<F5>"}, "show saved": {"gs", "<M-s>"}, "close definition": {"q", "<BS>"}}
	if got := ForNeovim(changed); !reflect.DeepEqual(got, want) {
		t.Errorf("changed: %q", got)
	}
	for _, in := range []Context{Grid, Table, Stopped} { // the same everywhere
		if at(changed, in, "f5") != ShowHistory || at(changed, in, "g l") != "" {
			t.Errorf("the history in %s is on another key", in)
		}
	}
	if got := Resolve(changed, Query, "", "f5"); got != (Match{}) {
		t.Errorf("Neovim doesn't get the key: %+v", got)
	}
	if at(changed, Stopped, "r") != RestartEditor {
		t.Error("r does not restart")
	}
}
