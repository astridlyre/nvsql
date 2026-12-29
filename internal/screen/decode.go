package screen

import (
	"errors"
	"fmt"
	"slices"
)

// decoders says how to read the arguments of each event we draw.
var decoders = map[string]func(args) Change{
	"grid_resize": func(a args) Change { return Resize{Width: a.integer(1), Height: a.integer(2)} },
	"grid_clear":  func(args) Change { return Clear{} },
	"grid_line": func(a args) Change {
		return Draw{At: Position{Y: a.integer(1), X: a.integer(2)}, Cells: a.cells(3)}
	},
	"grid_scroll": func(a args) Change {
		return Scroll{Top: a.integer(1), Bottom: a.integer(2), Left: a.integer(3), Right: a.integer(4), Lines: a.integer(5)}
	},
	"grid_cursor_goto": func(a args) Change { return MoveCursor{To: Position{Y: a.integer(1), X: a.integer(2)}} },
	"hl_attr_define": func(a args) Change {
		return DefineStyle{ID: a.integer(0), Style: a.style(1), Palette: a.paletteStyle(1, 2)}
	},
	"default_colors_set": func(a args) Change { return SetDefault{Style: a.defaultStyle()} },
	"mode_info_set":      func(a args) Change { return DefineCarets{Carets: a.carets(1)} },
	"mode_change":        func(a args) Change { return ChangeMode{Name: a.text(0), Caret: a.integer(1)} },
	"busy_start":         func(args) Change { return SetBusy{Busy: true} },
	"busy_stop":          func(args) Change { return SetBusy{Busy: false} },
}

// underlines maps Neovim's attribute names to kinds of underline.
var underlines = map[string]Underline{
	"underline":   Straight,
	"undercurl":   Curly,
	"underdouble": Double,
	"underdotted": Dotted,
	"underdashed": Dashed,
}

// maxRepeat bounds a cell's repeat count, so that a corrupt event can't make
// us allocate without limit. No terminal is this wide.
const maxRepeat = 10_000

// Decode turns the raw events of a Neovim "redraw" notification into changes.
// Each event is a name followed by one argument list per occurrence. Events we
// don't draw are skipped. Malformed events are skipped too and reported in the
// error; the changes returned with it are still good.
func Decode(events [][]any) ([]Change, error) {
	var changes []Change
	var errs []error
	for _, event := range events {
		if len(event) == 0 {
			errs = append(errs, errors.New("event without a name"))
			continue
		}
		name, ok := event[0].(string)
		if !ok {
			errs = append(errs, fmt.Errorf("event name is a %T", event[0]))
			continue
		}
		decoder, ok := decoders[name]
		if !ok {
			continue
		}
		for _, call := range event[1:] {
			change, err := decodeCall(decoder, call)
			if err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", name, err))
				continue
			}
			changes = append(changes, change)
		}
	}
	return changes, errors.Join(errs...)
}

func decodeCall(decoder func(args) Change, call any) (Change, error) {
	values, ok := call.([]any)
	if !ok {
		return nil, fmt.Errorf("arguments are a %T", call)
	}
	var err error
	change := decoder(args{values: values, err: &err})
	return change, err
}

// args reads the arguments of one call. The first problem lands in err and
// later reads return zero values, which keeps the decoders above short.
type args struct {
	values []any
	err    *error
}

func (a args) fail(format string, values ...any) {
	if *a.err == nil {
		*a.err = fmt.Errorf(format, values...)
	}
}

func (a args) at(i int) any {
	if i >= len(a.values) {
		a.fail("argument %d is missing", i)
		return nil
	}
	return a.values[i]
}

func (a args) integer(i int) int {
	n, ok := toInt(a.at(i))
	if !ok {
		a.fail("argument %d is a %T, want an integer", i, a.at(i))
	}
	return n
}

func (a args) text(i int) string {
	text, ok := a.at(i).(string)
	if !ok {
		a.fail("argument %d is a %T, want text", i, a.at(i))
	}
	return text
}

func (a args) list(i int) []any {
	list, ok := a.at(i).([]any)
	if !ok {
		a.fail("argument %d is a %T, want a list", i, a.at(i))
	}
	return list
}

// cells reads [text, style, repeat] triples. A missing style means the same
// one as the cell before.
func (a args) cells(i int) []Cell {
	var cells []Cell
	style := 0
	for _, item := range a.list(i) {
		values, _ := item.([]any)
		cell := args{values: values, err: a.err}
		text := cell.text(0)
		if len(values) > 1 {
			style = cell.integer(1)
		}
		repeat := 1
		if len(values) > 2 {
			repeat = cell.integer(2)
		}
		if repeat < 0 || repeat > maxRepeat {
			a.fail("a cell repeats %d times", repeat)
		}
		if *a.err != nil {
			return nil
		}
		cells = append(cells, slices.Repeat([]Cell{{Text: text, Style: style}}, repeat)...)
	}
	return cells
}

func (a args) style(i int) Style {
	attributes, ok := a.at(i).(map[string]any)
	if !ok {
		a.fail("argument %d is a %T, want a map", i, a.at(i))
		return Style{}
	}
	on := func(name string) bool { return attributes[name] == true }
	style := Style{
		Foreground:    toColor(attributes["foreground"]),
		Background:    toColor(attributes["background"]),
		Special:       toColor(attributes["special"]),
		Bold:          on("bold"),
		Italic:        on("italic"),
		Reverse:       on("reverse"),
		Strikethrough: on("strikethrough"),
		Dim:           on("dim"),
	}
	for name, underline := range underlines {
		if on(name) {
			style.Underline = underline
		}
	}
	return style
}

// paletteStyle reads the style for terminals with a palette. Where that has no
// colour it takes the exact one.
func (a args) paletteStyle(exact, palette int) Style {
	style, fallback := a.style(palette), a.style(exact)
	attributes, _ := a.at(palette).(map[string]any)
	style.Foreground = toPaletteColor(attributes["foreground"], fallback.Foreground)
	style.Background = toPaletteColor(attributes["background"], fallback.Background)
	style.Special = fallback.Special // there is no palette version
	return style
}

func toPaletteColor(value any, fallback Color) Color {
	n, ok := toInt(value)
	if !ok || n < 0 || n > 255 {
		return fallback
	}
	return Color{Set: true, Palette: true, Index: uint8(n)}
}

func (a args) defaultStyle() Style {
	return Style{Foreground: toColor(a.at(0)), Background: toColor(a.at(1)), Special: toColor(a.at(2))}
}

func (a args) carets(i int) []Caret {
	var carets []Caret
	for _, item := range a.list(i) {
		mode, ok := item.(map[string]any)
		if !ok {
			a.fail("a mode is a %T, want a map", item)
			return nil
		}
		caret := Caret{Shape: Block}
		if shape, ok := mode["cursor_shape"].(string); ok {
			caret.Shape = Shape(shape)
		}
		on, _ := toInt(mode["blinkon"])
		caret.Blink = on > 0
		carets = append(carets, caret)
	}
	return carets
}

// toColor reads a colour. Neovim leaves unset colours out or sends -1.
func toColor(value any) Color {
	n, ok := toInt(value)
	if !ok || n < 0 {
		return Color{}
	}
	return Color{Set: true, RGB: uint32(n & 0xffffff)}
}

// toInt accepts both integer types MessagePack decodes to.
func toInt(value any) (int, bool) {
	switch n := value.(type) {
	case int64:
		return int(n), true
	case uint64:
		return int(n), true
	}
	return 0, false
}
