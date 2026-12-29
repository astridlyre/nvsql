package tui

import (
	"context"
	"errors"
	"time"

	tea "charm.land/bubbletea/v2"

	"flat9.dev/nvsql/internal/app"
	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/nvim"
)

const schemaTimeout = 30 * time.Second

func (s *shell) loadSchema(effect app.LoadSchema) tea.Cmd {
	lister, ok := s.sessions[effect.Connection].(db.Lister)
	if !ok { // there is nothing to list, but someone is waiting
		return func() tea.Msg { return app.SchemaLoaded{Connection: effect.Connection} }
	}
	ctx, cancel := context.WithTimeout(context.Background(), schemaTimeout)
	s.stopLoading() // a newer answer is on its way
	s.stopLoading = cancel
	return func() tea.Msg {
		defer cancel()
		schema, err := lister.Schema(ctx)
		if err != nil {
			s.config.Logger.Warn("loading the schema failed", "error", err)
			if errors.Is(ctx.Err(), context.Canceled) { // nobody waits for it
				return nil
			}
			return app.SchemaFailed{Connection: effect.Connection, Problem: err.Error()}
		}
		return app.SchemaLoaded{Connection: effect.Connection, Schema: schema}
	}
}

func (s *shell) inspect(effect app.Inspect) tea.Cmd {
	inspector, ok := s.sessions[effect.Connection].(db.Inspector)
	if !ok {
		return func() tea.Msg {
			return app.InspectionFailed{ID: effect.ID, Problem: "nvsql can't look this up in this kind of database"}
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), schemaTimeout)
	if stop, ok := s.stopInspecting[effect.Aspect]; ok { // only the last question matters
		stop()
	}
	s.stopInspecting[effect.Aspect] = cancel
	return func() tea.Msg {
		defer cancel()
		answer := app.Inspected{ID: effect.ID}
		var err error
		switch effect.Aspect {
		case app.Indexes:
			answer.Result, err = inspector.Indexes(ctx, effect.Object)
		case app.Definition:
			answer.Text, err = inspector.Definition(ctx, effect.Object)
		case app.Rows: // a query, which goes through RunQuery
		}
		if err != nil { // not logged, as it may quote the statement
			return app.InspectionFailed{ID: effect.ID, Problem: err.Error()}
		}
		return answer
	}
}

func (s *shell) offerCompletions(effect app.OfferCompletions) {
	suggestions := make([]nvim.Suggestion, len(effect.Completions.Items))
	for i, item := range effect.Completions.Items {
		suggestions[i] = nvim.Suggestion{Label: item.Label, Match: item.Match, Insert: item.Insert, Kind: string(item.Kind), Detail: item.Detail}
	}
	s.editor.Complete(effect.ID, effect.Completions.Replace, suggestions)
}
