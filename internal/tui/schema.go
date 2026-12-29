package tui

import (
	"context"
	"time"

	tea "charm.land/bubbletea/v2"

	"flat9.dev/nvsql/internal/app"
	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/nvim"
)

const schemaTimeout = 30 * time.Second

func (s *shell) loadSchema(effect app.LoadSchema) tea.Cmd {
	lister, ok := s.sessions[effect.Connection].(db.Lister)
	if !ok {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), schemaTimeout)
	s.stopLoading() // a newer answer is on its way
	s.stopLoading = cancel
	return func() tea.Msg {
		defer cancel()
		schema, err := lister.Schema(ctx)
		if err != nil {
			s.config.Logger.Warn("loading the schema failed", "error", err)
			return nil
		}
		return app.SchemaLoaded{Connection: effect.Connection, Schema: schema}
	}
}

func (s *shell) offerCompletions(effect app.OfferCompletions) {
	suggestions := make([]nvim.Suggestion, len(effect.Completions.Items))
	for i, item := range effect.Completions.Items {
		suggestions[i] = nvim.Suggestion{Label: item.Label, Match: item.Match, Insert: item.Insert, Kind: string(item.Kind), Detail: item.Detail}
	}
	s.editor.Complete(effect.ID, effect.Completions.Replace, suggestions)
}
