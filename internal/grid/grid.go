// Package grid measures and scrolls tables of database values. The core and
// the renderer share it, so that they agree on what is in sight.
package grid

import (
	"encoding/hex"
	"strings"
	"unicode"

	"github.com/charmbracelet/x/ansi"

	"flat9.dev/nvsql/internal/db"
)

// MaxWidth is the widest a column gets, in cells.
const MaxWidth = 40

// Gap is the space between two columns, in cells.
const Gap = 3

// Pad is the part of the gap that belongs to the cell on either side.
const Pad = 1

// Text shows a value on one line of at most MaxWidth cells.
func Text(value db.Value) string { return TextUpTo(value, MaxWidth) }

// TextUpTo is like Text, for another width.
func TextUpTo(value db.Value, width int) string {
	switch value.Kind {
	case db.Null:
		return "NULL"
	case db.Binary:
		return shorten("0x"+hex.EncodeToString([]byte(clip(value.Text, width))), width)
	case db.Text, db.Number:
	}
	return shorten(Clean(clip(value.Text, clipBytes)), width)
}

// Whole returns all of a value, for use elsewhere. It is not safe to print.
func Whole(value db.Value) string {
	switch value.Kind {
	case db.Null:
		return "NULL"
	case db.Binary:
		return "0x" + hex.EncodeToString([]byte(value.Text))
	case db.Text, db.Number:
	}
	return value.Text
}

// clipBytes is plenty for MaxWidth cells, even of emoji made of many parts.
const clipBytes = 2048

// clip keeps the cost of a huge value down.
func clip(text string, length int) string { return text[:min(len(text), length)] }

func shorten(text string, width int) string { return ansi.Truncate(text, width, "…") }

// Clean makes text from a database safe to print. Raw control characters could
// move the cursor or reprogram the terminal.
func Clean(text string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r < 0x20:
			return 0x2400 + r // the picture of a control character
		case r == 0x7f:
			return '␡'
		case unicode.IsControl(r), unicode.Is(unicode.Bidi_Control, r):
			return unicode.ReplacementChar
		}
		return r // broken UTF-8 has become the replacement character already
	}, text)
}

// Widths returns the width of each column.
func Widths(result db.Result) []int { return WidthsUpTo(result, MaxWidth) }

// WidthsUpTo is like Widths, for wider or narrower columns.
func WidthsUpTo(result db.Result, width int) []int {
	widths := make([]int, len(result.Columns))
	for i, name := range result.Columns {
		widths[i] = max(ansi.StringWidth(Text(db.Value{Kind: db.Text, Text: name})), 1)
	}
	for _, row := range result.Rows {
		for i, value := range row {
			widths[i] = max(widths[i], ansi.StringWidth(TextUpTo(value, width)))
		}
	}
	return widths
}

// ScrollRows returns the first row to show, moving as little as possible from
// top, so that the cursor is among the visible ones and no space is wasted.
func ScrollRows(top, cursor, visible, count int) int {
	visible = max(visible, 1)
	top = max(min(top, cursor), cursor-visible+1)
	return max(min(top, count-visible), 0)
}

// ScrollColumns returns the first column to show, moving as little as possible
// from left, so that the cursor's column is in sight.
func ScrollColumns(left, cursor int, widths []int, visible int) int {
	if cursor >= len(widths) {
		return 0
	}
	first, used := cursor, widths[cursor]
	for first > left && used+Gap+widths[first-1] <= visible {
		first--
		used += Gap + widths[first]
	}
	return first
}
