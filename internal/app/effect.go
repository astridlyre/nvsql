package app

import (
	"flat9.dev/nvsql/internal/config"
	"flat9.dev/nvsql/internal/db"
)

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

// FindPassword looks up a stored password. The answer is PasswordFound or
// PasswordMissing.
type FindPassword struct {
	ID      int
	Profile string
}

// OpenConnection connects. The answer is ConnectionOpened or ConnectionRefused.
type OpenConnection struct {
	ID       int
	Profile  config.Profile
	Password db.Secret
}

// CloseConnection closes a connection, or gives up on opening it.
type CloseConnection struct{ ID int }

func (Exit) isEffect()            {}
func (StartEditor) isEffect()     {}
func (ResizeEditor) isEffect()    {}
func (SendKeys) isEffect()        {}
func (PasteText) isEffect()       {}
func (FindPassword) isEffect()    {}
func (OpenConnection) isEffect()  {}
func (CloseConnection) isEffect() {}
