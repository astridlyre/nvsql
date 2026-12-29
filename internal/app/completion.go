package app

import (
	"slices"

	"flat9.dev/nvsql/internal/complete"
	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/sqltext"
)

func loadSchema(state State) (State, []Effect) {
	if state.Connection.Status != Connected {
		return state, nil
	}
	state.Listing = true
	return state, []Effect{LoadSchema{Connection: state.Connection.ID}}
}

func schemaLoaded(state State, event SchemaLoaded) State {
	if state.Connection.awaits(event.Connection, Connected) {
		state.Schema, state.Listing = event.Schema, false
	}
	return state
}

func schemaFailed(state State, event SchemaFailed) State {
	if state.Connection.awaits(event.Connection, Connected) {
		state.Listing = false
		state.Notice = "Could not list the tables: " + event.Problem
	}
	return state
}

// reloadSchema loads the names again if the last statement may have changed
// them.
func reloadSchema(state State) (State, []Effect) {
	syntax := currentProfile(state).Syntax
	if slices.Contains(syntax.Reshaping, sqltext.FirstWord(state.Run.Statement, syntax)) {
		return loadSchema(state)
	}
	return state, nil
}

// offerCompletions always answers, if only with nothing, because Neovim waits.
func offerCompletions(state State, event CompletionRequested) []Effect {
	var schema db.Schema
	var syntax sqltext.Syntax
	if state.Connection.Status == Connected {
		schema, syntax = state.Schema, currentProfile(state).Syntax
	}
	return []Effect{OfferCompletions{ID: event.ID, Completions: complete.At(event.Text, event.Cursor, syntax, schema)}}
}
