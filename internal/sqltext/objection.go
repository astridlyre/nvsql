package sqltext

import (
	"slices"
	"strings"
)

// Task is something nvsql does with a statement beyond running it as it is.
type Task string

const (
	// Repeating runs it again by ourselves: to count its rows, or to export all of them.
	Repeating Task = "repeat"
	// Measuring runs it because the user asked how long its steps take.
	Measuring Task = "measure"
	// Tracing asks the database where its columns are from. It may work out parts of it.
	Tracing Task = "trace"
)

// Objection says why nvsql must not do something with a statement. The zero value is none.
type Objection struct {
	Changes bool   // it may change something, or mean something else the next time
	Calls   string // a function we don't know: someone may have written it, to do anything
}

// Against is the only place that decides what nvsql may do with a statement by itself.
// When in doubt, it objects.
func Against(task Task, statement string, syntax Syntax) Objection {
	if task == Tracing && syntax.TracesUnrun {
		return Objection{}
	}
	var against Objection
	against.Changes = Changes(statement, syntax) || task != Measuring && assigns(statement, syntax)
	if task != Measuring || !syntax.MeasuresSafely {
		against.Calls = unfamiliar(statement, syntax)
	}
	return against
}

// Repeatable says whether we may run a statement again by ourselves: that is harmless and
// means the same.
func Repeatable(statement string, syntax Syntax) bool {
	return Against(Repeating, statement, syntax) == Objection{}
}

// assigns finds SELECT @n := @n + 1, which would go on counting.
func assigns(statement string, syntax Syntax) bool {
	return slices.ContainsFunc(Tokens(statement, syntax), func(t Token) bool {
		return t.Kind == Other && strings.HasPrefix(statement[t.Start:], ":=")
	})
}
