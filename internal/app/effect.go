package app

// Effect describes work for the shell to do. Effects are plain data, so tests
// can compare them.
//
//sumtype:decl
type Effect interface{ isEffect() }

// Exit stops the program.
type Exit struct{}

// StartEditor starts Neovim with a screen of the given size.
type StartEditor struct{ Size Size }

// ResizeEditor changes the size of Neovim's screen.
type ResizeEditor struct{ Size Size }

// SendKeys types keys in Neovim, in its own notation.
type SendKeys struct{ Keys string }

// PasteText inserts text in Neovim literally.
type PasteText struct{ Text string }

func (Exit) isEffect()         {}
func (StartEditor) isEffect()  {}
func (ResizeEditor) isEffect() {}
func (SendKeys) isEffect()     {}
func (PasteText) isEffect()    {}
