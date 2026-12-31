package postgres

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgproto3"

	"flat9.dev/nvsql/internal/testkit"
)

var errFull = errors.New("full")

// told writes down what an exchange says, one word for each thing.
func told(do todo) string {
	var words []string
	if do.columns != nil {
		words = append(words, fmt.Sprint("columns", do.columns))
	}
	if do.row != nil {
		texts := make([]string, len(do.row))
		for i, value := range do.row {
			texts[i] = value.Text
		}
		words = append(words, fmt.Sprint("row", texts))
	}
	if do.cancel {
		words = append(words, "cancel")
	}
	for _, message := range do.send {
		word := strings.TrimPrefix(reflect.TypeOf(message).String(), "*pgproto3.")
		if execute, ok := message.(*pgproto3.Execute); ok {
			word += fmt.Sprint(execute.MaxRows)
		}
		words = append(words, word)
	}
	return strings.Join(words, " ")
}

func rows(texts ...string) pgproto3.BackendMessage {
	row := &pgproto3.DataRow{Values: [][]byte{}}
	for _, text := range texts {
		row.Values = append(row.Values, []byte(text))
	}
	return row
}

var (
	oneColumn = &pgproto3.RowDescription{Fields: []pgproto3.FieldDescription{{Name: []byte("n"), DataTypeOID: 23}}}
	noColumns = &pgproto3.RowDescription{}
	suspended = &pgproto3.PortalSuspended{}
	complete  = &pgproto3.CommandComplete{CommandTag: []byte("SELECT 1")}
	refusal   = &pgproto3.ErrorResponse{Message: "refused", Code: "23503"}
	stopped   = &pgproto3.ErrorResponse{Message: "canceling statement due to user request", Code: "57014"}
	ready     = &pgproto3.ReadyForQuery{TxStatus: 'I'}
)

// Each line is one message, or a sink that has had enough, and what we do about it.
func TestExchange(t *testing.T) {
	type step struct {
		happens any
		want    string
	}
	for name, tt := range map[string]struct {
		batch   uint32
		steps   []step
		problem string
		tag     string
	}{
		"rows in batches": {2, []step{
			{&pgproto3.ParseComplete{}, ""}, {&pgproto3.BindComplete{}, ""}, {oneColumn, "columns[n]"}, {rows("1"), "row[1]"}, {rows("2"), "row[2]"},
			{suspended, "Execute2 Flush"}, {rows("3"), "row[3]"}, {complete, "Sync"}, {ready, ""},
		}, "", "SELECT 1"},
		"no columns at all":   {0, []step{{noColumns, "columns[]"}, {rows(), "row[]"}, {complete, "Sync"}, {ready, ""}}, "", "SELECT 1"},
		"no rows":             {2, []step{{&pgproto3.NoData{}, ""}, {complete, "Sync"}, {ready, ""}}, "", "SELECT 1"},
		"enough in batches":   {2, []step{{oneColumn, "columns[n]"}, {errFull, ""}, {rows("1"), ""}, {suspended, "Sync"}, {ready, ""}}, "full", ""},
		"enough of all":       {0, []step{{oneColumn, "columns[n]"}, {rows("1"), "row[1]"}, {errFull, "cancel"}, {rows("2"), ""}, {stopped, "Sync"}, {ready, ""}}, "full", ""},
		"enough twice":        {0, []step{{oneColumn, "columns[n]"}, {errFull, "cancel"}, {errors.New("other"), ""}, {stopped, "Sync"}, {ready, ""}}, "full", ""},
		"cancelled too late":  {0, []step{{oneColumn, "columns[n]"}, {rows("1"), "row[1]"}, {errFull, "cancel"}, {complete, "Sync"}, {ready, ""}}, "full", "SELECT 1"},
		"refused":             {0, []step{{refusal, "Sync"}, {ready, ""}}, "refused", ""},
		"the commit fails":    {0, []step{{complete, "Sync"}, {refusal, ""}, {ready, ""}}, "refused", "SELECT 1"},
		"it fails after all":  {2, []step{{oneColumn, "columns[n]"}, {errFull, ""}, {suspended, "Sync"}, {refusal, ""}, {ready, ""}}, "refused", ""},
		"a row too wide":      {0, []step{{oneColumn, "columns[n]"}, {rows("1", "2"), "cancel"}, {stopped, "Sync"}, {ready, ""}}, "2 values for 1 columns", ""},
		"a row without names": {2, []step{{rows("1"), ""}, {complete, "Sync"}, {ready, ""}}, "1 values for 0 columns", "SELECT 1"},
		"nothing to run":      {0, []step{{&pgproto3.EmptyQueryResponse{}, "Sync"}, {ready, ""}}, "no statement", ""},
		"it wants input":      {0, []step{{&pgproto3.CopyInResponse{}, "CopyFail"}, {refusal, "Sync"}, {ready, ""}}, "refused", ""},
		"output for a file":   {0, []step{{&pgproto3.CopyOutResponse{}, ""}, {&pgproto3.CopyData{}, ""}, {complete, "Sync"}, {ready, ""}}, "", "SELECT 1"},
	} {
		t.Run(name, func(t *testing.T) {
			e, do := ask("select 1", tt.batch)
			if got, want := told(do), fmt.Sprintf("Parse Bind Describe Execute%d Flush", tt.batch); got != want {
				t.Errorf("first %q, want %q", got, want)
			}
			for i, step := range tt.steps {
				if e.phase == over {
					t.Fatalf("over before step %d", i)
				}
				if message, ok := step.happens.(pgproto3.BackendMessage); ok {
					e, do = e.next(message)
				} else {
					e, do = e.stop(step.happens.(error))
				}
				if got := told(do); got != step.want {
					t.Errorf("step %d, %T: %q, want %q", i, step.happens, got, step.want)
				}
			}
			if e.phase != over || (e.problem == nil) != (tt.problem == "") || e.problem != nil && !strings.Contains(e.problem.Error(), tt.problem) || e.tag.String() != tt.tag {
				t.Errorf("phase %d, %v, %q", e.phase, e.problem, e.tag)
			}
		})
	}
}

// Whatever a server sends, in whatever order: it hears that this was all exactly once, as
// it answers each time, and after a sink has had enough no row reaches it.
func TestExchangesEndOnce(t *testing.T) {
	happens := []any{oneColumn, noColumns, rows("1"), rows("1"), rows("1", "2"), suspended, complete, refusal, stopped, errFull, &pgproto3.EmptyQueryResponse{}, &pgproto3.CopyInResponse{}, &pgproto3.NoticeResponse{}}
	ended := 0
	for seed := range testkit.Seeds(t, 20000) {
		random := rand.New(rand.NewPCG(seed, 1))
		e, _ := ask("select 1", []uint32{allRows, 2}[seed%2])
		syncs, cancels, full, failed := 0, 0, false, false
		var story []string
		for range 1 + random.IntN(12) {
			var do todo
			what := happens[random.IntN(len(happens))]
			before := e
			if message, ok := what.(pgproto3.BackendMessage); ok {
				e, do = e.next(message)
			} else {
				full = true
				e, do = e.stop(what.(error))
			}
			story = append(story, fmt.Sprintf("%T: %s", what, told(do)))
			failed = failed || what == any(refusal)
			if (full || before.problem != nil) && (do.row != nil || do.columns != nil) {
				t.Fatalf("seed %d: a row after the end: %q", seed, story)
			}
			if do.cancel {
				cancels++
			}
			syncs += strings.Count(told(do), "Sync")
			if e.phase == over || (syncs == 1) != (e.phase == ending) || syncs > 1 || cancels > 1 || cancels == 1 && e.batch != allRows {
				t.Fatalf("seed %d: phase %d, %d times over, %d cancels: %q", seed, e.phase, syncs, cancels, story)
			}
			if (full || failed) && syncs == 0 && e.problem == nil {
				t.Fatalf("seed %d: a problem is lost: %q", seed, story)
			}
		}
		if syncs == 1 {
			ended++
		}
		problem := e.problem
		if e, _ = e.next(ready); e.phase != over || !errors.Is(e.problem, problem) {
			t.Fatalf("seed %d: phase %d, %v: %q", seed, e.phase, e.problem, story)
		}
	}
	if ended < 1000 {
		t.Errorf("only %d ended", ended)
	}
}

// The driver uses the memory of a message again for the next one.
func TestRowsAreCopies(t *testing.T) {
	e, _ := ask("select 1", 2)
	e, _ = e.next(oneColumn)
	message := rows("1").(*pgproto3.DataRow)
	_, do := e.next(message)
	message.Values[0][0] = 'x'
	if told(do) != "row[1]" {
		t.Error(told(do))
	}
}
