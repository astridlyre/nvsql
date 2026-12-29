package tui

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"flat9.dev/nvsql/internal/app"
	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/keyring"
)

const (
	openTimeout = 15 * time.Second
	// closeTimeout is how long quitting waits for connections to say goodbye.
	closeTimeout = time.Second
)

// opened carries a new session to Update, which keeps it.
type opened struct {
	id      int
	session db.Session
}

func (s *shell) findPassword(effect app.FindPassword) tea.Cmd {
	return func() tea.Msg {
		password, err := s.config.Passwords.Get(effect.Profile)
		switch {
		case err == nil:
			return app.PasswordFound{ID: effect.ID, Password: password}
		case errors.Is(err, keyring.ErrMissing):
			return app.PasswordMissing{ID: effect.ID}
		}
		s.config.Logger.Warn("password lookup failed", "error", err)
		return app.PasswordMissing{ID: effect.ID, Problem: err.Error()}
	}
}

func (s *shell) openConnection(effect app.OpenConnection) tea.Cmd {
	ctx, cancel := context.WithTimeout(context.Background(), openTimeout)
	s.cancels[effect.ID] = cancel
	return func() tea.Msg {
		defer cancel()
		session, err := s.open(ctx, effect)
		if err != nil {
			s.config.Logger.Warn("connection failed", "connection", effect.Profile.Name, "error", err)
			return app.ConnectionRefused{
				ID: effect.ID, Problem: err.Error(), PasswordRejected: errors.Is(err, db.ErrPasswordRejected),
			}
		}
		return opened{id: effect.ID, session: session}
	}
}

func (s *shell) open(ctx context.Context, effect app.OpenConnection) (db.Session, error) {
	for _, adapter := range s.config.Adapters {
		if adapter.Describe().Name == effect.Profile.Adapter {
			return adapter.Open(ctx, db.Target{Fields: effect.Profile.Fields, Password: effect.Password})
		}
	}
	return nil, fmt.Errorf("unknown adapter %q", effect.Profile.Adapter)
}

// closeConnection also stops an attempt that is still going on. If that one
// succeeds all the same, the core asks to close it again.
func (s *shell) closeConnection(id int) tea.Cmd {
	if cancel, ok := s.cancels[id]; ok {
		cancel()
		delete(s.cancels, id)
	}
	session, ok := s.sessions[id]
	if !ok {
		return nil
	}
	delete(s.sessions, id)
	s.stopLoading()
	for _, stop := range s.stopInspecting {
		stop()
	}
	wait := s.stopSession(id)
	return func() tea.Msg {
		wait()
		s.closeSession(session)
		return nil
	}
}

func (s *shell) closeSession(session db.Session) {
	if err := session.Close(); err != nil {
		s.config.Logger.Warn("closing a connection failed", "error", err)
	}
}

// closeConnections closes everything when the app ends.
func (s *shell) closeConnections() {
	s.stopLoading()
	for _, stop := range s.stopInspecting {
		stop()
	}
	for _, cancel := range s.cancels {
		cancel()
	}
	var wg sync.WaitGroup
	wg.Go(s.stopSession(0)) // an export that needs no session
	for id, session := range s.sessions {
		wait := s.stopSession(id)
		wg.Go(func() {
			wait()
			s.closeSession(session)
		})
	}
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(closeTimeout):
	}
}
