package dbtest

import (
	"context"
	"fmt"
	"io"
	"maps"
	"math/rand/v2"
	"net"
	"runtime"
	"sync"
	"testing"
	"time"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/testkit"
)

// Harm spoils what a server sends.
type Harm string

const (
	Cut     Harm = "cut"     // the connection ends
	Silence Harm = "silence" // it stays open, but nothing comes any more
	Flip    Harm = "flip"    // one byte is another
	Noise   Harm = "noise"   // something in between that nobody sent
	Gap     Harm = "gap"     // something is missing
)

var harms = []Harm{Cut, Flip, Noise, Gap, Flip, Noise, Gap, Silence}

// slowest is how long an adapter may take to give up on a server that doesn't answer. It
// tries to cancel first, which has its own time limits.
const slowest = 15 * time.Second

// survives puts a bad line between the adapter and its server. Whatever arrives, every
// call has to come back, without a panic, and nothing may stay behind.
func (s Subject) survives(t *testing.T) {
	description := s.Adapter.Describe()
	if description.Port == "" {
		t.Skip("there is no line to the database")
	}
	server := net.JoinHostPort(s.Good.Fields[description.Host], s.Good.Fields[description.Port])
	before := runtime.NumGoroutine()
	var failed, worked int // calls
	var mu sync.Mutex
	var all sync.WaitGroup
	places := make(chan struct{}, 20)
	for seed := range testkit.Seeds(t, 40) {
		places <- struct{}{}
		all.Go(func() {
			defer func() { <-places }()
			random := rand.New(rand.NewPCG(seed, 2))                                                                                    //nolint:gosec // only picks what to do
			line := badLine{server: server, harm: harms[random.IntN(len(harms))], after: random.IntN(1 << random.IntN(16)), seed: seed} // mostly early
			for _, call := range s.useBadLine(t, line) {
				mu.Lock()
				if call.err != nil {
					failed++
				} else {
					worked++
				}
				mu.Unlock()
			}
		})
	}
	all.Wait()
	if !testkit.Repeating() && (failed < 10 || worked < 10) {
		t.Errorf("%d calls failed and %d worked, so this proves little", failed, worked)
	}
	for begin := time.Now(); runtime.NumGoroutine() > before+3; time.Sleep(20 * time.Millisecond) {
		if time.Since(begin) > slowest {
			stacks := make([]byte, 1<<16)
			t.Fatalf("%d goroutines, and %d before:\n%s", runtime.NumGoroutine(), before, stacks[:runtime.Stack(stacks, true)])
		}
	}
}

type badLine struct {
	server string
	harm   Harm
	after  int // bytes
	seed   uint64
}

type called struct {
	name string
	err  error
}

// useBadLine makes one call of each kind.
func (s Subject) useBadLine(t *testing.T, line badLine) []called {
	listener, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Error(err)
		return nil
	}
	var lines sync.WaitGroup
	lines.Go(func() { line.forward(listener, &lines) })
	calls := s.callAll(t, line, listener.Addr())
	_ = listener.Close()
	// Not deferred: it would hide a panic of the adapter. The driver of PostgreSQL takes up
	// to 15 seconds to close what is broken.
	watchdog := time.AfterFunc(2*slowest, func() {
		stacks := make([]byte, 1<<20)
		panic(fmt.Sprintf("seed %d: a connection is still open, %s at byte %d:\n%s", line.seed, line.harm, line.after, stacks[:runtime.Stack(stacks, true)])) // a failure would only be shown at the end, which may never come
	})
	lines.Wait()
	watchdog.Stop()
	return calls
}

func (s Subject) callAll(t *testing.T, line badLine, address net.Addr) []called {
	description := s.Adapter.Describe()
	_, port, _ := net.SplitHostPort(address.String())
	target := db.Target{Fields: maps.Clone(s.Good.Fields), Password: s.Good.Password}
	target.Fields[description.Port] = port
	if line.seed%4 > 0 { // encryption would notice all but the first bytes
		target.Fields["tls"] = "false"
	}
	var calls []called
	call := func(name string, work func(context.Context) error) {
		ctx, stop := context.WithTimeout(t.Context(), 400*time.Millisecond)
		defer stop()
		watchdog := time.AfterFunc(slowest, func() {
			stacks := make([]byte, 1<<20)
			panic(fmt.Sprintf("seed %d: %s hangs after %s at byte %d:\n%s", line.seed, name, line.harm, line.after, stacks[:runtime.Stack(stacks, true)]))
		})
		err := work(ctx)
		watchdog.Stop()
		calls = append(calls, called{name, err})
	}
	var session db.Session
	call("Open", func(ctx context.Context) (err error) {
		session, err = s.Adapter.Open(ctx, target)
		return err
	})
	if session == nil {
		return calls
	}
	run := func(name, statement string) {
		call(name, func(ctx context.Context) error {
			_, err := session.Run(ctx, statement, db.Limit{Rows: 50, Bytes: 1 << 20})
			return err
		})
	}
	run("Run", "select 1 as a, 'x' as b, null as c")
	run("Run a mistake", "select nothing from nowhere")
	if lister, ok := session.(db.Lister); ok {
		call("Schema", func(ctx context.Context) error { _, err := lister.Schema(ctx); return err })
	}
	if transactor, ok := session.(db.Transactor); ok {
		call("Transaction", func(ctx context.Context) error { _, err := transactor.Transaction(ctx); return err })
	}
	if explainer, ok := session.(db.Explainer); ok {
		call("Explain", func(ctx context.Context) error { _, err := explainer.Explain(ctx, "select 1"); return err })
	}
	if tracer, ok := session.(db.Tracer); ok {
		call("Trace", func(ctx context.Context) error { _, err := tracer.Trace(ctx, "select 1 as a", 1); return err })
	}
	run("Run much", s.Endless)
	call("Ping", session.Ping)
	call("Close", func(context.Context) error { return session.Close() })
	return calls
}

// forward passes on everything until the listener closes. Each connection is spoiled once.
func (l badLine) forward(listener net.Listener, lines *sync.WaitGroup) {
	for {
		client, err := listener.Accept()
		if err != nil {
			return
		}
		server, err := net.Dial("tcp", l.server) //nolint:noctx // both ends close it
		if err != nil {
			_ = client.Close()
			continue
		}
		lines.Go(func() {
			_, _ = io.Copy(server, client)
			_ = server.Close()
		})
		lines.Go(func() {
			defer func() { _ = client.Close() }()
			l.spoil(client, server)
		})
	}
}

func (l badLine) spoil(client io.Writer, server io.Reader) {
	random := rand.New(rand.NewPCG(l.seed, 3)) //nolint:gosec // only picks bytes
	if _, err := io.CopyN(client, server, int64(l.after)); err != nil {
		return
	}
	some := make([]byte, 1+random.IntN(9))
	for i := range some {
		some[i] = byte(random.IntN(256))
	}
	switch l.harm {
	case Cut:
		return
	case Silence:
		_, _ = io.Copy(io.Discard, server) // until the client gives up
		return
	case Flip:
		one := make([]byte, 1)
		if _, err := io.ReadFull(server, one); err != nil {
			return
		}
		if _, err := client.Write([]byte{one[0] ^ 1<<random.IntN(8)}); err != nil {
			return
		}
	case Noise:
		if _, err := client.Write(some); err != nil {
			return
		}
	case Gap:
		if _, err := io.ReadFull(server, some); err != nil {
			return
		}
	}
	_, _ = io.Copy(client, server)
}
