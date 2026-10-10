package main

import (
	"context"
	"crypto/subtle"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"
)

type windowTimeouts struct {
	startup, normalClose, abnormalClose time.Duration
}

var desktopWindowTimeouts = windowTimeouts{
	startup: 120 * time.Second, normalClose: 5 * time.Second, abnormalClose: 30 * time.Second,
}

// Track actual renderer connections, not the short-lived browser launcher PID.
// Chromium may hand its window to another process and exit the initial process.
type windowLifetime struct {
	mu           sync.Mutex
	done         chan struct{}
	timer        *time.Timer
	generation   uint64
	connections  int
	finished     bool
	started      bool
	timeouts     windowTimeouts
	abnormalBusy func() bool
}

func newWindowLifetime(timeouts windowTimeouts, abnormalBusy func() bool) *windowLifetime {
	return &windowLifetime{done: make(chan struct{}), timeouts: timeouts, abnormalBusy: abnormalBusy}
}

func (l *windowLifetime) start() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.started || l.finished {
		return
	}
	l.started = true
	if l.connections == 0 {
		l.scheduleLocked(l.timeouts.startup, "window did not connect", false)
	}
}

func (l *windowLifetime) stop() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.finished = true
	l.generation++
	if l.timer != nil {
		l.timer.Stop()
	}
}

func (l *windowLifetime) attach() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.finished {
		return false
	}
	l.connections++
	l.generation++
	if l.timer != nil {
		l.timer.Stop()
	}
	log.Printf("Desktop window connected; windows=%d", l.connections)
	return true
}

func (l *windowLifetime) detach(normal bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.connections > 0 {
		l.connections--
	}
	log.Printf("Desktop window disconnected; normal=%t windows=%d", normal, l.connections)
	if l.finished || !l.started || l.connections != 0 {
		return
	}
	grace := l.timeouts.abnormalClose
	if normal {
		grace = l.timeouts.normalClose
	}
	l.scheduleLocked(grace, "last window disconnected", !normal)
}

func (l *windowLifetime) scheduleLocked(delay time.Duration, reason string, abnormal bool) {
	l.generation++
	generation := l.generation
	if l.timer != nil {
		l.timer.Stop()
	}
	log.Printf("Desktop window waiting %s: %s", delay, reason)
	l.timer = time.AfterFunc(delay, func() {
		// Never hold the lifetime mutex while querying the local backend: a
		// refreshed window must be able to attach immediately during that check.
		busy := abnormal && l.abnormalBusy != nil && l.abnormalBusy()
		l.mu.Lock()
		defer l.mu.Unlock()
		if l.finished || l.generation != generation || l.connections != 0 {
			return
		}
		if busy {
			l.scheduleLocked(l.timeouts.abnormalClose, "downloads pending or status unavailable after abnormal window disconnect", true)
			return
		}
		l.finished = true
		log.Printf("Desktop UI stopping: %s", reason)
		close(l.done)
	})
}

func (d *desktop) windowDownloadsBusy() bool {
	d.mu.Lock()
	owned := d.child != nil && d.child.running()
	starting := d.starting
	d.mu.Unlock()
	return starting || (owned && d.requireIdleDownloads() != nil)
}

func (d *desktop) handleWindow(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "请使用 WebSocket 连接。")
		return
	}
	// Browsers always send Origin for WebSocket. Requiring it explicitly also
	// prevents an unauthenticated or cross-origin request from keeping us alive.
	token := r.URL.Query().Get("token")
	authorized := d.hasToken(r, true)
	if token != "" {
		authorized = subtle.ConstantTimeCompare([]byte(token), []byte(d.token)) == 1
	}
	if r.Header.Get("Origin") != d.origin || !authorized {
		writeError(w, http.StatusForbidden, "会话已失效，请重新打开应用。")
		return
	}
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer conn.CloseNow()
	if d.windows != nil && !d.windows.attach() {
		_ = conn.Close(websocket.StatusGoingAway, "application shutting down")
		return
	}
	d.autoConnect.windowConnected()
	conn.SetReadLimit(1024)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	// Ping/pong is handled by the browser, including when the window is
	// minimized. It avoids tying app lifetime to throttled JavaScript timers.
	go func() {
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				pingCtx, pingCancel := context.WithTimeout(ctx, 10*time.Second)
				err := conn.Ping(pingCtx)
				pingCancel()
				if err != nil {
					_ = conn.CloseNow()
					return
				}
			}
		}
	}()
	for {
		if _, _, err := conn.Read(ctx); err != nil {
			if d.windows != nil {
				d.windows.detach(websocket.CloseStatus(err) == websocket.StatusNormalClosure)
			}
			return
		}
	}
}

func waitForDesktopExit(ctx context.Context, serverErr <-chan error, windowDone, browserLauncherDone <-chan struct{}) error {
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-windowDone:
			return nil
		case <-browserLauncherDone:
			// This is diagnostic only: Edge may restart or delegate to a child.
			log.Printf("Desktop browser launcher exited; waiting for actual window connection lifecycle")
			browserLauncherDone = nil
		case err := <-serverErr:
			if err != nil && err != http.ErrServerClosed {
				return err
			}
			return nil
		}
	}
}
