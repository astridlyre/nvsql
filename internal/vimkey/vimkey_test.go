package vimkey

import "testing"

func TestNotation(t *testing.T) {
	tests := map[string]string{
		"a": "a", "A": "A", "é": "é", "日": "日", ":": ":",
		"👩‍💻":    "👩‍💻", // several code points, one key
		"<":      "<lt>",
		"space":  "<Space>",
		"enter":  "<CR>",
		"esc":    "<Esc>",
		"tab":    "<Tab>",
		"delete": "<Del>", "pgdown": "<PageDown>", "f5": "<F5>",
		"backspace": "<BS>",

		"ctrl+w": "<C-w>", "alt+x": "<M-x>", "shift+tab": "<S-Tab>",
		"ctrl+space": "<C-Space>", "ctrl+alt+a": "<C-M-a>", "ctrl+shift+up": "<C-S-Up>",
		"ctrl+<": "<C-lt>", "alt+<": "<M-lt>",
		"ctrl++": "<C-+>", "+": "+", "ctrl+-": "<C-->",
		"super+s": "<D-s>",

		// Keys that mean nothing to Neovim must not be typed as text.
		"capslock": "", "leftshift": "", "mediaplay": "", "": "",
	}
	for key, want := range tests {
		if got := Notation(key); got != want {
			t.Errorf("Notation(%q) = %q, want %q", key, got, want)
		}
	}
}
