package app

// Event describes something that happened.
//
//sumtype:decl
type Event interface{ isEvent() }

// Resized reports the terminal size in cells.
type Resized struct{ Width, Height int }

// KeyPressed reports a key, named as Bubble Tea names it.
type KeyPressed struct{ Key string }

func (Resized) isEvent()    {}
func (KeyPressed) isEvent() {}
