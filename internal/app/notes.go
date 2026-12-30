package app

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/grid"
)

// causes are the kinds of work that take long once there are many rows.
var causes = []struct {
	work    db.Work
	note    string
	least   float64 // rows, for a note
	reads   bool    // the rows are its own, not those it gets from below
	unknown bool    // worth a note even if the database doesn't tell how many
}{
	{db.ReadsTable, "whole table", 1000, true, true},
	{db.ReadsIndex, "whole index", 1000, true, false},
	{db.Sorts, "big sort", 10_000, false, false},
	{db.Stores, "big temporary table", 10_000, false, false},
}

// gathering is work that needs all rows from below before it gives any.
var gathering = []db.Work{db.Sorts, db.Stores, db.Gathers}

const (
	farOff    = 10   // times that an estimate is wrong, for a note
	fewRows   = 100  // are never worth one
	mostTimes = 1e9  // is as far as we count
	slow      = 10.0 // milliseconds for the whole plan; less is not worth a look
	muchTime  = 0.4  // of all, for a single step
)

// amount reads a number that a database gave us.
func amount(value db.Value) (float64, bool) {
	number, err := strconv.ParseFloat(value.Text, 64)
	if value.Kind != db.Number || err != nil || math.IsNaN(number) || number < 0 || number > math.MaxFloat64 {
		return 0, false
	}
	return number, true
}

// fact is what matters about a step.
type fact struct {
	parent   int  // -1 at the top
	early    bool // it need not give all its rows
	measured bool
	loops    float64
	rows     float64 // in all loops
	known    bool    // whether we know the rows
	read     float64 // like rows, but before it filters them
	readable bool    // whether we know that
	rereads  bool    // rows may count several times
}

func facts(steps []db.Step) []fact {
	found := make([]fact, len(steps))
	var above []int // the steps that the current one is part of
	for i, step := range steps {
		for len(above) > 0 && steps[above[len(above)-1]].Depth >= step.Depth {
			above = above[:len(above)-1]
		}
		f := fact{parent: -1, loops: 1}
		if len(above) > 0 {
			f.parent = above[len(above)-1]
			work, first := steps[f.parent].Does, f.parent == i-1
			gathers := slices.ContainsFunc(work, func(w db.Work) bool { return slices.Contains(gathering, w) })
			f.early = slices.Contains(work, db.StopsEarly) ||
				slices.Contains(work, db.FindsFirst) && !first ||
				found[f.parent].early && !gathers
			f.rereads = slices.Contains(work, db.Rereads) && !first
		}
		above = append(above, i)

		f.rows, f.known = amount(step.Rows)
		f.read, f.readable = amount(step.Read)
		if loops, ok := amount(step.Measured.Loops); ok {
			rows, known := amount(step.Measured.Rows)
			f.measured, f.loops, f.rows, f.known = true, loops, rows*loops, known || loops == 0
			read, known := amount(step.Measured.Read)
			f.read, f.readable = read*loops, known
		}
		if !f.readable {
			f.read, f.readable = f.rows, f.known
		}
		found[i] = f
	}
	return found
}

// notes says for each step of a plan why it is worth a look, if it is.
func notes(steps []db.Step) []string {
	all := facts(steps)
	found := make([][]string, len(steps))
	for i := range steps {
		found[i] = workNotes(steps, all, i)
	}
	for i, note := range estimateNotes(steps, all) {
		found[i] = append(found[i], note)
	}
	if i, note := timeNote(steps, all); note != "" {
		found[i] = append(found[i], note)
	}
	texts := make([]string, len(steps))
	for i := range texts {
		texts[i] = strings.Join(found[i], ", ")
	}
	return texts
}

func workNotes(steps []db.Step, all []fact, i int) []string {
	var found []string
	own := all[i]
	from := fact{} // what it gets, or if we don't know, what it makes of that
	for _, below := range all[i+1:] {
		if below.parent == i && below.known {
			from.rows, from.known = max(from.rows, below.rows), true
		}
	}
	if !from.known {
		from = own
	}
	for _, cause := range causes {
		f := from
		if cause.reads {
			f.rows, f.known = own.read, own.readable
		}
		many := f.known && f.rows >= cause.least || !f.known && cause.unknown
		stops := cause.reads && own.early && !own.measured
		if !slices.Contains(steps[i].Does, cause.work) || !many || stops {
			continue
		}
		note := cause.note
		if cause.reads && own.measured && own.loops >= 2 && !slices.Contains(steps[i].Does, db.Shares) {
			note += ", " + times(own.loops) + " times"
		}
		found = append(found, note)
	}
	return found
}

// estimateNotes finds the estimates that were far off. A wrong one spoils those
// of all steps above it, so only the deepest counts.
func estimateNotes(steps []db.Step, all []fact) map[int]string {
	found := map[int]string{}
	spoiled := make([]bool, len(steps))
	for i := len(steps) - 1; i >= 0; i-- {
		expected, known := amount(steps[i].Rows)
		rows, counted := amount(steps[i].Measured.Rows)
		if known && counted && all[i].loops > 0 && !spoiled[i] && max(expected, rows) >= fewRows {
			over, under := expected/max(rows, 1), rows/max(expected, 1)
			switch {
			case over >= farOff && !all[i].early:
				found[i] = "expected " + times(over) + "× too many"
			case under >= farOff && !all[i].rereads:
				found[i] = "expected " + times(under) + "× too few"
			}
		}
		if parent := all[i].parent; parent >= 0 && (spoiled[i] || found[i] != "") {
			spoiled[parent] = true
		}
	}
	return found
}

// timeNote finds the step that takes most of the time by itself, without the
// steps below it. If those took longer than the step itself, some time counts twice, and
// nobody knows whose it is.
func timeNote(steps []db.Step, all []fact) (index int, note string) {
	below := make([]float64, len(steps)) // the time of the steps right below
	total, most, twice := 0.0, 0.0, 0.0
	for i := len(steps) - 1; i >= 0; i-- {
		millis, known := amount(steps[i].Measured.Millis)
		if !known {
			millis = below[i]
		}
		own := millis - below[i]
		if own > most {
			index, most = i, own
		}
		twice = max(twice, -own)
		if all[i].parent >= 0 {
			below[all[i].parent] += millis
		} else {
			total += millis
		}
	}
	if total < slow || total > math.MaxFloat64 || most < muchTime*total || twice > muchTime*total {
		return 0, ""
	}
	return index, fmt.Sprintf("%.0f%% of the time", 100*min(most/total, 1))
}

func times(number float64) string { return grid.Digits(int(math.Round(min(number, mostTimes)))) }
