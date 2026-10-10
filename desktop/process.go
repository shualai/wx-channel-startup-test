package main

import "sync"

// A process is owned only after this launcher created it. Never locate/kill by name.
type managedProcess struct {
	mu       sync.Mutex
	done     chan struct{}
	finished bool
	stopFn   func() error
}

func newManagedProcess(stop func() error, wait func(), closeHandle func()) *managedProcess {
	p := &managedProcess{done: make(chan struct{}), stopFn: stop}
	go func() {
		wait()
		p.mu.Lock()
		p.finished = true
		if closeHandle != nil {
			closeHandle()
		}
		close(p.done)
		p.mu.Unlock()
	}()
	return p
}
func (p *managedProcess) running() bool { p.mu.Lock(); defer p.mu.Unlock(); return !p.finished }
func (p *managedProcess) stop() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.finished {
		return nil
	}
	return p.stopFn()
}
