package tui

import (
	"context"
	"time"

	tea "charm.land/bubbletea/v2"

	"flat9.dev/nvsql/internal/app"
)

const copyTimeout = 5 * time.Second

func (s *shell) copied(effect app.Copy) app.Copied {
	return app.Copied{What: effect.What, Rest: effect.Rest, Unsure: s.config.Clipboard == nil}
}

// copy never logs the text, nor an error that might quote it.
func (s *shell) copy(effect app.Copy) tea.Cmd {
	if s.config.Clipboard == nil {
		done := func() tea.Msg { return s.copied(effect) }
		return tea.Sequence(tea.SetClipboard(effect.Text), done)
	}
	before, done := s.copying, make(chan struct{})
	s.copying = done
	return func() tea.Msg {
		defer close(done)
		if before != nil { // the last copy has to win
			<-before
		}
		ctx, cancel := context.WithTimeout(context.Background(), copyTimeout)
		defer cancel()
		if err := s.config.Clipboard.Copy(ctx, effect.Text); err != nil {
			return app.CopyFailed{Problem: err.Error()}
		}
		return s.copied(effect)
	}
}
