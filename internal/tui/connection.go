package tui

import (
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"flat9.dev/nvsql/internal/app"
	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/keyring"
	"flat9.dev/nvsql/internal/setup"
)

const (
	openTimeout = 15 * time.Second
	// checkTimeout is how long a working connection may take to answer. A query
	// may have to wait for it.
	checkTimeout = 10 * time.Second
	// closeTimeout is how long quitting waits for connections to say goodbye.
	closeTimeout = time.Second
)

// opened carries a new session to Update, which keeps it.
type opened struct {
	id      int
	session db.Session
	process *setup.Process // the setup command, or nil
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
	ctx, cancel := context.WithCancel(context.Background())
	s.cancels[effect.ID] = cancel
	return func() tea.Msg {
		defer cancel()
		session, process, err := s.open(ctx, effect)
		if err != nil {
			// What the setup command said is only for the user's eyes.
			s.config.Logger.Warn("connection failed", "connection", effect.Profile.Name, "error", loggable(err))
			return app.ConnectionRefused{
				ID: effect.ID, Problem: err.Error(), PasswordRejected: errors.Is(err, db.ErrPasswordRejected),
			}
		}
		return opened{id: effect.ID, session: session, process: process}
	}
}

// open runs the setup command, if any, and connects.
func (s *shell) open(ctx context.Context, effect app.OpenConnection) (db.Session, *setup.Process, error) {
	i := slices.IndexFunc(s.config.Adapters, func(a db.Adapter) bool { return a.Describe().Name == effect.Profile.Adapter })
	if i < 0 {
		return nil, nil, fmt.Errorf("unknown adapter %q", effect.Profile.Adapter)
	}
	adapter := s.config.Adapters[i]
	var process *setup.Process
	if effect.Profile.Setup.Command != "" {
		var err error
		process, err = s.setups.run(ctx, effect.ID, effect.Profile.Setup, address(adapter.Describe(), effect.Profile.Fields))
		if err != nil {
			return nil, nil, setupError{err}
		}
		s.send(app.SetupReady{ID: effect.ID})
	}
	ctx, cancel := context.WithTimeout(ctx, openTimeout)
	defer cancel()
	session, err := adapter.Open(ctx, db.Target{Fields: effect.Profile.Fields, Password: effect.Password})
	if err != nil {
		s.setups.stop(effect.ID)
		return nil, nil, err
	}
	return session, process, nil
}

// address is where a database answers, or "" if not over the network.
func address(description db.Description, fields map[string]string) string {
	if description.Port == "" || strings.HasPrefix(fields[description.Host], "/") { // a socket is a file
		return ""
	}
	return net.JoinHostPort(fields[description.Host], fields[description.Port])
}

// watch reports the end of a setup command. If that had only something to
// prepare, the check that follows finds a connection that works.
func (s *shell) watch(id int, process *setup.Process) {
	if process == nil {
		return
	}
	go func() {
		<-process.Ended()
		s.send(app.SetupEnded{ID: id})
	}()
}

// checkConnection does nothing while something else uses the session, which
// shows that it works.
func (s *shell) checkConnection(id, runs int) tea.Cmd {
	session, ok := s.sessions[id]
	if !ok || s.uses(id) {
		return nil
	}
	ctx, _, end := s.begin(checking, id, id)
	return func() tea.Msg {
		defer end()
		ctx, cancel := context.WithTimeout(ctx, checkTimeout)
		defer cancel()
		if err := session.Ping(ctx); err != nil {
			s.config.Logger.Warn("connection lost", "error", err)
			return app.ConnectionChecked{ID: id, Problem: s.setups.explain(id, err)}
		}
		return app.ConnectionChecked{ID: id, Runs: runs, Transaction: transactionIn(ctx, session)}
	}
}

// transactionIn asks whether a transaction is open. It needs the session.
func transactionIn(ctx context.Context, session db.Session) app.Transaction {
	transactor, ok := session.(db.Transactor)
	if !ok {
		return app.UnknownTransaction
	}
	open, err := transactor.InTransaction(ctx)
	switch {
	case err != nil:
		return app.UnknownTransaction
	case open:
		return app.OpenTransaction
	}
	return app.NoTransaction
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
		s.setups.stop(id) // the connection needs it to say goodbye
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
	s.setups.close()
}
