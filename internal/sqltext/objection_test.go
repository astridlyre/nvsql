package sqltext

import "testing"

func TestAgainst(t *testing.T) {
	careful := mysql
	careful.Reading = map[string][]string{"select": {"into"}}
	careful.Functions = []string{"max"}
	safe := careful
	safe.MeasuresSafely, safe.TracesUnrun = true, true
	changes, calls, both := Objection{Changes: true}, Objection{Calls: "next_id"}, Objection{Changes: true, Calls: "next_id"}
	for _, tt := range []struct {
		statement                        string
		repeating, measuring, tracing    Objection
		measuringSafely, repeatingSafely Objection // in a database that keeps a function from changing anything
	}{
		{statement: "select max(id) from users"},
		{"delete from users", changes, changes, changes, changes, changes},
		{"", changes, changes, changes, changes, changes},
		{"select next_id()", calls, calls, calls, Objection{}, calls},
		{"delete from users where id = next_id()", both, both, both, changes, both},
		// Counting on is no harm if the user asks for it, but we don't do it by ourselves.
		{"select @n := @n + 1 from users", changes, Objection{}, changes, Objection{}, changes},
	} {
		for _, c := range []struct {
			task   Task
			syntax Syntax
			want   Objection
		}{
			{Repeating, careful, tt.repeating}, {Measuring, careful, tt.measuring}, {Tracing, careful, tt.tracing},
			{Measuring, safe, tt.measuringSafely}, {Repeating, safe, tt.repeatingSafely}, {Tracing, safe, Objection{}},
		} {
			if got := Against(c.task, tt.statement, c.syntax); got != c.want {
				t.Errorf("%s %q (safely: %v): %+v, want %+v", c.task, tt.statement, c.syntax.MeasuresSafely, got, c.want)
			}
		}
	}
}
