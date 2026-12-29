package nvim

import "sync"

// queue runs jobs one at a time in the order they were added. Adding never
// blocks, so a stuck Neovim can't freeze the interface.
type queue struct {
	mu     sync.Mutex
	ready  *sync.Cond
	jobs   []func()
	closed bool
}

func newQueue() *queue {
	q := &queue{}
	q.ready = sync.NewCond(&q.mu)
	return q
}

func (q *queue) add(job func()) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if !q.closed {
		q.jobs = append(q.jobs, job)
		q.ready.Signal()
	}
}

// close drops the jobs that have not started yet.
func (q *queue) close() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.closed, q.jobs = true, nil
	q.ready.Signal()
}

// run works through the jobs until the queue is closed.
func (q *queue) run() {
	for {
		job, ok := q.next()
		if !ok {
			return
		}
		job()
	}
}

func (q *queue) next() (func(), bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for len(q.jobs) == 0 && !q.closed {
		q.ready.Wait()
	}
	if q.closed {
		return nil, false
	}
	job := q.jobs[0]
	q.jobs = q.jobs[1:]
	return job, true
}
