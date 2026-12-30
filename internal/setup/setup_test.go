package setup

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// TestMain lets this program stand in for an nvsql that gets killed.
func TestMain(m *testing.M) {
	if command := os.Getenv("NVSQL_TEST_SETUP"); command != "" {
		if _, err := Start(command, ""); err != nil {
			panic(err)
		}
		time.Sleep(time.Minute)
		return
	}
	os.Exit(m.Run())
}

func start(t *testing.T, command, address string) *Process {
	t.Helper()
	p, err := Start(command, address)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Stop)
	return p
}

func within(t *testing.T, d time.Duration) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), d)
	t.Cleanup(cancel)
	return ctx
}

// freeAddress is one where nobody listens.
func freeAddress(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	return listener.Addr().String()
}

// listen is a command that answers at an address, like a tunnel does.
func listen(address string) string {
	_, port, _ := net.SplitHostPort(address)
	return fmt.Sprintf(`python3 -c 'import socket,time; s=socket.create_server(("127.0.0.1",%s)); time.sleep(60)'`, port)
}

func alive(pid int) bool { return syscall.Kill(pid, 0) == nil }

func pidIn(t *testing.T, path string) int {
	t.Helper()
	for range 200 {
		if text, err := os.ReadFile(path); err == nil && strings.HasSuffix(string(text), "\n") {
			pid, err := strconv.Atoi(strings.TrimSpace(string(text)))
			if err != nil {
				t.Fatal(err)
			}
			return pid
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("no pid")
	return 0
}

func TestATunnel(t *testing.T) {
	address := freeAddress(t)
	p := start(t, "sleep 0.3; "+listen(address), address)
	if err := p.Ready(within(t, 5*time.Second)); err != nil {
		t.Fatal(err)
	}
	conn, err := net.Dial("tcp", address)
	if err != nil {
		t.Fatalf("not ready yet: %v", err)
	}
	_ = conn.Close()
	p.Stop()
	if _, err := net.Dial("tcp", address); err == nil {
		t.Error("the tunnel outlives Stop")
	}
	select {
	case <-p.Ended():
	default:
		t.Error("stopped, but not ended")
	}
	p.Stop() // twice is fine
}

func TestACommandThatFinishes(t *testing.T) {
	file := filepath.Join(t.TempDir(), "done")
	if err := start(t, "sleep 0.2; touch "+file, "").Ready(within(t, 5*time.Second)); err != nil {
		t.Error(err)
	}
	if _, err := os.Stat(file); err != nil {
		t.Error("ready before it was done")
	}
	// Starting a server may return before the server answers.
	address := freeAddress(t)
	p := start(t, "(sleep 0.3; "+listen(address)+") >/dev/null 2>&1 & echo $!; exit 0", address)
	if err := p.Ready(within(t, 5*time.Second)); err != nil {
		t.Errorf("a server in the background: %v", err)
	}
	if pid, err := strconv.Atoi(p.Output()); err != nil || !alive(pid) {
		t.Errorf("background process %q is gone: %v", p.Output(), err)
	} else {
		_ = syscall.Kill(-syscallGroup(pid), syscall.SIGKILL)
	}
}

func syscallGroup(pid int) int { group, _ := syscall.Getpgid(pid); return group }

func TestACommandThatFails(t *testing.T) {
	begin := time.Now()
	err := start(t, "echo working; echo 'no \x1b[31mroute' >&2; exit 3", freeAddress(t)).Ready(within(t, 5*time.Second))
	if err == nil || !strings.Contains(err.Error(), "route") || !strings.Contains(err.Error(), "working") || time.Since(begin) > time.Second {
		t.Errorf("%v after %v", err, time.Since(begin))
	}
	if err := start(t, "exit 1", "").Ready(within(t, time.Second)); err == nil || !strings.Contains(err.Error(), "exit status 1") {
		t.Errorf("without a word: %v", err)
	}
	if err := start(t, "no-such-program-here", "").Ready(within(t, time.Second)); err == nil || !strings.Contains(err.Error(), "no-such-program-here") {
		t.Errorf("no such program: %v", err)
	}
}

func TestNeverReady(t *testing.T) {
	p := start(t, "echo waiting for you; sleep 60", freeAddress(t))
	if err := p.Ready(within(t, 300*time.Millisecond)); !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "waiting for you") {
		t.Errorf("%v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := p.Ready(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
}

// Another tunnel may have the port, perhaps to another database. Then ours
// gives up, or goes on without forwarding anything.
func TestThePortIsTaken(t *testing.T) {
	other, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = other.Close() }()
	address := other.Addr().String()
	if err := start(t, "sleep 0.2; "+listen(address), address).Ready(within(t, 5*time.Second)); err == nil {
		t.Error("connects through a stranger, though the command failed")
	}
	if err := start(t, "sleep 60", address).Ready(within(t, 400*time.Millisecond)); err == nil || !strings.Contains(err.Error(), "already") {
		t.Errorf("connects through a stranger: %v", err)
	}
	// Such as starting a server that runs already.
	if err := start(t, "sleep 0.1", address).Ready(within(t, 5*time.Second)); err != nil {
		t.Errorf("a command that is done: %v", err)
	}
}

// Whatever the command started has to go as well, also if it resists.
func TestStopLeavesNothingBehind(t *testing.T) {
	for name, command := range map[string]string{
		"a child":    "sleep 61 & echo $! > %s; wait",
		"stubborn":   "trap '' TERM; echo $$ > %s; while :; do sleep 0.1; done",
		"grandchild": "sh -c 'sleep 62 & echo $! > %s; wait'; true",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			file := filepath.Join(t.TempDir(), "pid")
			p := start(t, fmt.Sprintf(command, file), "")
			pid := pidIn(t, file)
			begin := time.Now()
			p.Stop()
			time.Sleep(20 * time.Millisecond)
			if alive(pid) || time.Since(begin) > 3*time.Second {
				t.Errorf("still there after %v", time.Since(begin))
			}
		})
	}
}

// Whoever kills nvsql doesn't give it the time to stop anything.
func TestNothingOutlivesAKilledNvsql(t *testing.T) {
	for name, tt := range map[string]struct {
		command string
		stays   bool
	}{
		"a tunnel":   {"sleep 63 & echo $! > %s; wait", false},
		"stubborn":   {"trap '' TERM; echo $$ > %s; while :; do sleep 0.1; done", false},
		"a finished": {"sleep 3 >/dev/null 2>&1 & echo $! > %s", true}, // what it left isn't ours
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			file := filepath.Join(t.TempDir(), "pid")
			nvsql := exec.Command(os.Args[0])
			nvsql.Env = append(os.Environ(), "NVSQL_TEST_SETUP="+fmt.Sprintf(tt.command, file))
			if err := nvsql.Start(); err != nil {
				t.Fatal(err)
			}
			pid := pidIn(t, file)
			time.Sleep(300 * time.Millisecond) // it notices that a command has finished
			if !alive(pid) {
				t.Fatal("gone before nvsql")
			}
			_ = nvsql.Process.Kill()
			_ = nvsql.Wait()
			for begin := time.Now(); alive(pid) && time.Since(begin) < 2500*time.Millisecond && !tt.stays; time.Sleep(10 * time.Millisecond) {
			}
			time.Sleep(100 * time.Millisecond)
			if alive(pid) != tt.stays {
				t.Errorf("alive: %v", !tt.stays)
			}
			_ = syscall.Kill(pid, syscall.SIGKILL)
		})
	}
}

// Two may stop it at once, and neither may go on before it is gone.
func TestStoppingTwice(t *testing.T) {
	file := filepath.Join(t.TempDir(), "pid")
	// The shell ends at once, but not what it has started.
	p := start(t, "sh -c 'trap \"\" TERM; echo $$ > "+file+"; while :; do sleep 0.05; done' & wait", "")
	pid := pidIn(t, file)
	var wg sync.WaitGroup
	for range 3 {
		wg.Go(func() {
			p.Stop()
			for begin := time.Now(); alive(pid) && time.Since(begin) < 50*time.Millisecond; time.Sleep(time.Millisecond) {
			}
			if alive(pid) {
				t.Error("stopped, they say")
			}
		})
		time.Sleep(20 * time.Millisecond)
	}
	wg.Wait()
}

// It must neither read our keys nor write over our screen.
func TestItHasNoTerminal(t *testing.T) {
	p := start(t, "cat; (echo x > /dev/tty) 2>/dev/null && echo has one; true", "")
	if err := p.Ready(within(t, 5*time.Second)); err != nil || p.Output() != "" {
		t.Errorf("%v, %q", err, p.Output())
	}
}

func TestOutputIsShort(t *testing.T) {
	p := start(t, "seq 1 100000; echo the end", "")
	if err := p.Ready(within(t, 10*time.Second)); err != nil {
		t.Fatal(err)
	}
	if out := p.Output(); len(out) > 1000 || !strings.HasSuffix(out, "the end") || strings.HasPrefix(out, "\n") {
		t.Errorf("%d bytes, %q", len(out), out[:min(len(out), 40)])
	}
}
