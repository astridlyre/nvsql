package app

import (
	"math/rand/v2"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"flat9.dev/nvsql/internal/db"
)

// does is a step with estimates.
func does(depth int, rows string, work ...db.Work) db.Step {
	step := db.Step{Depth: depth, Text: "x", Does: work}
	if rows != "" {
		step.Rows = number(rows)
	}
	return step
}

func went(step db.Step, rows, loops, millis string) db.Step {
	step.Measured = db.Measured{Rows: number(rows), Loops: number(loops), Millis: number(millis)}
	return step
}

func looksAt(step db.Step, expected, measured string) db.Step {
	if expected != "" {
		step.Read = number(expected)
	}
	if measured != "" {
		step.Measured.Read = number(measured)
	}
	return step
}

func TestNotes(t *testing.T) {
	never := does(1, "50000", db.ReadsTable)
	never.Measured.Loops = number("0")
	for _, tt := range []struct {
		name  string
		steps []db.Step
		want  []string
	}{
		{"nothing special", []db.Step{does(0, "500000"), does(1, "3")}, []string{"", ""}},
		{"a big table", []db.Step{does(0, "1000", db.ReadsTable)}, []string{"whole table"}},
		{"a small one", []db.Step{does(0, "999", db.ReadsTable)}, []string{""}},
		{"a table of unknown size", []db.Step{does(0, "", db.ReadsTable)}, []string{"whole table"}},
		{"an index", []db.Step{does(0, "1000", db.ReadsIndex)}, []string{"whole index"}},
		{"an index of unknown size", []db.Step{does(0, "", db.ReadsIndex)}, []string{""}},
		{"a sort", []db.Step{does(0, "", db.Sorts), does(1, "10000")}, []string{"big sort", ""}},
		{"a sort of little", []db.Step{does(0, "", db.Sorts), does(1, "9999"), does(2, "50000")}, []string{"", "", ""}},
		{"a sort of who knows what", []db.Step{does(0, "", db.Sorts)}, []string{""}},
		{"many rows become few", []db.Step{does(0, "7", db.Stores), does(1, "10000")}, []string{"big temporary table", ""}},
		{"several at once", []db.Step{does(0, "10000", db.ReadsTable, db.Stores, db.Sorts)}, []string{"whole table, big sort, big temporary table"}},

		{"a limit stops the scan", []db.Step{does(0, "3", db.StopsEarly), does(1, "20000", db.ReadsTable)}, []string{"", ""}},
		{"a limit after a sort doesn't", []db.Step{does(0, "3", db.StopsEarly), does(1, "20000", db.Sorts), does(2, "20000", db.ReadsTable)}, []string{"", "big sort", "whole table"}},
		{"a limit elsewhere doesn't", []db.Step{does(0, ""), does(1, "3", db.StopsEarly), does(1, "20000", db.ReadsTable)}, []string{"", "", "whole table"}},
		{"the limit came too late", []db.Step{went(does(0, "3", db.StopsEarly), "3", "1", "2"), went(does(1, "20000", db.ReadsTable), "19000", "1", "1")}, []string{"", "whole table"}},
		{"the limit came in time", []db.Step{went(does(0, "3", db.StopsEarly), "3", "1", "2"), went(does(1, "20000", db.ReadsTable), "15", "1", "1")}, []string{"", ""}},

		{"a limit after counting doesn't", []db.Step{does(0, "1", db.StopsEarly), does(1, "1", db.Gathers), does(2, "20000", db.ReadsTable)}, []string{"", "", "whole table"}},
		{"only the inner side stops", []db.Step{does(0, "3", db.FindsFirst), does(1, "20000", db.ReadsTable), does(1, "20000", db.ReadsTable)}, []string{"", "whole table", ""}},
		{"unless there is a limit too", []db.Step{does(0, "3", db.StopsEarly), does(1, "3", db.FindsFirst), does(2, "20000", db.ReadsTable), does(2, "20000", db.ReadsTable)}, []string{"", "", "", ""}},
		{"what happened counts", []db.Step{went(does(0, "5000", db.ReadsTable), "600", "1", "1")}, []string{""}},
		{"again and again", []db.Step{went(does(0, "300", db.ReadsTable), "300", "4000", "1")}, []string{"whole table, 4,000 times"}},
		{"never carried out", []db.Step{does(0, "1"), never}, []string{"", ""}},

		{"few rows of many", []db.Step{looksAt(does(0, "7", db.ReadsTable), "50000", "")}, []string{"whole table"}},
		{"few of many, as it went", []db.Step{looksAt(went(does(0, "7", db.ReadsTable), "7", "1", "1"), "", "50000")}, []string{"whole table"}},
		{"few of few, but often", []db.Step{looksAt(went(does(0, "1", db.ReadsTable), "1", "4000", "1"), "", "300")}, []string{"whole table, 4,000 times"}},
		{"not as many as expected", []db.Step{looksAt(went(does(0, "7", db.ReadsTable), "7", "1", "1"), "50000", "70")}, []string{""}},
		{"what it reads is no wrong estimate", []db.Step{looksAt(went(does(0, "200"), "200", "1", "1"), "9", "50000")}, []string{""}},
		{"what it reads is not what is sorted", []db.Step{does(0, "7", db.Sorts), looksAt(does(1, "7"), "50000", "")}, []string{"", ""}},
		{"processes share it", []db.Step{went(does(0, "9000", db.ReadsTable, db.Shares), "9000", "3", "1")}, []string{"whole table"}},
		{"rows that are sorted once", []db.Step{does(0, "9", db.Rereads), went(does(1, "99"), "99", "1", "1"), went(does(1, "99", db.Sorts), "50000", "1", "1"), went(does(2, "99"), "99", "1", "1")}, []string{"", "", "", ""}},
		{"but not too few of the first", []db.Step{does(0, "9", db.Rereads), went(does(1, "99"), "50000", "1", "1")}, []string{"", "expected 505× too few"}},

		{"too many expected", []db.Step{went(does(0, "811"), "1", "1", "1")}, []string{"expected 811× too many"}},
		{"none at all", []db.Step{went(does(0, "2000"), "0", "1", "1")}, []string{"expected 2,000× too many"}},
		{"too few expected", []db.Step{went(does(0, "5"), "5000", "1", "1")}, []string{"expected 1,000× too few"}},
		{"nearly right", []db.Step{went(does(0, "900"), "100", "1", "1")}, []string{""}},
		{"wrong, but only a few rows", []db.Step{went(does(0, "99"), "1", "1", "1")}, []string{""}},
		{"only where it starts", []db.Step{
			went(does(0, "8000"), "1", "1", "1"), went(does(1, "8000"), "1", "1", "1"), went(does(2, "8000"), "8000", "1", "1"), went(does(1, "9000"), "9", "1", "1"),
		}, []string{"", "expected 8,000× too many", "", "expected 1,000× too many"}},
		{"cut off by a limit", []db.Step{went(does(0, "3", db.StopsEarly), "3", "1", "1"), went(does(1, "9000"), "4", "1", "1")}, []string{"", ""}},
		{"too few despite a limit", []db.Step{went(does(0, "3", db.StopsEarly), "3", "1", "1"), went(does(1, "9"), "9000", "1", "1")}, []string{"", "expected 1,000× too few"}},

		{"where the time goes", []db.Step{went(does(0, ""), "1", "1", "100"), went(does(1, ""), "1", "1", "95"), went(does(2, ""), "1", "1", "10"), went(does(2, ""), "1", "1", "5")},
			[]string{"", "80% of the time", "", ""}},
		{"a step without a time", []db.Step{went(does(0, ""), "1", "1", "100"), does(1, ""), went(does(2, ""), "1", "1", "90")}, []string{"", "", "90% of the time"}},
		{"time that counts twice", []db.Step{went(does(0, ""), "1", "1", "100"), went(does(1, ""), "1", "1", "95"), went(does(1, ""), "1", "1", "90")}, []string{"", "", ""}},
		{"it was quick", []db.Step{went(does(0, ""), "1", "1", "9.9")}, []string{""}},
		{"evenly spread", []db.Step{went(does(0, ""), "1", "1", "90"), went(does(1, ""), "1", "1", "60"), went(does(2, ""), "1", "1", "30")}, []string{"", "", ""}},
		{"several trees", []db.Step{went(does(0, ""), "1", "1", "20"), does(0, ""), went(does(1, ""), "1", "1", "80")}, []string{"", "", "80% of the time"}},
	} {
		if got := notes(tt.steps); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s:\ngot  %q\nwant %q", tt.name, got, tt.want)
		}
	}
}

// Whatever a database says, there is one note per step, and at most one step
// takes most of the time.
func TestNotesOnAnyPlan(t *testing.T) {
	random := rand.New(rand.NewPCG(7, 8)) //nolint:gosec // only makes up plans
	value := func() db.Value {
		return []db.Value{{}, number("0"), number("7"), number("1e300"), number("-5"), number("NaN"), number("x"), number(strconv.Itoa(random.IntN(100000)))}[random.IntN(8)]
	}
	works := []db.Work{db.ReadsTable, db.ReadsIndex, db.Sorts, db.Stores, db.StopsEarly, db.FindsFirst, db.Gathers, db.Shares, db.Rereads}
	for range 5000 {
		plan := make([]db.Step, random.IntN(12))
		for i := range plan {
			plan[i] = db.Step{Depth: random.IntN(5), Rows: value(), Read: value(), Does: works[random.IntN(len(works)):][:1], Measured: db.Measured{Rows: value(), Read: value(), Loops: value(), Millis: value()}}
		}
		got := notes(plan)
		times := 0
		for _, note := range got {
			times += strings.Count(note, "of the time")
			if strings.Contains(note, "NaN") || strings.Contains(note, "Inf") || strings.Contains(note, "-") {
				t.Fatalf("%q for %+v", note, plan)
			}
		}
		if len(got) != len(plan) || times > 1 {
			t.Fatalf("%q for %+v", got, plan)
		}
	}
}

func TestPlanHasNotes(t *testing.T) {
	state, _ := play(planner(), []Event{wantPlan, Explained{ID: 1, Steps: []db.Step{does(0, "5"), does(1, "20000", db.ReadsTable)}}})
	run := Shown(state)
	if !reflect.DeepEqual(run.Result.Columns, []string{"rows", "note", "step"}) || run.Notes != "note" ||
		run.Result.Rows[0][1].Kind != db.Null || run.Result.Rows[1][1].Text != "whole table" {
		t.Errorf("notes in %q: %+v", run.Notes, run.Result)
	}
	// Without any, there is no column for them.
	state, _ = play(planner(), []Event{wantPlan, Explained{ID: 1, Steps: []db.Step{does(0, "5")}}})
	if got := Shown(state).Result.Columns; !reflect.DeepEqual(got, []string{"rows", "step"}) {
		t.Errorf("columns %q", got)
	}
}
