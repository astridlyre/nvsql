package tui

import (
	"slices"
	"strconv"
	"time"

	tea "charm.land/bubbletea/v2"

	"flat9.dev/nvsql/internal/app"
	"flat9.dev/nvsql/internal/history"
)

// historyPatience is how long quitting waits for the history to be written.
const historyPatience = 2 * time.Second

// remember starts at once, not as a command, because nvsql may be about to quit.
// It never logs the error with what was being written.
func (s *shell) remember(effect app.Remember) {
	now, group := time.Now(), ""
	if effect.Group != 0 {
		group = strconv.FormatInt(s.started.UnixNano(), 36) + "-" + strconv.Itoa(effect.Group)
	}
	entries := slices.Clone(effect.Entries)
	for i := range entries {
		entries[i].When, entries[i].Batch = now.Add(-entries[i].Took), group
	}
	before, done := s.remembering, make(chan struct{})
	s.remembering = done
	go func() {
		defer close(done)
		if before != nil { // they stay in order
			<-before
		}
		if err := history.Append(effect.Path, entries); err != nil {
			go s.send(app.NotRemembered{Problem: err.Error()}) // nobody may be listening any more
		}
	}()
}

// loadHistory waits for what is still being written, so that it is there too.
func (s *shell) loadHistory(effect app.LoadHistory) tea.Cmd {
	before := s.remembering
	return func() tea.Msg {
		if before != nil {
			<-before
		}
		entries, err := history.Load(effect.Path)
		if err != nil {
			return app.HistoryLoaded{ID: effect.ID, Problem: err.Error()}
		}
		return app.HistoryLoaded{ID: effect.ID, Now: time.Now(), Entries: entries}
	}
}

// loadRecent fails without a word but in the log: it only decides about an order.
func (s *shell) loadRecent(effect app.LoadRecent) tea.Cmd {
	before := s.remembering
	return func() tea.Msg {
		if before != nil {
			<-before
		}
		entries, err := history.Load(effect.Path)
		if err != nil {
			s.config.Logger.Warn("no recent tables", "problem", err)
		}
		return app.RecentLoaded{Connection: effect.Connection, Entries: entries}
	}
}

func (s *shell) finishHistory() {
	if s.remembering == nil {
		return
	}
	select {
	case <-s.remembering:
	case <-time.After(historyPatience):
	}
}
