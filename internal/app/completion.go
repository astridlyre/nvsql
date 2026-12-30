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
	if reshapes(state.Run.Statement, currentProfile(state).Syntax) {
		return loadSchema(state)
	}
	return state, nil
}

func reshapes(statement string, syntax sqltext.Syntax) bool {
	return slices.Contains(syntax.Reshaping, sqltext.FirstWord(statement, syntax))
}

// offerCompletions always answers, if only with nothing, because Neovim waits.
func offerCompletions(state State, event CompletionRequested) []Effect {
	syntax, schema := names(state)
	schema = complete.RecentFirst(schema, state.Recent)
	return []Effect{OfferCompletions{ID: event.ID, Completions: complete.At(event.Text, event.Cursor, syntax, schema)}}
}

func offerDescription(state State, event DescriptionRequested) []Effect {
	syntax, schema := names(state)
	return []Effect{OfferDescription{ID: event.ID, Text: complete.Describe(event.Text, event.Cursor, syntax, schema)}}
}

// names returns what we know of the database, also while it is out of reach.
func names(state State) (sqltext.Syntax, db.Schema) {
	if !state.Connection.familiar() {
		return sqltext.Syntax{}, db.Schema{}
	}
	return currentProfile(state).Syntax, state.Schema
}
