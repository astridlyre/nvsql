// Package vimkey translates key names from Bubble Tea's notation to Neovim's.
package vimkey

import (
	"strings"
	"unicode/utf8"
)

// modifiers lists prefixes in the order Neovim conventionally writes them.
var modifiers = []struct{ from, to string }{
	{"ctrl+", "C-"},
	{"alt+", "M-"},
	{"shift+", "S-"},
	{"super+", "D-"},
}

var names = map[string]string{
	"<":         "lt",
	"backspace": "BS",
	"delete":    "Del",
	"down":      "Down",
	"end":       "End",
	"enter":     "CR",
	"esc":       "Esc",
	"home":      "Home",
	"insert":    "Insert",
	"left":      "Left",
	"pgdown":    "PageDown",
	"pgup":      "PageUp",
	"right":     "Right",
	"space":     "Space",
	"tab":       "Tab",
	"up":        "Up",
	"f1":        "F1", "f2": "F2", "f3": "F3", "f4": "F4", "f5": "F5", "f6": "F6",
	"f7": "F7", "f8": "F8", "f9": "F9", "f10": "F10", "f11": "F11", "f12": "F12",
}

// Notation returns key as nvim_input expects it: "ctrl+w" becomes "<C-w>". It
// returns "" for keys Neovim has no name for.
func Notation(key string) string {
	base, held := key, ""
	for _, m := range modifiers {
		if rest, ok := strings.CutPrefix(base, m.from); ok {
			base, held = rest, held+m.to
		}
	}
	if name, ok := names[base]; ok {
		return "<" + held + name + ">"
	}
	if !isText(base) {
		return ""
	}
	if held == "" {
		return base
	}
	return "<" + held + base + ">"
}

// isText tells typed characters from the names of unknown keys, which are
// plain ASCII words such as "capslock".
func isText(key string) bool {
	if utf8.RuneCountInString(key) == 1 {
		return true
	}
	return strings.ContainsFunc(key, func(r rune) bool { return r >= utf8.RuneSelf })
}
