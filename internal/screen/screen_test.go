package screen

import (
	"reflect"
	"strings"
	"testing"
)

// grid returns a screen showing the given rows, all of the same width.
func grid(rows ...string) Screen {
	changes := []Change{Resize{Width: len(rows[0]), Height: len(rows)}}
	for y, row := range rows {
		changes = append(changes, Draw{At: Position{Y: y}, Cells: cells(row, 0)})
	}
	return Screen{}.Apply(changes)
}

func cells(text string, style int) []Cell {
	var out []Cell
	for _, r := range text {
		out = append(out, Cell{Text: string(r), Style: style})
	}
	return out
}

func text(s Screen) []string {
	rows := make([]string, len(s.Rows))
	for y, row := range s.Rows {
		for _, cell := range row {
			rows[y] += cell.Text
		}
	}
	return rows
}

func TestApplyDrawsRows(t *testing.T) {
	five := grid("aaaa", "bbbb", "cccc", "dddd", "eeee")
	tests := []struct {
		name    string
		changes []Change
		want    []string
	}{
		{name: "draw in the middle of a row", changes: []Change{Draw{At: Position{X: 1, Y: 2}, Cells: cells("XY", 0)}},
			want: []string{"aaaa", "bbbb", "cXYc", "dddd", "eeee"}},
		{name: "scroll up", changes: []Change{Scroll{Bottom: 5, Right: 4, Lines: 2}},
			want: []string{"cccc", "dddd", "eeee", "dddd", "eeee"}},
		{name: "scroll down", changes: []Change{Scroll{Bottom: 5, Right: 4, Lines: -2}},
			want: []string{"aaaa", "bbbb", "aaaa", "bbbb", "cccc"}},
		{name: "scroll part of the grid, as in a split", changes: []Change{Scroll{Top: 1, Bottom: 4, Left: 1, Right: 3, Lines: 1}},
			want: []string{"aaaa", "bccb", "cddc", "dddd", "eeee"}},
		{name: "clear", changes: []Change{Clear{}},
			want: []string{"    ", "    ", "    ", "    ", "    "}},
		{name: "grow keeps the content", changes: []Change{Resize{Width: 6, Height: 6}},
			want: []string{"aaaa  ", "bbbb  ", "cccc  ", "dddd  ", "eeee  ", "      "}},
		{name: "shrink crops", changes: []Change{Resize{Width: 2, Height: 2}}, want: []string{"aa", "bb"}},
		{name: "drawing outside the grid is ignored", changes: []Change{
			Draw{At: Position{X: 3, Y: 0}, Cells: cells("XYZ", 0)},
			Draw{At: Position{X: 0, Y: 9}, Cells: cells("X", 0)},
			Draw{At: Position{X: -1, Y: -1}, Cells: cells("X", 0)},
			Scroll{Top: -3, Bottom: 99, Left: -1, Right: 99, Lines: 99},
		}, want: []string{"aaaX", "bbbb", "cccc", "dddd", "eeee"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := five.Apply(tt.changes)
			if !reflect.DeepEqual(text(got), tt.want) {
				t.Errorf("got\n%s\nwant\n%s", strings.Join(text(got), "\n"), strings.Join(tt.want, "\n"))
			}
			if want := len(got.Rows); got.Height != want {
				t.Errorf("height = %d with %d rows", got.Height, want)
			}
		})
	}
}

// Old states must stay valid, or comparing and replaying them is worthless.
func TestApplyLeavesTheOldScreenAlone(t *testing.T) {
	old := grid("aaaa", "bbbb", "cccc").Apply([]Change{DefineStyle{ID: 1, Style: Style{Bold: true}}})
	copyOfOld := grid("aaaa", "bbbb", "cccc").Apply([]Change{DefineStyle{ID: 1, Style: Style{Bold: true}}})
	if len(old.Rows) != 3 || !old.Styles[1].Bold {
		t.Fatalf("setup failed: %+v", old)
	}

	old.Apply([]Change{
		Draw{At: Position{X: 1, Y: 1}, Cells: cells("XX", 3)},
		Scroll{Bottom: 3, Right: 4, Lines: 1},
		Scroll{Bottom: 3, Left: 1, Right: 3, Lines: -1},
		Draw{At: Position{Y: 0}, Cells: cells("ZZZZ", 3)},
		DefineStyle{ID: 1, Style: Style{Italic: true}},
		DefineStyle{ID: 2, Style: Style{Italic: true}},
		Clear{},
		Resize{Width: 2, Height: 1},
	})
	if !reflect.DeepEqual(old, copyOfOld) {
		t.Errorf("the old screen changed:\n got %+v\nwant %+v", old, copyOfOld)
	}
}

// Rows that share memory after a scroll would make one edit show up twice.
func TestApplyDrawAfterScrollChangesOneRow(t *testing.T) {
	got := grid("aaaa", "bbbb", "cccc").Apply([]Change{
		Scroll{Bottom: 3, Right: 4, Lines: 1},
		Draw{At: Position{X: 0, Y: 2}, Cells: cells("X", 0)},
	})
	if want := []string{"bbbb", "cccc", "Xccc"}; !reflect.DeepEqual(text(got), want) {
		t.Errorf("got %q, want %q", text(got), want)
	}
}

func TestCaretFollowsTheMode(t *testing.T) {
	carets := []Caret{{Shape: Block}, {Shape: Vertical, Blink: true}}
	s := Screen{}.Apply([]Change{DefineCarets{Carets: carets}, ChangeMode{Name: "insert", Caret: 1}, MoveCursor{To: Position{X: 3, Y: 1}}, SetBusy{Busy: true}})
	if s.Mode != "insert" || s.Caret() != carets[1] || s.Cursor != (Position{X: 3, Y: 1}) || !s.Busy {
		t.Errorf("got %+v with caret %+v", s, s.Caret())
	}
	if got := (Screen{CaretNow: 7}).Caret(); got.Shape != Block {
		t.Errorf("unknown mode gives %+v, want a block", got)
	}
}
