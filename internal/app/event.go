package app

// Event describes something that happened.
//
//sumtype:decl
type Event interface{ isEvent() }

// Resize reports the terminal size in cells.
type Resize struct{ Width, Height int }

// Quit reports that the user asked to leave.
type Quit struct{}

func (Resize) isEvent() {}
func (Quit) isEvent()   {}
