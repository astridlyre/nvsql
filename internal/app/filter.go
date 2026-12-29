package app

import (
	"cmp"
	"slices"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/keymap"
	"flat9.dev/nvsql/internal/match"
)

// Filter shows only what fits a pattern in a list, the best first.
type Filter struct {
	Open  bool // the prompt is there, and gets every key
	Input Line
	From  Unfiltered
}

// Unfiltered is what to go back to if the user gives up.
type Unfiltered struct {
	Input Line
	Place int // what was selected, among all
}

// Filtering says whether the prompt of the filter is open.
func Filtering(state State) bool { return state.Detail.Open && state.Detail.Filter.Open }

// Filtered returns the filter of the list that shows, and the columns it looks at.
func Filtered(state State) (match.Pattern, []int) {
	if !state.Detail.Open || state.Detail.List == "" {
		return match.Pattern{}, nil
	}
	return state.Detail.Filter.pattern(), lists[state.Detail.List].filtered
}

func (f Filter) pattern() match.Pattern { return match.Parse(f.Input.Text) }

// place finds a row that shows among all.
func (d Detail) place(row int) int {
	if d.Places == nil {
		return row
	}
	return d.Places[row]
}

// selected is the place of what is selected, or was before the filter found nothing.
func (d Detail) selected() int {
	if len(d.Run.Result.Rows) == 0 {
		return d.Filter.From.Place
	}
	return d.place(d.Run.Row)
}

// fitting returns the places of the rows that fit, the best first. Among equals
// they keep the order of the list, or the latest comes first.
func fitting(pattern match.Pattern, rows [][]db.Value, columns []int, latest bool) []int {
	type found struct {
		place int
		rank  match.Rank
	}
	var fits []found
	texts := make([]string, len(columns))
	for place, row := range rows {
		for i, column := range columns {
			texts[i] = row[column].Text
		}
		if rank, ok := pattern.Rank(texts...); ok {
			fits = append(fits, found{place, rank})
		}
	}
	if latest {
		slices.Reverse(fits)
	}
	slices.SortStableFunc(fits, func(a, b found) int { return cmp.Compare(a.rank, b.rank) })
	places := make([]int, len(fits))
	for i, fit := range fits {
		places[i] = fit.place
	}
	return places
}

// filtered shows what fits, and selects a place if that still shows.
func (d Detail) filtered(place int) Detail {
	kind, pattern := lists[d.List], d.Filter.pattern()
	d.Places, d.Run.Result.Rows = nil, d.Rows
	if !pattern.Empty() {
		d.Places = fitting(pattern, d.Rows, kind.filtered, kind.latest)
		d.Run.Result.Rows = kind.rows(d, d.Places)
		if row := slices.Index(d.Places, place); row >= 0 {
			place = row
		} else {
			place = d.Run.Row
		}
	}
	d.Run.Row = clamp(place, len(d.Run.Result.Rows)-1)
	return d
}

// picked returns the rows at some places as they are.
func (d Detail) picked(places []int) [][]db.Value {
	rows := make([][]db.Value, len(places))
	for i, place := range places {
		rows[i] = d.Rows[place]
	}
	return rows
}

// refill puts another result into the list. moved says where a place is now.
func (d Detail) refill(result db.Result, moved func(place int) int) Detail {
	place := moved(d.selected())
	d.Filter.From.Place = clamp(moved(d.Filter.From.Place), len(result.Rows)-1)
	d.Rows, d.Run.Result = result.Rows, result
	return d.filtered(place)
}

func openFilter(state State) State {
	detail := &state.Detail // our own copy
	if detail.Run.Status != Succeeded || len(detail.Rows) == 0 {
		state.Notice = "There is nothing here to filter."
		return state
	}
	input := detail.Filter.Input
	input.Cursor = len(input.Text)
	detail.Filter = Filter{Open: true, Input: input, From: Unfiltered{Input: input, Place: detail.selected()}}
	return state
}

func pressFilter(state State, event KeyPressed) (State, []Effect) {
	action := keymap.Resolve(Bindings(state), keymap.Filtering, "", event.Key).Action
	input := state.Detail.Filter.Input
	edit := edits[action]
	switch {
	case action == "":
		return typeFilter(state, event.Text), nil
	case action == keymap.EraseLetter && input.Text == "": // as in a search
		return cancelFilter(state), nil
	case action == keymap.EraseWord:
		edit = Line.eraseWord
	case edit == nil:
		return act(state, action)
	}
	return narrow(state, edit(input)), nil
}

func typeFilter(state State, text string) State {
	return narrow(state, state.Detail.Filter.Input.insert(text))
}

// narrow selects the best, or what was selected before if all is there again.
func narrow(state State, input Line) State {
	detail := state.Detail
	changed := input.Text != detail.Filter.Input.Text
	detail.Filter.Input = input
	if changed {
		detail = detail.filtered(detail.Filter.From.Place)
		if detail.Places != nil {
			detail.Run.Row = 0
		}
	}
	state.Detail = detail
	return state
}

// acceptFilter leaves what fits in the list.
func acceptFilter(state State) State {
	state.Detail.Filter.Open = false
	return state
}

func cancelFilter(state State) State {
	from := state.Detail.Filter.From
	state.Detail.Filter.Open, state.Detail.Filter.Input = false, from.Input
	state.Detail = state.Detail.filtered(from.Place)
	return state
}

// endFilter shows all again. What is selected stays so.
func endFilter(state State) State {
	place := state.Detail.selected()
	state.Detail.Filter = Filter{}
	state.Detail = state.Detail.filtered(place)
	return state
}
