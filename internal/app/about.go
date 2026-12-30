package app

import (
	"slices"
	"strings"

	"flat9.dev/nvsql/internal/db"
)

// aboutColumns are those of what we show about a table. Every row says what it
// is, so that it makes sense by itself, also in a file.
var aboutColumns = []string{"what", "name", "columns", "details"}

// trait is a row of it.
type trait struct {
	name, columns string
	details       []string
	link          db.Object // what it leads to, or nothing
}

// sections are the parts of what we show, in order. here is the namespace of the
// table, which needs no mention.
var sections = []struct {
	what  string // each of them is
	facts func(about db.About, here string) []trait
}{
	{"index", func(about db.About, _ string) []trait {
		return factsOf(about.Indexes, func(i db.Index) trait {
			return trait{name: i.Name, columns: strings.Join(i.Columns, ", "), details: i.Details}
		})
	}},
	{"refers to", func(about db.About, here string) []trait { return references(about.RefersTo, here) }},
	{"referred to by", func(about db.About, here string) []trait { return references(about.ReferredBy, here) }},
	{"trigger", func(about db.About, _ string) []trait {
		return factsOf(about.Triggers, func(t db.TableTrigger) trait {
			return trait{name: t.Object.Name, details: []string{t.When}, link: t.Object}
		})
	}},
}

func factsOf[T any](things []T, describe func(T) trait) []trait {
	facts := make([]trait, len(things))
	for i, thing := range things {
		facts[i] = describe(thing)
	}
	return facts
}

func references(list []db.Reference, here string) []trait {
	return factsOf(list, func(r db.Reference) trait {
		name := r.Other.Name
		if r.Other.Namespace != here {
			name = r.Other.Namespace + "." + name
		}
		details := slices.Clone(r.Details)
		if r.Name != "" {
			details = append(details, r.Name)
		}
		return trait{name: name, columns: strings.Join(r.From, ", ") + " → " + strings.Join(r.To, ", "), details: details, link: r.Other}
	})
}

// aboutTable lays out what there is to know, and says what each row leads to.
func aboutTable(about db.About, here string) (db.Result, []db.Object) {
	result := db.Result{Columns: aboutColumns, Affected: db.Unknown}
	var links []db.Object
	for _, section := range sections {
		for _, trait := range section.facts(about, here) {
			row := []db.Value{{Kind: db.Text, Text: section.what}}
			for _, text := range []string{trait.name, trait.columns, strings.Join(trait.details, ", ")} {
				value := db.Value{Kind: db.Text, Text: text}
				if text == "" {
					value.Kind = db.Null
				}
				row = append(row, value)
			}
			result.Rows, links = append(result.Rows, row), append(links, trait.link)
		}
	}
	return result, links
}

// linked returns what the selected row leads to, or nothing.
func linked(state State) db.Object {
	if row := state.Detail.Run.Row; state.Detail.Open && row < len(state.Detail.Links) {
		return state.Detail.Links[row]
	}
	return db.Object{}
}

// follow goes where the selected row leads: to another table, which is then the
// selected one in the sidebar too, or to the definition of a trigger.
func follow(state State) (State, []Effect) {
	object := linked(state)
	if object.Kind != db.BaseTable {
		return lookUp(state, Question{Node: state.Asked.Node, Object: object, Aspect: Definition, From: Results}, Next{})
	}
	node := nodeOf(state, object)
	last := step{Detail: state.Detail, Asked: state.Asked, Selected: state.Selected}
	state, effects := lookUp(state, Question{Node: node, Object: object, Aspect: About, From: Sidebar}, Next{})
	if state.Asked.ID == last.Asked.ID {
		return state, effects // it has to connect first
	}
	state.Detail.Last = &last
	return reveal(state, node), effects
}

func nodeOf(state State, object db.Object) Node {
	at := slices.IndexFunc(groups, func(g group) bool { return g.kind == object.Kind })
	return Node{Profile: state.Connection.Profile, Namespace: object.Namespace, Group: groups[at].title, Name: object.Name}
}
