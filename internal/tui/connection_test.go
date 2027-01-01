package tui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"flat9.dev/nvsql/internal/app"
	"flat9.dev/nvsql/internal/config"
	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/keyring"
	"flat9.dev/nvsql/internal/sqltext"
)

// fakeDB accepts the password "letmein". A profile can ask it to be slow or
// down through its "mood" field. It records what happens to its connections.
type fakeDB struct {
	mu     sync.Mutex
	events []string
	broken bool // no session works any more
	open   bool // a transaction

	opening time.Duration // how long that takes
}

func (f *fakeDB) record(event string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.events = append(f.events, event)
}

func (f *fakeDB) saw(event string) func(string) bool {
	return func(string) bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return strings.Contains(strings.Join(f.events, "\n"), event)
	}
}

// sawInOrder allows other events in between, such as those of another connection.
func (f *fakeDB) sawInOrder(events ...string) func(string) bool {
	return func(string) bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		next := 0
		for _, event := range f.events {
			if next < len(events) && event == events[next] {
				next++
			}
		}
		return next == len(events)
	}
}

func (f *fakeDB) Describe() db.Description {
	return db.Description{Name: "fake", Password: true, Syntax: sqltext.Syntax{Browse: "select * from <table>", Reading: map[string][]string{"many": nil, "slowly": nil, "select": nil}, Explained: []string{"select"}, Measured: []string{"select"}, Traced: []string{"select"}}}
}

func (f *fakeDB) Open(ctx context.Context, target db.Target) (db.Session, error) {
	name := target.Fields["name"]
	time.Sleep(f.opening)
	switch target.Fields["mood"] {
	case "slow":
		f.record("waiting " + name)
		<-ctx.Done()
		f.record("gave up " + name)
		return nil, ctx.Err()
	case "down":
		return nil, errors.New("the server is down")
	case "curious":
		return nil, fmt.Errorf("login: %w", db.ErrPasswordExposed)
	}
	if target.Password.Reveal() != "letmein" {
		return nil, errors.Join(errors.New("access denied"), db.ErrPasswordRejected)
	}
	f.record("open " + name)
	return fakeSession{f, name}, nil
}

type fakeSession struct {
	db   *fakeDB
	name string
}

// Unverified is true for one of them.
func (s fakeSession) Unverified() bool { return s.name == "other" }

// Transaction goes by the last "begin" or "commit".
func (s fakeSession) Transaction(context.Context) (db.Transaction, error) {
	s.db.mu.Lock()
	defer s.db.mu.Unlock()
	if s.db.open {
		return db.OpenTransaction, nil
	}
	return db.NoTransaction, nil
}

// Guard notes what goes on inside.
func (s fakeSession) Guard(_ context.Context, work func() error) error {
	s.db.record("guard on")
	defer s.db.record("guard off")
	return work()
}

func (s fakeSession) Ping(context.Context) error {
	s.db.record("ping " + s.name)
	s.db.mu.Lock()
	defer s.db.mu.Unlock()
	if s.db.broken {
		return errors.New("broken pipe")
	}
	return nil
}

// Run answers "rows"; "wait" lasts until it is cancelled, "gone" ends the session.
func (s fakeSession) Run(ctx context.Context, statement string, _ db.Limit) (db.Result, error) {
	s.db.record("run " + statement)
	if statement == "begin" || statement == "commit" {
		s.db.mu.Lock()
		s.db.open = statement == "begin"
		s.db.mu.Unlock()
	}
	switch statement {
	case "wait":
		<-ctx.Done()
		time.Sleep(50 * time.Millisecond)
		s.db.record("stopped " + s.name)
		return db.Result{}, ctx.Err()
	case "undo":
		s.db.mu.Lock()
		s.db.open = false
		s.db.mu.Unlock()
		return db.Result{}, errors.Join(errors.New("deadlock"), db.ErrTransactionUndone)
	case "select nme":
		return db.Result{}, &db.MistakeError{Err: errors.New("Error 1054: nme"), Mistake: sqltext.Mistake{Message: "Unknown nme here", Name: "nme"}}
	case "gone":
		return db.Result{}, errors.Join(errors.New("server has gone"), db.ErrSessionLost)
	}
	if strings.HasPrefix(statement, "select 7") {
		return db.Result{Columns: []string{"mine"}, Rows: [][]db.Value{{{Kind: db.Number, Text: "7"}}}}, nil
	}
	result := db.Result{Columns: []string{"greeting"}, Rows: [][]db.Value{{{Kind: db.Text, Text: "hello"}}}}
	result.Truncated = statement == "many" || statement == "slowly"
	return result, nil
}

func (f *fakeDB) seen() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.events)
}

// Explain has a plan for everything, but for "select wait" only once it is cancelled.
func (s fakeSession) Explain(ctx context.Context, statement string) ([]db.Step, error) {
	s.db.record("explain " + statement)
	if statement == "select wait" {
		<-ctx.Done()
		time.Sleep(50 * time.Millisecond)
		s.db.record("stopped " + s.name)
		return nil, ctx.Err()
	}
	return []db.Step{{Text: "Table scan on " + strings.TrimPrefix(statement, "select ")}}, nil
}

// Trace says that all is from a foreign key, but for "select 7 slowly" only once it is cancelled.
func (s fakeSession) Trace(ctx context.Context, statement string, columns int) ([]db.Origin, error) {
	s.db.record("trace " + statement)
	if statement == "select 7 slowly" {
		<-ctx.Done()
		time.Sleep(50 * time.Millisecond)
		s.db.record("stopped " + s.name)
		return nil, ctx.Err()
	}
	return slices.Repeat([]db.Origin{{Namespace: "main", Table: "customers", Column: "lock", Source: "c"}}, columns), nil
}

func (s fakeSession) Measure(_ context.Context, statement string) ([]db.Step, error) {
	s.db.record("measure " + statement)
	return []db.Step{{Text: "Really scanned", Measured: db.Measured{Loops: db.Value{Kind: db.Number, Text: "1"}}}}, nil
}

// Stream gives "many" 5,000 rows; "slowly" goes on until it is cancelled.
func (s fakeSession) Stream(ctx context.Context, statement string, sink db.Sink) error {
	s.db.record("stream " + statement)
	defer func() { // whoever noticed the cancel first: we, or the sink
		if ctx.Err() != nil {
			time.Sleep(50 * time.Millisecond)
			s.db.record("stopped " + s.name)
		}
	}()
	if err := sink.Columns([]string{"n"}); err != nil {
		return err
	}
	for i := 0; i < 5000 || statement == "slowly"; i++ {
		if statement == "slowly" {
			time.Sleep(time.Millisecond)
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := sink.Row([]db.Value{{Kind: db.Number, Text: strconv.Itoa(i)}}); err != nil {
			return err
		}
	}
	return nil
}

// Count knows "many"; all else takes until it is cancelled.
func (s fakeSession) Count(ctx context.Context, statement string, _ int) (int, error) {
	s.db.record("count " + statement)
	if statement == "many" {
		return 5000, nil
	}
	<-ctx.Done()
	time.Sleep(50 * time.Millisecond)
	s.db.record("counted no more")
	return 0, ctx.Err()
}

func (s fakeSession) Schema(context.Context) (db.Schema, error) {
	return db.Schema{Current: "main", Tables: []db.Table{{Namespace: "main", Name: "customers", Columns: []db.Column{{Name: "email", Type: "text"}},
		RefersTo: []db.Reference{{Other: db.Object{Namespace: "main", Kind: db.BaseTable, Name: "locked"}, From: []string{"lock"}, To: []string{"id"}}}}, {Namespace: "main", Name: "locked"}}}, nil
}

func (s fakeSession) About(ctx context.Context, table db.Object) (db.About, error) {
	if table.Name == "locked" {
		return db.About{Indexes: []db.Index{{Name: "of_locked"}}}, ctx.Err()
	}
	return db.About{
		Indexes:  []db.Index{{Name: "by_email"}},
		RefersTo: []db.Reference{{Other: db.Object{Namespace: "main", Kind: db.BaseTable, Name: "locked"}, From: []string{"lock"}, To: []string{"id"}}},
		Triggers: []db.TableTrigger{{Object: db.Object{Namespace: "main", Kind: db.Trigger, Name: "keep_log"}, When: "after insert"}},
	}, ctx.Err()
}

func (s fakeSession) Definition(_ context.Context, object db.Object) (string, error) {
	if object.Name == "locked" {
		return "", errors.New("no privilege")
	}
	return "create " + string(object.Kind) + " " + object.Name, nil
}

func (s fakeSession) Close() error {
	s.db.record("close " + s.name)
	return nil
}

type fakePasswords map[string]string

func (p fakePasswords) Get(name string) (db.Secret, error) {
	if text, ok := p[name]; ok {
		return db.NewSecret(text), nil
	}
	if p == nil {
		return db.Secret{}, errors.New("no bus")
	}
	return db.Secret{}, keyring.ErrMissing
}

func openWith(t *testing.T, fake *fakeDB, passwords fakePasswords) *terminal {
	t.Helper()
	return openConfigured(t, fake, passwords, Config{})
}

func openConfigured(t *testing.T, fake *fakeDB, passwords fakePasswords, settings Config, change ...func(*app.State)) *terminal {
	t.Helper()
	settings.Editor, settings.Adapters, settings.Passwords = neovim, []db.Adapter{fake}, passwords
	profile := func(name, mood string) config.Profile {
		return config.Profile{Name: name, Adapter: "fake", Password: true, Syntax: fake.Describe().Syntax, CountRows: true, Fields: map[string]string{"name": name, "mood": mood}}
	}
	state := app.New(profile("work", ""), profile("other", ""), profile("slow", "slow"), profile("down", "down"))
	for _, change := range change {
		change(&state)
	}
	term := open(t, state, settings)
	term.waitFor("[No Name]")
	term.typeKeys(ctrlW + "h")
	term.waitFor("enter connect")
	return term
}

func TestConnectWithStoredPassword(t *testing.T) {
	fake := &fakeDB{}
	term := openWith(t, fake, fakePasswords{"work": "letmein", "other": "letmein"})
	term.typeKeys("\r")
	term.waitForConnection("work")

	term.typeKeys("-j\r")
	term.waitForConnection("other")
	term.wait("the first connection closed", fake.saw("close work"))

	term.typeKeys(ctrlQ)
	term.waitForExit()
	if !fake.saw("close other")("") {
		t.Error("quitting left the connection open")
	}
}

// What was typed stays, and is still there on the way back.
func TestDisconnecting(t *testing.T) {
	fake := &fakeDB{}
	term := ready(t, fake)
	term.typeKeys("iselect secret_thing" + esc)
	term.wait("normal mode", func(s string) bool { return strings.Contains(s, "secret_thing") && strings.Contains(s, "enter run") })
	term.typeKeys(ctrlW + "hX")
	term.waitForConnection("Connections")
	term.wait("the session closed", fake.saw("close work"))
	term.waitFor("no connection")
	term.typeKeys(ctrlW + "l")
	term.waitFor("enter run")
	term.typeKeys("\r")
	term.waitFor("Not connected")
	term.typeKeys(ctrlW + "h\r")
	term.waitForConnection("work")
	term.typeKeys(ctrlW + "l")
	term.waitFor("enter run")
	term.typeKeys("\r")
	term.waitFor("hello")
}

func TestConnectByTypingThePassword(t *testing.T) {
	fake := &fakeDB{}
	term := openWith(t, fake, fakePasswords{})
	term.typeKeys("\r")
	term.waitFor("Password")
	term.typeKeys("wrong\r")
	term.waitFor("access denied")
	term.typeKeys("\x1b[200~letmein\x1b[201~")
	term.waitFor("•••••••")
	if strings.Contains(term.screen.String(), "letmein") {
		t.Error("the password is on the screen")
	}
	term.typeKeys("\r")
	term.waitForConnection("work")
	term.typeKeys(ctrlQ)
	term.waitForExit()
	for _, password := range []string{"letmein", "wrong"} {
		if strings.Contains(term.logs.String(), password) {
			t.Errorf("the log contains %q:\n%s", password, term.logs)
		}
	}
}

func TestBrokenKeyringIsExplained(t *testing.T) {
	term := openWith(t, &fakeDB{}, nil)
	term.typeKeys("\r")
	term.waitFor("no bus")
	term.waitFor("Password")
}

// The password may be wrong, but nobody knows, so one can type it again.
func TestExposedPasswordIsAskedForAgain(t *testing.T) {
	term := openConfigured(t, &fakeDB{}, fakePasswords{}, Config{}, func(state *app.State) {
		state.Profiles[0].Fields["mood"] = "curious"
	})
	term.typeKeys("\r")
	term.waitFor("Password")
	term.typeKeys("letmein\r")
	term.waitFor("could not connect")
	term.typeKeys("\r")
	term.waitFor("Password")
}

func TestDoubtsAboutTheServerAreShown(t *testing.T) {
	term := openWith(t, &fakeDB{}, fakePasswords{"work": "letmein", "other": "letmein"})
	const doubt = "Server not verified"
	term.typeKeys("j\r")
	term.waitForConnection("other")
	term.waitFor(doubt)
	term.typeKeys("-k\r")
	term.waitForConnection("work")
	term.wait("no doubt", func(screen string) bool { return !strings.Contains(screen, doubt) })
}

func TestConnectionProblemIsShown(t *testing.T) {
	term := openWith(t, &fakeDB{}, fakePasswords{"down": "letmein"})
	term.typeKeys("G\r")
	term.waitFor("the server is")
}

// Leaving a slow connection must stop it, and must not hold up quitting.
func TestSlowConnectionsAreAbandoned(t *testing.T) {
	fake := &fakeDB{}
	term := openWith(t, fake, fakePasswords{"slow": "letmein", "work": "letmein"})
	term.typeKeys("jj\r")
	term.wait("the slow attempt", fake.saw("waiting slow"))
	term.typeKeys("gg\r")
	term.waitForConnection("work")
	term.wait("the slow attempt stopped", fake.saw("gave up slow"))

	term.typeKeys("-jj\r")
	begin := time.Now()
	term.typeKeys(ctrlQ)
	term.waitForExit()
	if took := time.Since(begin); took > 2*time.Second {
		t.Errorf("quitting took %v", took)
	}
}

type slowSession struct {
	db.Session
	started, answer chan struct{}
}

func (s slowSession) Ping(context.Context) error { close(s.started); <-s.answer; return nil }

// Cancelling a check would end the connection, so what comes next waits for it.
func TestAQueryWaitsForACheck(t *testing.T) {
	session := slowSession{started: make(chan struct{}), answer: make(chan struct{})}
	sh := &shell{sessions: map[int]db.Session{1: session}, jobs: map[slot]*job{}}
	check := sh.checkConnection(1, 0)
	go check()
	<-session.started
	if sh.checkConnection(1, 0) != nil {
		t.Error("two checks at once")
	}
	_, wait, end := sh.begin(queries, 1, 1)
	defer end()
	ready := make(chan struct{})
	go func() { wait(); close(ready) }()
	select {
	case <-ready:
		t.Error("did not wait")
	case <-time.After(50 * time.Millisecond):
	}
	close(session.answer)
	select {
	case <-ready:
	case <-time.After(2 * time.Second):
		t.Error("waits forever")
	}
}
