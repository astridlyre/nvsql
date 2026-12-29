package tui

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"flat9.dev/nvsql/internal/app"
	"flat9.dev/nvsql/internal/config"
	"flat9.dev/nvsql/internal/db"
)

// networkDB is a fakeDB that is reached over the network.
type networkDB struct{ *fakeDB }

func (networkDB) Describe() db.Description {
	return db.Description{Name: "network", Host: "host", Port: "port"}
}

func (n networkDB) Open(ctx context.Context, target db.Target) (db.Session, error) {
	conn, err := net.Dial("tcp", net.JoinHostPort(target.Fields["host"], target.Fields["port"]))
	if err != nil {
		n.record("too early")
		return nil, err
	}
	_ = conn.Close()
	target.Password = db.NewSecret("letmein")
	return n.fakeDB.Open(ctx, target)
}

type tunnel struct {
	fake    *fakeDB
	pidFile string
	term    *terminal
}

// withTunnel has two connections. The first needs a command, in which PORT
// stands for the port and PID for a file that wants the command's process.
func withTunnel(t *testing.T, command string) tunnel {
	t.Helper()
	return withTunnelTo(t, &fakeDB{}, command)
}

func withTunnelTo(t *testing.T, fake *fakeDB, command string) tunnel {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, port, _ := net.SplitHostPort(listener.Addr().String())
	_ = listener.Close()
	tun := tunnel{fake: fake, pidFile: filepath.Join(t.TempDir(), "pid")}
	command = strings.NewReplacer("PORT", port, "PID", tun.pidFile).Replace(command)
	work := config.Profile{Name: "work", Adapter: "network", Fields: map[string]string{"name": "work", "host": "127.0.0.1", "port": port}, Setup: config.Setup{Command: command, Timeout: 10 * time.Second}}
	other := config.Profile{Name: "other", Adapter: "fake", Fields: map[string]string{"name": "other"}}
	state := app.New(work, other)
	state.Passwords = map[string]db.Secret{"other": db.NewSecret("letmein")}
	tun.term = open(t, state, Config{Editor: neovim, Adapters: []db.Adapter{networkDB{tun.fake}, tun.fake}})
	tun.term.waitFor("[No Name]")
	tun.term.typeKeys(ctrlW + "h")
	tun.term.waitFor("enter connect")
	tun.term.typeKeys("\r")
	return tun
}

func (tun tunnel) pid(t *testing.T) int {
	t.Helper()
	var pid int
	tun.term.wait("the process", func(string) bool {
		text, _ := os.ReadFile(tun.pidFile)
		pid, _ = strconv.Atoi(strings.TrimSpace(string(text)))
		return pid != 0
	})
	return pid
}

func gone(pid int) func(string) bool {
	return func(string) bool { return syscall.Kill(pid, 0) != nil }
}

const listens = `echo $$ > PID; sleep 0.3; exec python3 -c 'import socket,time; s=socket.create_server(("127.0.0.1",PORT)); time.sleep(60)'`

// The tunnel is there before the connection, and goes after it.
func TestTheSetupCommandLivesAsLongAsItsConnection(t *testing.T) {
	for name, leave := range map[string]string{"switching": "-j\r", "quitting": ctrlQ, "closing the window": ""} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			tun := withTunnel(t, listens)
			tun.term.waitFor("Running the setup")
			tun.term.waitFor("work  running the setup command") // in the status line
			tun.term.waitForConnection("work")
			pid := tun.pid(t)
			if tun.fake.saw("too early")("") || gone(pid)("") {
				t.Errorf("events %q", tun.fake.events)
			}
			tun.term.waitFor("customers")
			if leave == "" {
				tun.term.hangUp()
				if err := <-tun.term.done; err != nil {
					t.Errorf("complains: %v", err)
				}
			} else {
				tun.term.typeKeys(leave)
			}
			tun.term.wait("the end of the tunnel", gone(pid))
			if !tun.fake.saw("close work")("") {
				t.Error("the tunnel went before the connection")
			}
			if name == "switching" {
				tun.term.waitForConnection("other")
			}
		})
	}
}

// Once the command has done its job, it is the database that keeps us waiting.
func TestAfterTheSetupCommand(t *testing.T) {
	tun := withTunnelTo(t, &fakeDB{opening: 1500 * time.Millisecond}, listens)
	tun.term.waitFor("work  running the setup command")
	tun.term.waitFor("work  connecting")
	tun.term.waitForConnection("work")
	tun.term.waitFor("● work")
}

func TestTheSetupCommandFails(t *testing.T) {
	tun := withTunnel(t, "echo hidden-host unreachable; exit 1")
	tun.term.waitFor("✗ work")
	tun.term.waitFor("unreachable")
	if tun.fake.saw("open")("") || tun.fake.saw("too early")("") {
		t.Errorf("connects all the same: %q", tun.fake.events)
	}
	if logs := tun.term.logs.String(); strings.Contains(logs, "hidden-host") {
		t.Errorf("the log quotes the command:\n%s", logs)
	}
}

func TestGivingUpOnASetupCommand(t *testing.T) {
	for name, leave := range map[string]string{"ctrl+c": "\x03", "another": "j\r", "quitting": ctrlQ} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			tun := withTunnel(t, "echo $$ > PID; sleep 60")
			pid := tun.pid(t)
			tun.term.waitFor("Running the setup")
			tun.term.typeKeys(leave)
			tun.term.wait("its end", gone(pid))
		})
	}
}

// The tunnel breaks while nobody does anything. The next query mends it.
func TestABrokenTunnel(t *testing.T) {
	tun := withTunnel(t, listens)
	tun.term.waitForConnection("work")
	first := tun.pid(t)
	_ = os.Remove(tun.pidFile)
	tun.fake.mu.Lock()
	tun.fake.broken = true
	tun.fake.mu.Unlock()
	_ = syscall.Kill(first, syscall.SIGTERM)
	tun.term.waitFor("work  ✗")
	tun.term.waitFor("The next query")
	tun.term.waitFor("The setup command")
	tun.term.waitFor("customers") // still in sight
	tun.fake.mu.Lock()
	tun.fake.broken = false
	tun.fake.mu.Unlock()

	tun.term.typeKeys(ctrlW + "l")
	tun.term.waitFor("enter run")
	tun.term.typeKeys("irows" + esc)
	tun.term.waitFor("rows")
	tun.term.typeKeys("\r")
	tun.term.waitFor("Reconnected")
	if tun.pid(t) == first {
		t.Error("the same tunnel?")
	}
	if tun.fake.saw("run rows")("") {
		t.Error("ran a statement that may change something on a new session")
	}
	tun.term.typeKeys("\r")
	tun.term.waitFor("hello")
}

// Commands that only prepare something may end; that isn't a drop.
func TestACommandThatHasDoneItsJob(t *testing.T) {
	tun := withTunnel(t, fmt.Sprintf("(%s) >/dev/null 2>&1 & sleep 1", listens))
	tun.term.waitForConnection("work")
	pid := tun.pid(t)
	defer func() { _ = syscall.Kill(pid, syscall.SIGKILL) }()
	tun.term.wait("the check", tun.fake.saw("ping work"))
	time.Sleep(100 * time.Millisecond)
	if title(tun.term.screen.String()) != "work" {
		t.Errorf("dropped:\n%s", tun.term.screen)
	}
}

// Quitting and starting may cross.
func TestNoCommandStartsAfterTheEnd(t *testing.T) {
	var all setups
	all.close()
	file := filepath.Join(t.TempDir(), "started")
	_, err := all.run(t.Context(), 1, config.Setup{Command: "sleep 0.1; touch " + file, Timeout: time.Second}, "")
	time.Sleep(200 * time.Millisecond)
	if _, statErr := os.Stat(file); err == nil || statErr == nil {
		t.Errorf("%v, and it ran", err)
	}
}
