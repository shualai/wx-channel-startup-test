package main

import (
	"context"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func assertStillOpen(t *testing.T, done <-chan struct{}, duration time.Duration) {
	t.Helper()
	select {
	case <-done:
		t.Fatal("desktop stopped while a window could still be active")
	case <-time.After(duration):
	}
}

func awaitClosed(t *testing.T, done <-chan struct{}) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("desktop did not finish after the last window closed")
	}
}

func TestBrowserLauncherExitDoesNotStopDesktop(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	launcherDone, windowDone, finished := make(chan struct{}), make(chan struct{}), make(chan struct{})
	go func() {
		_ = waitForDesktopExit(ctx, make(chan error), windowDone, launcherDone)
		close(finished)
	}()
	close(launcherDone)
	assertStillOpen(t, finished, 30*time.Millisecond)
	close(windowDone)
	awaitClosed(t, finished)
}

func TestWindowLifetimeStartupAndConnectedWindow(t *testing.T) {
	l := newWindowLifetime(windowTimeouts{30 * time.Millisecond, 20 * time.Millisecond, 50 * time.Millisecond}, nil)
	defer l.stop()
	l.start()
	if !l.attach() {
		t.Fatal("window attach rejected")
	}
	assertStillOpen(t, l.done, 80*time.Millisecond)
	l.detach(true)
	awaitClosed(t, l.done)
}

func TestWindowLifetimeNoWindowTimesOut(t *testing.T) {
	l := newWindowLifetime(windowTimeouts{20 * time.Millisecond, 20 * time.Millisecond, 50 * time.Millisecond}, nil)
	defer l.stop()
	l.start()
	awaitClosed(t, l.done)
	if l.attach() {
		t.Fatal("late window revived an already stopped desktop")
	}
}

func TestWindowLifetimeReloadAndLastWindowClose(t *testing.T) {
	l := newWindowLifetime(windowTimeouts{time.Second, 80 * time.Millisecond, 100 * time.Millisecond}, nil)
	defer l.stop()
	l.start()
	l.attach()
	l.detach(true)
	assertStillOpen(t, l.done, 10*time.Millisecond)
	l.attach() // F5 establishes a replacement connection during grace.
	assertStillOpen(t, l.done, 120*time.Millisecond)
	l.attach() // Another renderer must keep the app alive as well.
	l.detach(true)
	assertStillOpen(t, l.done, 120*time.Millisecond)
	l.detach(true)
	awaitClosed(t, l.done)
}

func TestAbnormalWindowDisconnectKeepsActiveDownloads(t *testing.T) {
	var busy atomic.Bool
	busy.Store(true)
	l := newWindowLifetime(windowTimeouts{time.Second, 10 * time.Millisecond, 35 * time.Millisecond}, busy.Load)
	defer l.stop()
	l.start()
	l.attach()
	l.detach(false)
	assertStillOpen(t, l.done, 100*time.Millisecond)
	busy.Store(false)
	awaitClosed(t, l.done)
}

func windowTestServer(t *testing.T) (*desktop, *httptest.Server) {
	t.Helper()
	d := testDesktop(t, 2025)
	server := httptest.NewUnstartedServer(nil)
	d.origin = "http://" + server.Listener.Addr().String()
	d.host = server.Listener.Addr().String()
	d.windows = newWindowLifetime(windowTimeouts{time.Second, 25 * time.Millisecond, 90 * time.Millisecond}, nil)
	server.Config.Handler = logUIRequests(d, log.New(io.Discard, "", 0))
	server.Start()
	d.windows.start()
	t.Cleanup(func() { d.windows.stop(); server.Close(); d.close() })
	return d, server
}

func windowDial(t *testing.T, d *desktop, token string) *websocket.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	conn, resp, err := websocket.Dial(ctx, "ws://"+d.host+"/desktop/window?token="+token, &websocket.DialOptions{HTTPHeader: http.Header{"Origin": {d.origin}}})
	if err != nil {
		if resp != nil {
			t.Fatalf("window websocket HTTP %d: %v", resp.StatusCode, err)
		}
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.CloseNow() })
	return conn
}

func TestWindowSocketTracksUIAndSupportsRefresh(t *testing.T) {
	d, server := windowTestServer(t)
	conn := windowDial(t, d, d.token)
	if err := conn.Close(websocket.StatusNormalClosure, "pagehide"); err != nil {
		t.Fatal(err)
	}
	replacement := windowDial(t, d, d.token)
	assertStillOpen(t, d.windows.done, 60*time.Millisecond)
	resp, err := http.Get(server.URL + "/studio")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("live window UI became unavailable: %d", resp.StatusCode)
	}
	_ = replacement.Close(websocket.StatusNormalClosure, "pagehide")
	awaitClosed(t, d.windows.done)
}

func TestWindowSocketRejectsUnauthenticatedAndForeignOrigin(t *testing.T) {
	d, _ := windowTestServer(t)
	for _, tc := range []struct{ name, origin, token string }{
		{"missing token", d.origin, ""},
		{"wrong token", d.origin, "wrong"},
		{"foreign origin", "https://evil.example", d.token},
		{"missing origin", "", d.token},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			_, resp, err := websocket.Dial(ctx, "ws://"+d.host+"/desktop/window?token="+tc.token, &websocket.DialOptions{HTTPHeader: http.Header{"Origin": {tc.origin}}})
			if err == nil || resp == nil || resp.StatusCode != http.StatusForbidden {
				t.Fatalf("unexpected authentication result: response=%v error=%v", resp, err)
			}
		})
	}
	d.windows.mu.Lock()
	connections := d.windows.connections
	d.windows.mu.Unlock()
	if connections != 0 {
		t.Fatal("invalid websocket counted as an active window")
	}
}

func TestWindowSocketQueryTokenOverridesDifferentWindowCookie(t *testing.T) {
	d, _ := windowTestServer(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, "ws://"+d.host+"/desktop/window?token="+d.token, &websocket.DialOptions{HTTPHeader: http.Header{
		"Origin": {d.origin}, "Cookie": {d.sessionCookieName() + "=other-window-token"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	_ = conn.Close(websocket.StatusNormalClosure, "pagehide")
	awaitClosed(t, d.windows.done)
}

func TestNoBrowserModeNeverUsesWindowTimeout(t *testing.T) {
	d := testDesktop(t, 2025)
	if d.windows != nil {
		t.Fatal("lifetime enabled before a browser window was requested")
	}
	ctx, cancel := context.WithCancel(context.Background())
	finished := make(chan struct{})
	go func() {
		_ = waitForDesktopExit(ctx, make(chan error), nil, nil)
		close(finished)
	}()
	assertStillOpen(t, finished, 35*time.Millisecond)
	cancel()
	awaitClosed(t, finished)
}

func TestWindowSocketNeverLogsQueryToken(t *testing.T) {
	d := testDesktop(t, 2025)
	var output strings.Builder
	r := httptest.NewRequest(http.MethodGet, d.origin+"/desktop/window?token=must-stay-secret", nil)
	r.Header.Set("Origin", d.origin)
	logUIRequests(d, log.New(&output, "", 0)).ServeHTTP(httptest.NewRecorder(), r)
	if strings.Contains(output.String(), "must-stay-secret") {
		t.Fatal("window token leaked into HTTP log")
	}
}
