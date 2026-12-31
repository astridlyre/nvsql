// Package nvim runs an embedded Neovim and talks to it over msgpack-RPC. It
// passes on what Neovim says without interpreting it.
package nvim

import (
	_ "embed"
	"errors"
	"fmt"
	"log/slog"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/neovim/go-client/msgpack"
	"github.com/neovim/go-client/msgpack/rpc"
)

const (
	// holdTimeout is how long keys wait for an earlier request to be done.
	holdTimeout = time.Second
	// closeTimeout is how long Neovim gets to leave by itself.
	closeTimeout = time.Second
	// answerTimeout is when we say that Neovim doesn't answer.
	answerTimeout = 2 * time.Second
)

//go:embed splits.lua
var reportSplits string

//go:embed queries.lua
var runQueries string

//go:embed definition.lua
var showDefinitions string

//go:embed complete.lua
var completeNames string

// Handlers receive what Neovim reports. They are called one at a time, from
// goroutines of the Editor. Exit is always the last call.
type Handlers struct {
	Redraw func(events [][]any)      // one complete frame
	Splits func(directions []string) // which of h, j, k, l lead to another split
	// Reading reports whether the tab made by ShowDefinition is the current one.
	Reading func(reading bool)
	// Show reports that the user wants to see a list, such as "history".
	Show func(list string)
	// Save reports a text to save, or the statement at the cursor in it. The name
	// may be empty. The request has no purpose and no place.
	Save func(name string, text Request)
	// Closed reports that the user closed that tab.
	Closed func()
	Silent func(silent bool)  // Neovim doesn\'t answer, or does again
	Colors func(palette bool) // use the palette styles, or the exact ones
	Run    func(Request)
	// Hover asks what the name under the cursor is. Editor.Describe answers.
	Hover func(id int, text string, cursor int)
	// Complete asks for suggestions. Editor.Complete answers.
	Complete func(id int, text string, cursor int)
	Exit     func(err error) // the process ended; nil means a clean exit
}

// Request is a text that the user asked to do something with.
type Request struct {
	Text       string
	Cursor     int // byte offset
	Selected   bool
	Purpose    string // "run", "explain" or "measure"
	Buffer, At int    // where the text is from; Buffer is 0 if it isn't in one piece
	Queries    string // the path last given to OpenQueries, or ""
}

//go:embed config.lua
var builtInConfig string

//go:embed theme.lua
var applyTheme string

//go:embed postgres.vim
var postgresColours string

//go:embed setup.lua
var prepare string

// Setup is what Neovim starts with.
type Setup struct {
	Width, Height int
	// Groups are the highlight groups of nvsql's theme. The built-in config
	// uses them; the user's own may.
	Groups map[string]map[string]any
	// Keys are those that Neovim has to act on, in its notation, by what they do.
	Keys map[string][]string
}

// Editor is a running Neovim. Input, Paste and Resize never block, and arrive
// in the order they were called. A nil Editor, one that failed to start, ignores
// them.
type Editor struct {
	process  *exec.Cmd
	rpc      *rpc.Endpoint
	requests *queue
	logger   *slog.Logger
	done     chan struct{} // closed once the process is gone

	watching atomic.Bool // whether we wait for an answer

	mu       sync.Mutex // guards the fields below and the handler calls
	handlers Handlers
	frame    [][]any
	exited   bool
}

// Start runs command, which must speak RPC on stdio (nvim --embed), and
// attaches a screen.
func Start(command []string, setup Setup, handlers Handlers, logger *slog.Logger) (*Editor, error) {
	process := exec.Command(command[0], command[1:]...)
	process.WaitDelay = closeTimeout // don't wait forever for grandchildren
	stderr := &head{limit: 1024}
	process.Stderr = stderr
	// When a shell ends, it sends a signal to all it has started. Neovim would quit at once,
	// before we have told it to save.
	process.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	stdin, err := process.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("start editor: %w", err)
	}
	stdout, err := process.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("start editor: %w", err)
	}
	endpoint, err := rpc.NewEndpoint(stdout, stdin, stdin, rpc.WithExtensions(handles),
		rpc.WithLogf(func(string, ...any) {})) // its messages could quote the user's text
	if err != nil {
		return nil, fmt.Errorf("start editor: %w", err)
	}

	e := &Editor{
		process: process, rpc: endpoint, requests: newQueue(), logger: logger,
		done: make(chan struct{}), handlers: handlers,
	}
	err = errors.Join(
		endpoint.Register("redraw", e.redraw),
		endpoint.Register("nvsql_splits", e.splits),
		endpoint.Register("nvsql_run", e.run),
		endpoint.Register("nvsql_colors", e.colors),
		endpoint.Register("nvsql_reading", e.reading),
		endpoint.Register("nvsql_show", e.show),
		endpoint.Register("nvsql_save", e.save),
		endpoint.Register("nvsql_closed", e.closed),
		endpoint.Register("nvsql_complete", e.asked),
		endpoint.Register("nvsql_hover", e.hovered),
		endpoint.Register("nvim_error_event", e.rejected),
	)
	if err != nil {
		return nil, fmt.Errorf("start editor: %w", err)
	}
	if err := process.Start(); err != nil {
		return nil, fmt.Errorf("start editor: %w", err)
	}

	go e.requests.run()
	go e.serve(stderr)
	groups := setup.Groups
	if groups == nil {
		groups = map[string]map[string]any{}
	}
	keys := setup.Keys
	if keys == nil {
		keys = map[string][]string{}
	}
	// Neovim reads its config once a screen is attached, so this comes first.
	e.notify("nvim_exec_lua", prepare, []any{builtInConfig, applyTheme, groups, map[string]string{"postgres": postgresColours}})
	e.notify("nvim_ui_attach", setup.Width, setup.Height, map[string]any{"rgb": true, "ext_linegrid": true})
	e.notify("nvim_exec_lua", reportSplits, []any{})
	e.notify("nvim_exec_lua", runQueries, []any{keys})
	e.notify("nvim_exec_lua", showDefinitions, []any{keys})
	e.notify("nvim_exec_lua", completeNames, []any{})
	return e, nil
}

// handles are Neovim's own types for buffers, windows and tab pages. We don't
// use them, but they must be readable to get at the events around them.
var handles = msgpack.ExtensionMap{0: opaque, 1: opaque, 2: opaque}

func opaque([]byte) (any, error) { return nil, nil }

// notify queues a request and does not wait for the answer. While Neovim sits
// at a prompt it answers nothing but key presses, so waiting would lock up.
func (e *Editor) notify(method string, args ...any) {
	if e == nil {
		return
	}
	e.requests.add(func() { _ = e.rpc.Notify(method, args...) }) // a failure shows up as an exit
}

// finish queues a request and holds back what follows until it is done, because
// Neovim takes in keys before it gets to other requests. It doesn't hold them
// for long: a prompt may be waiting for one.
func (e *Editor) finish(method string, args ...any) {
	if e == nil {
		return
	}
	e.requests.add(func() {
		call := e.rpc.Go(method, nil, nil, args...)
		select {
		case <-call.Done:
		case <-time.After(holdTimeout):
		}
	})
}

// Input types keys, given in Neovim's notation.
func (e *Editor) Input(keys string) {
	e.notify("nvim_input", keys)
	e.watch()
}

// watch reports it if Neovim doesn't answer, and when it does again. One that waits for the
// user answers this request at once, but not one that is stuck in a loop or waits for a program.
func (e *Editor) watch() {
	if e == nil || !e.watching.CompareAndSwap(false, true) {
		return
	}
	answered := make(chan struct{})
	go func() { // sending it can take as long as the answer
		defer close(answered)
		<-e.rpc.Go("nvim_get_mode", nil, nil).Done
	}()
	go func() {
		defer e.watching.Store(false)
		select {
		case <-answered:
			return
		case <-time.After(answerTimeout):
		}
		e.silent(true)
		<-answered
		e.silent(false)
	}()
}

func (e *Editor) silent(silent bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.exited {
		e.handlers.Silent(silent)
	}
}

// Paste inserts text literally, whatever the mode or mappings.
func (e *Editor) Paste(text string) {
	e.finish("nvim_paste", text, true, -1)
}

// OpenQueries shows a file with queries, which is saved as the user types. The
// adapter says which database they are for.
func (e *Editor) OpenQueries(path, adapter string) {
	e.finish("nvim_exec_lua", "require('nvsql').open(...)", []any{path, adapter})
}

// Put adds text below what the user is editing, and goes there. If that can't be
// changed, it goes to the queries at the path.
func (e *Editor) Put(path, adapter, text string) {
	e.Input(`<C-\><C-n>`) // from any mode to normal mode
	e.finish("nvim_exec_lua", "require('nvsql').put(...)", []any{path, adapter, text})
}

// MarkMistake shows a message about a piece of a statement, up to the next one. It
// does nothing if the statement is no longer at that place.
func (e *Editor) MarkMistake(buffer, at int, statement string, start, end int, message string) {
	e.finish("nvim_exec_lua", "require('nvsql').mark(...)", []any{buffer, at, statement, start, end, message})
}

// NoteOutcome shows a text behind a statement until that changes or something
// else runs. It does nothing if the statement is no longer at that place.
func (e *Editor) NoteOutcome(buffer, at int, statement, text string) {
	e.finish("nvim_exec_lua", "require('nvsql').note(...)", []any{buffer, at, statement, text})
}

// ShowDefinition shows a statement in a tab of its own, the same one each time.
func (e *Editor) ShowDefinition(name, text string) {
	e.finish("nvim_exec_lua", "require('nvsql').show(...)", []any{name, text})
}

// Suggestion is one line of the completion menu.
type Suggestion struct {
	Label  string // shown
	Match  string // what the user would type to find it
	Insert string
	Kind   string // "table", "column" and so on
	Detail string
}

// Complete answers a request for suggestions. Each replaces the given number of
// bytes before the cursor.
func (e *Editor) Complete(id, replace int, suggestions []Suggestion) {
	items := make([]map[string]string, len(suggestions))
	for i, s := range suggestions {
		items[i] = map[string]string{"label": s.Label, "match": s.Match, "insert": s.Insert, "kind": s.Kind, "detail": s.Detail}
	}
	e.notify("nvim_exec_lua", "require('nvsql').answer(...)", []any{id, replace, items})
}

// Describe answers a request for a description. An empty text means that there
// is nothing to tell.
func (e *Editor) Describe(id int, text string) {
	e.notify("nvim_exec_lua", "require('nvsql').describe(...)", []any{id, text})
}

// Resize changes the size of the screen.
func (e *Editor) Resize(width, height int) {
	e.notify("nvim_ui_try_resize", width, height)
}

// Close stops Neovim, by force if it does not leave by itself. Before that, it saves the
// queries, with all that has been typed. It returns an error if some of that is lost.
func (e *Editor) Close() error {
	type answer struct {
		lost []string // files
		err  error
	}
	saved := make(chan answer, 1)
	e.requests.add(func() {
		var a answer
		a.err = (<-e.rpc.Go("nvim_exec_lua", nil, &a.lost, "return require('nvsql').keep()", []any{}).Done).Err
		saved <- a
	})
	var problem error
	select {
	case a := <-saved:
		if a.err != nil {
			e.logger.Warn("saving the queries at the end failed", "type", fmt.Sprintf("%T", a.err)) // its text may hold SQL
		}
		if len(a.lost) > 0 {
			problem = fmt.Errorf("your last changes could not be saved, not even as a copy: %s", strings.Join(a.lost, ", "))
		}
	case <-e.done:
	case <-time.After(closeTimeout):
		e.logger.Warn("neovim did not answer when asked to save")
	}
	e.requests.close()
	go func() { _ = e.rpc.Close() }() // Neovim exits when its input ends, and if not, we end it
	select {
	case <-e.done:
	case <-time.After(closeTimeout):
		_ = e.process.Process.Kill() // it fails only if Neovim has just ended
		<-e.done
	}
	return problem
}

// serve handles messages until the process ends, then reports that.
func (e *Editor) serve(stderr *head) {
	if err := e.rpc.Serve(); err != nil {
		e.logger.Warn("editor connection failed", "type", fmt.Sprintf("%T", err))
	}
	err := e.process.Wait()
	e.requests.close()
	if message := strings.TrimSpace(stderr.String()); err != nil && message != "" {
		err = fmt.Errorf("%w: %s", err, message)
	}
	close(e.done)

	e.mu.Lock()
	defer e.mu.Unlock()
	e.exited = true
	e.handlers.Exit(err)
}

// redraw collects events until Neovim says the frame is complete, so that we
// never draw half of one.
func (e *Editor) redraw(events ...[]any) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, event := range events {
		if len(event) == 0 || event[0] != "flush" {
			e.frame = append(e.frame, event)
			continue
		}
		if !e.exited {
			e.handlers.Redraw(e.frame)
		}
		e.frame = nil
	}
}

func (e *Editor) splits(directions []string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.exited {
		e.handlers.Splits(directions)
	}
}

func (e *Editor) colors(palette bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.exited {
		e.handlers.Colors(palette)
	}
}

func (e *Editor) reading(reading bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.exited {
		e.handlers.Reading(reading)
	}
}

func (e *Editor) save(text string, cursor int, selected bool, name, queries string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.exited {
		e.handlers.Save(name, Request{Text: text, Cursor: cursor, Selected: selected, Queries: queries})
	}
}

func (e *Editor) show(list string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.exited {
		e.handlers.Show(list)
	}
}

func (e *Editor) closed() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.exited {
		e.handlers.Closed()
	}
}

func (e *Editor) asked(id int, text string, cursor int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.exited {
		e.handlers.Complete(id, text, cursor)
	}
}

func (e *Editor) hovered(id int, text string, cursor int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.exited {
		e.handlers.Hover(id, text, cursor)
	}
}

func (e *Editor) run(text string, cursor int, selected bool, purpose string, buffer, at int, queries string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.exited {
		e.handlers.Run(Request{Text: text, Cursor: cursor, Selected: selected, Purpose: purpose, Buffer: buffer, At: at, Queries: queries})
	}
}

// rejected logs a failed request, without the message: it could quote the
// user's text.
func (e *Editor) rejected(kind int, _ string) {
	e.logger.Warn("the editor rejected a request", "kind", kind)
}

// head keeps the first bytes written to it.
type head struct {
	strings.Builder
	limit int
}

func (h *head) Write(p []byte) (int, error) {
	if room := h.limit - h.Len(); room > 0 {
		_, _ = h.Builder.Write(p[:min(len(p), room)])
	}
	return len(p), nil
}
