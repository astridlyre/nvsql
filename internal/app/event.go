package app

import "flat9.dev/nvsql/internal/screen"

// Event describes something that happened.
//
//sumtype:decl
type Event interface{ isEvent() }

// Resized reports the terminal size in cells.
type Resized struct{ Width, Height int }

// KeyPressed reports a key, named as Bubble Tea names it.
type KeyPressed struct{ Key string }

// Pasted reports text pasted into the terminal.
type Pasted struct{ Text string }

// EditorRedrew reports a new frame from Neovim.
type EditorRedrew struct{ Changes []screen.Change }

// EditorSplitsChanged reports which directions lead to another Neovim split.
type EditorSplitsChanged struct{ Directions []string }

// EditorExited reports that Neovim ended. Problem is empty after a normal quit.
type EditorExited struct{ Problem string }

func (Resized) isEvent()             {}
func (KeyPressed) isEvent()          {}
func (Pasted) isEvent()              {}
func (EditorRedrew) isEvent()        {}
func (EditorSplitsChanged) isEvent() {}
func (EditorExited) isEvent()        {}
