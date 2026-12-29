package screen

import (
	"reflect"
	"testing"
)

func TestDecode(t *testing.T) {
	list := func(items ...any) []any { return items }
	tests := []struct {
		name string
		in   [][]any
		want []Change
	}{
		{name: "a line: styles carry over, repeats expand, wide characters keep an empty half",
			in: [][]any{{"grid_line", list(int64(1), int64(2), int64(5), list(
				list("a", int64(7)), list("b"), list("-", int64(3), int64(3)), list("日"), list("")), false)}},
			want: []Change{Draw{At: Position{X: 5, Y: 2}, Cells: []Cell{
				{"a", 7}, {"b", 7}, {"-", 3}, {"-", 3}, {"-", 3}, {"日", 3}, {"", 3}}}}},
		{name: "one event can hold several calls, in order",
			in:   [][]any{{"grid_cursor_goto", list(int64(1), int64(4), int64(2)), list(int64(1), int64(0), int64(9))}, {"flush", list()}},
			want: []Change{MoveCursor{To: Position{X: 2, Y: 4}}, MoveCursor{To: Position{X: 9}}}},
		{name: "integers may arrive unsigned",
			in: [][]any{{"grid_resize", list(uint64(1), uint64(80), int64(24))}}, want: []Change{Resize{Width: 80, Height: 24}}},
		{name: "scroll", in: [][]any{{"grid_scroll", list(int64(1), int64(0), int64(20), int64(3), int64(80), int64(-1), int64(0))}},
			want: []Change{Scroll{Top: 0, Bottom: 20, Left: 3, Right: 80, Lines: -1}}},
		{name: "style", in: [][]any{{"hl_attr_define", list(int64(9), map[string]any{
			"foreground": int64(0), "special": int64(0xff0000), "bold": true, "undercurl": true, "blend": int64(10)}, map[string]any{}, list())}},
			want: []Change{DefineStyle{ID: 9, Style: Style{
				Foreground: Color{Set: true}, Special: Color{Set: true, RGB: 0xff0000}, Bold: true, Underline: Curly},
				Palette: Style{Foreground: Color{Set: true}, Special: Color{Set: true, RGB: 0xff0000}}}}},
		{name: "palette colours come first, attributes are their own", in: [][]any{{"hl_attr_define", list(int64(9), map[string]any{
			"foreground": int64(1), "background": int64(2), "bold": true}, map[string]any{"foreground": int64(5), "reverse": true}, list())}},
			want: []Change{DefineStyle{ID: 9,
				Style:   Style{Foreground: Color{Set: true, RGB: 1}, Background: Color{Set: true, RGB: 2}, Bold: true},
				Palette: Style{Foreground: Color{Set: true, Palette: true, Index: 5}, Background: Color{Set: true, RGB: 2}, Reverse: true}}}},
		{name: "default colours, -1 meaning unset", in: [][]any{{"default_colors_set", list(int64(0xffffff), int64(-1), int64(0xff0000), int64(0), int64(0))}},
			want: []Change{SetDefault{Style: Style{Foreground: Color{Set: true, RGB: 0xffffff}, Special: Color{Set: true, RGB: 0xff0000}}}}},
		{name: "cursor looks", in: [][]any{
			{"mode_info_set", list(true, list(
				map[string]any{"cursor_shape": "block", "blinkon": int64(0)},
				map[string]any{"cursor_shape": "vertical", "blinkon": int64(500), "blinkoff": int64(500)},
				map[string]any{"name": "statusline_hover"}))},
			{"mode_change", list("insert", int64(1))}, {"busy_start", list()}, {"busy_stop", list()}},
			want: []Change{DefineCarets{Carets: []Caret{{Shape: Block}, {Shape: Vertical, Blink: true}, {Shape: Block}}},
				ChangeMode{Name: "insert", Caret: 1}, SetBusy{Busy: true}, SetBusy{Busy: false}}},
		{name: "clear", in: [][]any{{"grid_clear", list(int64(1))}}, want: []Change{Clear{}}},
		{name: "events we don't draw", in: [][]any{{"option_set", list("guifont", "")}, {"win_viewport", list(int64(1))}, {"new_in_nvim_99", list()}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Decode(tt.in)
			if err != nil {
				t.Fatalf("error: %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("\n got %+v\nwant %+v", got, tt.want)
			}
		})
	}
}

// One bad event must not cost us the rest of the frame.
func TestDecodeReportsBadEventsAndKeepsGoodOnes(t *testing.T) {
	bad := [][]any{
		{}, {42}, {"grid_line"}, {"grid_line", "nope"}, {"grid_line", []any{int64(1)}},
		{"grid_line", []any{int64(1), int64(0), int64(0), []any{[]any{}}}},
		{"grid_line", []any{int64(1), int64(0), int64(0), []any{[]any{"x", int64(0), int64(1 << 40)}}}},
		{"grid_resize", []any{int64(1), "80", int64(24)}},
		{"mode_info_set", []any{true, []any{"x"}}},
		{"hl_attr_define", []any{int64(1), "x"}},
	}
	good := []any{"grid_clear", []any{int64(1)}}
	for _, event := range bad {
		got, err := Decode([][]any{event, good})
		if !reflect.DeepEqual(got, []Change{Clear{}}) {
			t.Errorf("%v: got %+v, want only the good event", event, got)
		}
		if empty := len(event) == 1 && event[0] == "grid_line"; err == nil && !empty {
			t.Errorf("%v: no error", event)
		}
	}
}
