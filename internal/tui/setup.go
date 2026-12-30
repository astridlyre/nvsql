package tui

import (
	"context"
	"errors"
	"maps"
	"strings"
	"sync"
	"time"

	"flat9.dev/nvsql/internal/config"
	"flat9.dev/nvsql/internal/setup"
)

// handover is how long the command of the connection before gets to end.
const handover = 5 * time.Second

// setups keeps the commands behind the connections. Unlike the rest of the
// shell it is used from several goroutines, because no command may outlive us,
// however late it starts.
type setups struct {
	mu      sync.Mutex
	running map[int]*setup.Process // by connection
	closed  bool
}

// setupError is a problem with a setup command. It may quote what that wrote.
type setupError struct{ error }

func (e setupError) Unwrap() error { return e.error }

// loggable leaves out what may be secret.
func loggable(err error) error {
	if errors.As(err, &setupError{}) {
		return errors.New("the setup command failed")
	}
	return err
}

// run starts the command of a connection and waits until it has done its job.
func (s *setups) run(ctx context.Context, id int, wanted config.Setup, address string) (*setup.Process, error) {
	s.clear(ctx)
	process, err := s.start(ctx, id, wanted.Command, address)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, wanted.Timeout)
	defer cancel()
	if err := process.Ready(ctx); err != nil {
		s.stop(id)
		return nil, err
	}
	return process, nil
}

func (s *setups) start(ctx context.Context, id int, command, address string) (*setup.Process, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, context.Canceled
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	process, err := setup.Start(command, address)
	if err != nil {
		return nil, err
	}
	if s.running == nil {
		s.running = map[int]*setup.Process{}
	}
	s.running[id] = process
	return process, nil
}

// clear waits for older commands, which may still have the port we need.
func (s *setups) clear(ctx context.Context) {
	patience := time.After(handover)
	for id, process := range s.all() {
		select {
		case <-process.Ended():
		case <-ctx.Done():
			return
		case <-patience:
		}
		s.stop(id)
	}
}

func (s *setups) all() map[int]*setup.Process {
	s.mu.Lock()
	defer s.mu.Unlock()
	return maps.Clone(s.running)
}

// stop ends the command of a connection, if there is one.
func (s *setups) stop(id int) {
	s.mu.Lock()
	process := s.running[id]
	s.mu.Unlock()
	if process == nil {
		return
	}
	process.Stop()
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.running, id) // not before it is gone, or close wouldn't wait for it
}

// explain says why a connection is gone, if its command knows.
func (s *setups) explain(id int, err error) string {
	process := s.all()[id]
	if process == nil {
		return err.Error()
	}
	select {
	case <-process.Ended():
		return strings.TrimSpace("The setup command ended.\n" + process.Output())
	default:
		return err.Error()
	}
}

// close ends all of them, for good.
func (s *setups) close() {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	var wg sync.WaitGroup
	for id := range s.all() {
		wg.Go(func() { s.stop(id) })
	}
	wg.Wait()
}
