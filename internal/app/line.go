package app

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"flat9.dev/nvsql/internal/keymap"
)

// Line is a text being edited. Cursor is a byte offset in it.
type Line struct {
	Text   string
	Cursor int
}

// edits says what each action does to a line.
var edits = map[keymap.Action]func(Line) Line{
	keymap.EraseLetter: func(l Line) Line { return l.keep(l.Cursor-l.previous(), l.Cursor) },
	keymap.EraseNext:   func(l Line) Line { return l.keep(l.Cursor, l.Cursor+l.next()) },
	keymap.EraseWord:   func(l Line) Line { return l.keep(wordStart(l.before()), l.Cursor) },
	keymap.EraseBefore: func(l Line) Line { return l.keep(0, l.Cursor) },
	keymap.CursorLeft:  func(l Line) Line { return Line{l.Text, l.Cursor - l.previous()} },
	keymap.CursorRight: func(l Line) Line { return Line{l.Text, l.Cursor + l.next()} },
	keymap.CursorStart: func(l Line) Line { return Line{l.Text, 0} },
	keymap.CursorEnd:   func(l Line) Line { return Line{l.Text, len(l.Text)} },
}

// keep takes out what is between from and to, and puts the cursor there.
func (l Line) keep(from, to int) Line { return Line{l.Text[:from] + l.Text[to:], from} }

// previous and next measure the letters around the cursor.
func (l Line) previous() int { _, size := utf8.DecodeLastRuneInString(l.before()); return size }
func (l Line) next() int     { _, size := utf8.DecodeRuneInString(l.after()); return size }

// wordStart finds where the last part of a path starts.
func wordStart(path string) int { return strings.LastIndex(strings.TrimSuffix(path, "/"), "/") + 1 }

// eraseWord erases a word and the spaces after it, as Vim does.
func (l Line) eraseWord() Line {
	return l.keep(strings.LastIndex(strings.TrimRight(l.before(), " "), " ")+1, l.Cursor)
}

func (l Line) before() string { return l.Text[:l.Cursor] }
func (l Line) after() string  { return l.Text[l.Cursor:] }

// insert types text at the cursor. Only what has a place on a line gets in.
func (l Line) insert(text string) Line {
	text = strings.Map(func(letter rune) rune {
		if unicode.IsControl(letter) {
			return -1
		}
		return letter
	}, strings.ToValidUTF8(text, ""))
	return Line{Text: l.before() + text + l.after(), Cursor: l.Cursor + len(text)}
}
