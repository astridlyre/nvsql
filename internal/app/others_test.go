package app

import (
	"testing"

	"flat9.dev/nvsql/internal/db"
)

// Whoever calls a procedure must know that there was more to see.
func TestOtherResultsAreMentioned(t *testing.T) {
	rows := [][]db.Value{{{}}, {{}}}
	for others, want := range map[int]string{0: "2 rows", 1: "2 rows, 1 more result not shown", 3: "2 rows, 3 more results not shown"} {
		if got := RowsOf(Run{Result: db.Result{Columns: []string{"a"}, Rows: rows, Others: others}}); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}
