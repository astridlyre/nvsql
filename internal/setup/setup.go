// Package setup runs the command that makes a database reachable, such as an
// SSH tunnel, for as long as the connection needs it.
package setup

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	pollInterval = 50 * time.Millisecond
	// grace is how long a command gets to end by itself.
	grace = time.Second
	// outputLimit is how much of the output is kept, in bytes.
	outputLimit = 600
)

// Process is a running command, with all that it started.
type Process struct {
	command *exec.Cmd
	address string
	taken   bool // something else answered at the address before we began
	output  *tail
	ended   chan struct{}
	err     error // how it ended; only valid after that
	stop    sync.Once
}

// Start runs a command line in a shell. The address is where the database will
// answer, or empty if it has none.
func Start(command, address string) (*Process, error) {
	p := &Process{command: exec.Command("sh", "-c", command), address: address, output: &tail{}, ended: make(chan struct{})}
	p.taken = isLocal(address) && answers(address)
	p.command.Stdout, p.command.Stderr = p.output, p.output
	// A session of its own has no terminal to ask questions on, and can be
	// stopped as a whole.
	p.command.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	// Something left in the background may keep our end of the pipe open.
	p.command.WaitDelay = grace / 2
	if err := p.command.Start(); err != nil {
		return nil, fmt.Errorf("setup command: %w", err)
	}
	release, err := guard(p.command.Process.Pid)
	if err != nil {
		// If these fail, it has ended by itself, and that is all we want.
		_ = syscall.Kill(-p.command.Process.Pid, syscall.SIGKILL)
		_ = p.command.Wait()
		return nil, fmt.Errorf("setup command: %w", err)
	}
	go func() {
		if err := p.command.Wait(); !errors.Is(err, exec.ErrWaitDelay) {
			p.err = err
		}
		release()
		close(p.ended)
	}()
	return p, nil
}

// guard stops a group of processes if nvsql ends without doing so itself, for example
// because it was killed. A shell waits for that: its input ends when we do.
func guard(group int) (release func(), err error) {
	const wait = `read -r _; kill -TERM "-$1"; sleep 1; kill -KILL "-$1"`
	shell := exec.Command("sh", "-c", wait, "sh", strconv.Itoa(group))
	shell.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // closing the window must not end it first
	input, err := shell.StdinPipe()
	if err != nil {
		return nil, err
	}
	if err := shell.Start(); err != nil {
		return nil, err
	}
	return func() {
		// If these fail, it has gone by itself.
		_ = shell.Process.Kill() // before its input ends
		_ = shell.Wait()
		_ = input.Close()
	}, nil
}

// Ready waits until the database can be reached: until something answers at the
// address or, without one, until the command has finished.
func (p *Process) Ready(ctx context.Context) error {
	poll := time.NewTicker(pollInterval)
	defer poll.Stop()
	for {
		// If the address was taken, only a command that has done its work can
		// be trusted. A tunnel that is still running may not have got the port.
		finished := p.hasEnded()
		switch {
		case finished && p.err != nil:
			return p.explain(fmt.Errorf("the setup command failed: %w", p.err))
		case finished && p.address == "":
			return nil
		case p.address != "" && (finished || !p.taken) && answers(p.address):
			return nil
		}
		select {
		case <-poll.C:
		case <-ctx.Done():
			return p.explain(p.tooLate(ctx.Err()))
		}
	}
}

func (p *Process) tooLate(err error) error {
	switch {
	case p.taken:
		return fmt.Errorf("something else already used %s, perhaps a tunnel to another database: %w", p.address, err)
	case p.address != "":
		return fmt.Errorf("the setup command ran, but nothing answers at %s: %w", p.address, err)
	}
	return fmt.Errorf("the setup command did not finish: %w", err)
}

// explain adds what the command had to say.
func (p *Process) explain(err error) error {
	if said := p.Output(); said != "" {
		return fmt.Errorf("%w\n%s", err, said)
	}
	return err
}

// Ended is closed once the command has ended.
func (p *Process) Ended() <-chan struct{} { return p.ended }

func (p *Process) hasEnded() bool {
	select {
	case <-p.ended:
		return true
	default:
		return false
	}
}

// Output returns the last lines the command wrote.
func (p *Process) Output() string { return p.output.String() }

// Stop ends the command and all that it started, and waits for that, also if somebody else
// is stopping it already. What a finished command left behind is not ours to stop.
func (p *Process) Stop() { p.stop.Do(p.end) }

func (p *Process) end() {
	if p.hasEnded() {
		return
	}
	group := -p.command.Process.Pid
	// Both signals fail only if nobody is left to get them.
	_ = syscall.Kill(group, syscall.SIGTERM)
	select {
	case <-p.ended:
	case <-time.After(grace):
	}
	_ = syscall.Kill(group, syscall.SIGKILL) // whoever didn't listen
	<-p.ended
}

func isLocal(address string) bool {
	host, _, err := net.SplitHostPort(address)
	ip := net.ParseIP(host)
	return err == nil && (host == "localhost" || ip != nil && ip.IsLoopback())
}

func answers(address string) bool {
	conn, err := net.DialTimeout("tcp", address, time.Second)
	if err != nil {
		return false
	}
	_ = conn.Close() // we only wanted to know whether somebody is there
	return true
}

// tail keeps the end of what is written to it.
type tail struct {
	mu   sync.Mutex
	text []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.text = append(t.text, p...)
	if extra := len(t.text) - outputLimit; extra > 0 {
		t.text = append([]byte(nil), t.text[extra:]...)
	}
	return len(p), nil
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	text := string(t.text)
	if _, rest, more := strings.Cut(text, "\n"); more && len(t.text) == outputLimit { // half a line
		text = rest
	}
	return strings.TrimSpace(strings.ToValidUTF8(text, ""))
}
