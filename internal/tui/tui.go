// Package tui is the Bubble Tea shell around the pure core. It translates
// messages into events and effects into commands, and decides nothing itself.
package tui

import (
	"context"
	"fmt"
	"log/slog"

	tea "charm.land/bubbletea/v2"

	"flat9.dev/nvsql/internal/app"
	"flat9.dev/nvsql/internal/ui"
)

// Run shows the app until the user quits or ctx is cancelled.
func Run(ctx context.Context, state app.State, logger *slog.Logger, opts ...tea.ProgramOption) error {
	opts = append([]tea.ProgramOption{tea.WithContext(ctx)}, opts...)
	if _, err := tea.NewProgram(model{state: state, logger: logger}, opts...).Run(); err != nil {
		return fmt.Errorf("run tui: %w", err)
	}
	return nil
}

type model struct {
	state  app.State
	logger *slog.Logger
}

func (m model) Init() tea.Cmd { return nil }

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	event, ok := toEvent(msg)
	if !ok {
		return m, nil
	}
	state, effects := app.Update(m.state, event)
	m.state = state
	return m, m.toCmd(effects)
}

func (m model) View() tea.View {
	view := tea.NewView(ui.Render(m.state))
	view.AltScreen = true
	return view
}

// toEvent translates the messages the core cares about.
func toEvent(msg tea.Msg) (app.Event, bool) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		return app.Resized{Width: msg.Width, Height: msg.Height}, true
	case tea.KeyPressMsg:
		return app.KeyPressed{Key: msg.String()}, true
	}
	return nil, false
}

func (m model) toCmd(effects []app.Effect) tea.Cmd {
	cmds := make([]tea.Cmd, len(effects))
	for i, effect := range effects {
		m.logger.Info("effect", "type", fmt.Sprintf("%T", effect))
		cmds[i] = perform(effect)
	}
	return tea.Batch(cmds...)
}

// perform is where effects stop being data and become real work.
func perform(effect app.Effect) tea.Cmd {
	switch effect.(type) {
	case app.Exit:
		return tea.Quit
	}
	return nil
}
