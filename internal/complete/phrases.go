package complete

import (
	"slices"
	"strings"

	"flat9.dev/nvsql/internal/db"
)

// anywhere starts a phrase that can be in the middle of a statement.
const anywhere = "..."

// following returns the words and slots that phrases have after these items.
func following(items []item, phrases []string) []string {
	var starting, inside [][]string
	for _, phrase := range phrases {
		if words := strings.Fields(phrase); words[0] == anywhere {
			inside = append(inside, words[1:])
		} else {
			starting = append(starting, words)
		}
	}
	if next := after(items, starting); len(next) > 0 {
		return next
	}
	// The longest end of the statement that starts a phrase.
	for from := range items {
		if next := after(items[from:], inside); len(next) > 0 {
			return next
		}
	}
	return nil
}

// after follows the phrases word by word. A word counts as a name only if no
// phrase has it as a word.
func after(items []item, phrases [][]string) []string {
	if len(items) == 0 {
		return nil
	}
	for at, it := range items {
		var exact, named [][]string
		for _, words := range phrases {
			switch {
			case len(words) <= at:
			case words[at] == it.word():
				exact = append(exact, words)
			case isSlot(words[at]) && it.parts != nil:
				named = append(named, words)
			}
		}
		phrases = exact
		if len(exact) == 0 {
			phrases = named
		}
		if len(phrases) == 0 { // whatever is still to come, and that can be a lot
			return nil
		}
	}
	var next []string
	for _, words := range phrases {
		if len(words) > len(items) && !slices.Contains(next, words[len(items)]) {
			next = append(next, words[len(items)])
		}
	}
	return next
}

func isSlot(word string) bool { return strings.HasPrefix(word, "<") }

// kinds are the slots for things that only their kind tells apart.
var kinds = map[string]struct {
	object db.ObjectKind
	kind   Kind
}{
	"<view>":      {db.View, View},
	"<matview>":   {db.MaterializedView, View},
	"<function>":  {db.Function, Function},
	"<procedure>": {db.Procedure, Procedure},
	"<event>":     {db.Event, Event},
}

// phrase suggests what follows in a phrase: names first, then words.
func (s *suggester) phrase(next []string) {
	path := s.typed.meant[:len(s.typed.meant)-1]
	var words []string
	for _, word := range next {
		switch word {
		case "<new>":
		case "<table>":
			s.statement.position = tables
			s.suggest()
		case "<database>":
			s.statement.position = namespaces
			s.suggest()
		default:
			if _, ok := kinds[word]; ok {
				s.things(word, path)
				continue
			}
			words = append(words, word)
		}
	}
	if len(path) == 0 {
		s.words(Keyword, words)
	}
}

func (s *suggester) things(slot string, path []string) {
	namespace := s.schema.Current
	if len(path) > 0 {
		namespace = path[len(path)-1]
	}
	wanted := kinds[slot]
	suggest := func(object db.Object) {
		if object.Kind == wanted.object && strings.EqualFold(object.Namespace, namespace) {
			s.name(wanted.kind, object.Name, "")
		}
	}
	for _, table := range s.schema.Tables {
		suggest(table.Object())
	}
	if wanted.object == db.Function || wanted.object == db.Procedure {
		// To call one takes values, not types.
		s.routines(wanted.kind, wanted.object, namespace, s.syntax.Overloading && !s.statement.calls)
	} else {
		for _, object := range s.schema.Objects {
			suggest(object)
		}
	}
	if len(path) == 0 {
		s.namespaces(s.schema.Current)
	}
}
