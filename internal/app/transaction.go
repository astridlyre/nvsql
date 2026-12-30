package app

import (
	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/keymap"
)

// Leaving is a way to end the session, and with it an open transaction.
type Leaving string

const (
	Quitting      Leaving = "quit"
	Switching     Leaving = "switch"
	Disconnecting Leaving = "disconnect"
)

// InTransaction says whether leaving now would lose a transaction. Going back to a
// savepoint may still save one that has failed.
func InTransaction(state State) bool {
	return state.Connection.Status == Connected && (state.Connection.Transaction == db.OpenTransaction || TransactionFailed(state))
}

// TransactionFailed says whether the database refuses everything until a rollback.
func TransactionFailed(state State) bool {
	return state.Connection.Status == Connected && state.Connection.Transaction == db.FailedTransaction
}

func learnTransaction(state State, told db.Transaction) State {
	if told != db.UnknownTransaction { // or what we knew still holds
		state.Connection.Transaction = told
	}
	state.Connection.Released = false // that was about an earlier state
	return state
}

// leave ends the session in some way, but asks first if a transaction is open.
func leave(state State, leaving Leaving) (State, []Effect) {
	if !InTransaction(state) || state.Connection.Released {
		return left(state, leaving)
	}
	state.Confirmation = Confirmation{Leaving: leaving}
	state.PendingKeys, state.Notice = "", "" // the next key is the answer
	return state, nil
}

func left(state State, leaving Leaving) (State, []Effect) {
	switch leaving {
	case Switching:
		return switchConnection(state)
	case Disconnecting:
		return disconnect(state)
	case Quitting:
	}
	if state.Editor.Status == EditorRunning && !state.Editor.Silent {
		// Neovim quits, and we follow, unless there is unsaved text.
		return focus(state, Query), []Effect{SendKeys{Keys: openCommandLine + "qa<CR>"}}
	}
	return state, []Effect{Exit{}}
}

// stay goes on with the transaction. If Neovim has quit, it starts again.
func stay(state State) State {
	state.Confirmation = Confirmation{}
	state.Notice = "Still open: commit keeps the changes, rollback drops them."
	if TransactionFailed(state) {
		state.Notice = "Still there until you run rollback."
	}
	if state.Editor.Status == EditorStopped && state.Editor.Problem == "" {
		state.Editor = Editor{} // idle, so fitEditor starts it
	}
	return state
}

// answerContext is the one whose keys answer the question.
func answerContext(state State) keymap.Context {
	if state.Confirmation.Leaving != "" {
		return keymap.Abandoning
	}
	if state.Confirmation.Deleting != "" {
		return keymap.Deleting
	}
	return keymap.Confirming
}
