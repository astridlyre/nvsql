// Package tui is the Bubble Tea shell around the pure core. It translates
// messages into events and effects into work, and decides nothing itself.
package tui

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"flat9.dev/nvsql/internal/app"
	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/keymap"
	"flat9.dev/nvsql/internal/nvim"
	"flat9.dev/nvsql/internal/screen"
	"flat9.dev/nvsql/internal/ui"
)

// Config is what the shell needs besides the state.
type Config struct {
	Logger    *slog.Logger
	Editor    []string                  // the command that runs an embedded Neovim
	Groups    map[string]map[string]any // highlight groups for Neovim
	Keys      map[string][]string       // those Neovim acts on, by action
	Adapters  []db.Adapter
	Passwords PasswordFinder
	Clipboard Clipboard // without one the terminal is asked to copy
}

// Clipboard copies text for other programs.
type Clipboard interface {
	Copy(ctx context.Context, text string) error
}

// PasswordFinder looks up stored passwords. It returns keyring.ErrMissing if
// there is none.
type PasswordFinder interface {
	Get(connection string) (db.Secret, error)
}

// leavePatience is how long the program gets to end by itself, and then to put the terminal
// back after we have ended it.
const leavePatience = 2 * time.Second

// Run shows the app until the user quits or ctx is cancelled.
func Run(ctx context.Context, state app.State, config Config, opts ...tea.ProgramOption) error {
	config.Groups = state.Theme.Groups()
	config.Keys = keymap.ForNeovim(app.Bindings(state))
	sh := &shell{config: config, last: state, started: time.Now(), cancels: map[int]context.CancelFunc{}, sessions: map[int]db.Session{}, jobs: map[slot]*job{}, stopLoading: func() {}, written: &written{}, stopInspecting: map[app.Aspect]context.CancelFunc{}}
	alive, kill := context.WithCancel(context.Background())
	defer kill()
	opts = append([]tea.ProgramOption{tea.WithContext(alive), tea.WithoutSignalHandler()}, opts...)
	program := tea.NewProgram(model{state: state, shell: sh}, opts...)
	sh.send = func(event app.Event) { program.Send(event) }

	err := follow(ctx, program, func() {
		config.Logger.Warn("the terminal doesn't answer, so we leave without it")
		kill()
	})
	if err != nil && ctx.Err() == nil {
		err = fmt.Errorf("run tui: %w", err)
	} else {
		err = nil // we were asked to go, which is no problem to report
	}
	return errors.Join(err, sh.leave())
}

// follow runs the program until it ends. When ctx does, that is an event like any other, so
// that there is one way out. But a terminal that has stopped reading blocks the program for
// good, and then we go without it.
func follow(ctx context.Context, program *tea.Program, kill func()) error {
	ended := make(chan error, 1)
	go func() {
		_, err := program.Run()
		ended <- err
	}()
	select {
	case err := <-ended:
		return err
	case <-ctx.Done():
	}
	go program.Send(app.Terminated{})
	for _, giveUp := range []func(){kill, func() {}} { // after a kill it still puts the terminal back
		select {
		case err := <-ended:
			return err
		case <-time.After(leavePatience):
			giveUp()
		}
	}
	return nil
}

type model struct {
	state app.State
	shell *shell
}

func (m model) Init() tea.Cmd { return nil }

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	m.shell.turn.Lock()
	defer m.shell.turn.Unlock()
	if m.shell.left {
		return m, nil
	}
	event, ok := m.shell.toEvent(msg)
	if !ok {
		return m, nil
	}
	state, cmd := m.shell.play(m.state, event)
	return model{state: state, shell: m.shell}, cmd
}

// play updates the state and starts the effects, in order. Bubble Tea runs commands
// concurrently, so key presses sent as commands could overtake each other.
func (s *shell) play(state app.State, event app.Event) (app.State, tea.Cmd) {
	state, effects := app.Update(state, event)
	s.last = state
	cmds := make([]tea.Cmd, len(effects))
	for i, effect := range effects {
		cmds[i] = s.perform(effect)
	}
	return state, tea.Batch(cmds...)
}

var cursorShapes = map[screen.Shape]tea.CursorShape{
	screen.Block:      tea.CursorBlock,
	screen.Horizontal: tea.CursorUnderline,
	screen.Vertical:   tea.CursorBar,
}

func (m model) View() tea.View {
	view := tea.NewView(ui.Render(m.state))
	view.AltScreen = true
	view.ForegroundColor, view.BackgroundColor = ui.Color(m.state.Theme.Foreground), ui.Color(m.state.Theme.Background)
	if at, caret, ok := ui.Cursor(m.state); ok {
		view.Cursor = tea.NewCursor(at.X, at.Y)
		view.Cursor.Shape, view.Cursor.Blink = cursorShapes[caret.Shape], caret.Blink
	}
	return view
}

// toEvent translates the messages the core cares about.
func (s *shell) toEvent(msg tea.Msg) (app.Event, bool) {
	switch msg := msg.(type) {
	case app.Event: // sent by the shell
		return msg, true
	case opened:
		s.sessions[msg.id] = msg.session
		s.watch(msg.id, msg.process)
		doubtful, ok := msg.session.(db.Unverified)
		return app.ConnectionOpened{ID: msg.id, Unverified: ok && doubtful.Unverified()}, true
	case tea.WindowSizeMsg:
		return app.Resized{Width: msg.Width, Height: msg.Height}, true
	case tea.KeyPressMsg:
		return app.KeyPressed{Key: msg.String(), Text: msg.Key().Text}, true
	case tea.PasteMsg:
		return app.Pasted{Text: msg.Content}, true
	}
	return nil, false
}

// shell holds what effects act on.
type shell struct {
	config Config
	send   func(app.Event) // only for use from other goroutines

	turn sync.Mutex // held while an event is dealt with, or while we leave
	last app.State  // after the last event
	left bool       // nothing may start any more

	editor *nvim.Editor

	// By connection id. Only touched from Bubble Tea's Update.
	cancels  map[int]context.CancelFunc
	sessions map[int]db.Session
	jobs     map[slot]*job // the last of each
	setups   setups        // the commands behind the connections

	started        time.Time                         // tells our groups in the history from others
	remembering    chan struct{}                     // closed once the history is written
	written        *written                          // by the last export
	copying        chan struct{}                     // closed once the last copy is done
	stopLoading    func()                            // ends the last loading of a schema
	stopInspecting map[app.Aspect]context.CancelFunc // gives up on the last question about a table
}

// perform is where effects stop being data and become real work. It must not
// block; slow work belongs in the returned command.
func (s *shell) perform(effect app.Effect) tea.Cmd {
	switch effect := effect.(type) {
	case app.Exit:
		s.log(effect)
		return tea.Quit
	case app.StartEditor:
		s.log(effect)
		return s.startEditor(effect.Size)
	case app.ResizeEditor:
		s.editor.Resize(effect.Size.Width, effect.Size.Height)
	case app.SendKeys: // never logged: keys can spell a password
		s.editor.Input(effect.Keys)
	case app.Tick: // many a second, so not logged
		written := s.written
		return tea.Tick(effect.After, func(time.Time) tea.Msg {
			return app.Ticked{Export: written.export, Rows: int(written.rows.Load())}
		})
	case app.Copy:
		s.log(effect)
		return s.copy(effect)
	case app.FindPassword:
		s.log(effect)
		return s.findPassword(effect)
	case app.OpenConnection:
		s.log(effect)
		return s.openConnection(effect)
	case app.CloseConnection:
		s.log(effect)
		return s.closeConnection(effect.ID)
	case app.CheckConnection: // twice a minute, so not logged
		return s.checkConnection(effect.ID, effect.Runs)
	case app.Later:
		return tea.Tick(effect.After, func(time.Time) tea.Msg { return effect.Event })
	case app.LoadSchema:
		s.log(effect)
		return s.loadSchema(effect)
	case app.Inspect:
		s.log(effect)
		return s.inspect(effect)
	case app.ShowDefinition:
		s.log(effect)
		s.editor.ShowDefinition(effect.Name, effect.Text)
	case app.OfferCompletions: // at nearly every key press, so not logged
		s.offerCompletions(effect)
	case app.OfferDescription:
		s.log(effect)
		s.editor.Describe(effect.ID, effect.Text)
	case app.OpenQueries:
		s.log(effect)
		s.editor.OpenQueries(effect.Path, effect.Adapter)
	case app.Remember:
		s.log(effect)
		s.remember(effect)
	case app.LoadHistory:
		s.log(effect)
		return s.loadHistory(effect)
	case app.LoadRecent:
		s.log(effect)
		return s.loadRecent(effect)
	case app.LoadQueries:
		s.log(effect)
		return loadQueries(effect)
	case app.SaveQuery:
		s.log(effect)
		return saveQuery(effect)
	case app.DeleteQuery:
		s.log(effect)
		return deleteQuery(effect)
	case app.PutText:
		s.log(effect)
		s.editor.Put(effect.Path, effect.Adapter, effect.Text)
	case app.NoteOutcome:
		s.log(effect)
		s.editor.NoteOutcome(effect.Place.Buffer, effect.Place.At, effect.Statement, effect.Text)
	case app.MarkMistake:
		s.log(effect)
		s.editor.MarkMistake(effect.Place.Buffer, effect.Place.At, effect.Statement, effect.Start, effect.End, effect.Message)
	case app.RunQuery:
		s.log(effect)
		return s.runQuery(effect)
	case app.CancelQuery:
		s.log(effect)
		s.cancel(queries, effect.ID)
	case app.Explain:
		s.log(effect)
		return s.explain(effect)
	case app.CancelExplain:
		s.log(effect)
		s.cancel(plans, effect.ID)
	case app.Trace:
		s.log(effect)
		return s.trace(effect)
	case app.CancelTrace:
		s.log(effect)
		s.cancel(traces, effect.ID)
	case app.CountRows:
		s.log(effect)
		return s.countRows(effect)
	case app.ListFolders:
		s.log(effect)
		return listFolders(effect)
	case app.CheckFile:
		s.log(effect)
		return checkFile(effect)
	case app.Export:
		s.log(effect)
		return s.export(effect)
	case app.CancelExport:
		s.log(effect)
		s.cancel(exports, effect.ID)
	case app.PasteText: // never logged
		s.editor.Paste(effect.Text)
	}
	return nil
}

func (s *shell) log(effect app.Effect) {
	s.config.Logger.Info("effect", "type", fmt.Sprintf("%T", effect))
}

func (s *shell) startEditor(size app.Size) tea.Cmd {
	editor, err := nvim.Start(s.config.Editor, nvim.Setup{Width: size.Width, Height: size.Height, Groups: s.config.Groups, Keys: s.config.Keys}, nvim.Handlers{
		Redraw: func(events [][]any) {
			changes, err := screen.Decode(events)
			if err != nil {
				s.config.Logger.Warn("unreadable redraw events", "error", err)
			}
			s.send(app.EditorRedrew{Changes: changes})
		},
		Splits:  func(directions []string) { s.send(app.EditorSplitsChanged{Directions: directions}) },
		Reading: func(reading bool) { s.send(app.EditorReading{Reading: reading}) },
		Show:    func(list string) { s.send(app.ListRequested{List: app.List(list)}) },
		Save: func(name string, r nvim.Request) {
			s.send(app.SaveRequested{Text: r.Text, Cursor: r.Cursor, Selected: r.Selected, Name: name, Queries: r.Queries})
		},
		Closed: func() { s.send(app.DefinitionClosed{}) },
		Silent: func(silent bool) {
			if silent {
				s.send(app.EditorSilent{})
			} else {
				s.send(app.EditorAnswered{})
			}
		},
		Colors: func(palette bool) { s.send(app.EditorColorsChanged{Palette: palette}) },
		Complete: func(id int, text string, cursor int) {
			s.send(app.CompletionRequested{ID: id, Text: text, Cursor: cursor})
		},
		Hover: func(id int, text string, cursor int) {
			s.send(app.DescriptionRequested{ID: id, Text: text, Cursor: cursor})
		},
		Run: func(r nvim.Request) {
			s.send(app.QueryRequested{
				Text: r.Text, Cursor: r.Cursor, Selected: r.Selected, For: app.Purpose(r.Purpose), Place: app.Place{Buffer: r.Buffer, At: r.At},
				Queries: r.Queries,
			})
		},
		Exit: func(err error) { s.send(exited(err)) },
	}, s.config.Logger)
	if err != nil {
		return func() tea.Msg { return exited(err) }
	}
	s.editor = editor
	return nil
}

func exited(err error) app.EditorExited {
	if err == nil {
		return app.EditorExited{}
	}
	return app.EditorExited{Problem: err.Error()}
}

// leave ends all that runs, whichever way we got here. What can get lost comes first: the
// queries, then the history, then the sessions and the commands behind them.
func (s *shell) leave() error {
	s.turn.Lock()
	defer s.turn.Unlock()
	if !s.last.Exited { // the terminal is gone, or Bubble Tea has failed
		s.play(s.last, app.Terminated{})
	}
	s.left = true
	var err error
	if s.editor != nil {
		err = s.editor.Close()
	}
	s.finishHistory()
	s.closeConnections()
	return err
}
