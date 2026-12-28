package app

// Effect describes work for the shell to do. Effects are plain data, so tests
// can compare them.
//
//sumtype:decl
type Effect interface{ isEffect() }

// Exit stops the program.
type Exit struct{}

func (Exit) isEffect() {}
