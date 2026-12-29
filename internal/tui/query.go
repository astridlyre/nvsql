package tui

import (
	"context"
	"errors"
	"time"

	tea "charm.land/bubbletea/v2"

	"flat9.dev/nvsql/internal/app"
	"flat9.dev/nvsql/internal/db"
)

// query is the one statement that may be running.
type query struct {
	id         int
	connection int
	cancel     context.CancelFunc
	done       chan struct{} // closed once the session is free again
}

func (s *shell) runQuery(effect app.RunQuery) tea.Cmd {
	session, ok := s.sessions[effect.Connection]
	if !ok {
		return func() tea.Msg {
			return app.QueryFailed{ID: effect.ID, Problem: "the connection is closed", ConnectionLost: true}
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	q := &query{id: effect.ID, connection: effect.Connection, cancel: cancel, done: make(chan struct{})}
	s.query = q
	return func() tea.Msg {
		defer close(q.done)
		defer cancel()
		begin := time.Now()
		result, err := session.Run(ctx, effect.Statement, effect.Limit)
		took := time.Since(begin)
		// Never log the error itself: it often quotes the statement.
		s.config.Logger.Info("query ended", "took", took, "rows", len(result.Rows), "failed", err != nil)
		if err != nil {
			return app.QueryFailed{
				ID: effect.ID, Problem: err.Error(), Took: took,
				Cancelled: errors.Is(err, context.Canceled), ConnectionLost: errors.Is(err, db.ErrSessionLost),
			}
		}
		return app.QueryFinished{ID: effect.ID, Result: result, Took: took}
	}
}

func (s *shell) cancelQuery(id int) {
	if s.query != nil && s.query.id == id {
		s.query.cancel()
	}
}

// stopQuery cancels the query of a connection, if any. The returned function
// waits until it has ended.
func (s *shell) stopQuery(connection int) (wait func()) {
	if s.query == nil || s.query.connection != connection {
		return func() {}
	}
	s.query.cancel()
	done := s.query.done
	return func() { <-done }
}
