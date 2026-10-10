package main

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func TestAutoConnectModesAndPreviewSafety(t *testing.T) {
	for _, tc := range []struct {
		name                     string
		noBrowser, manualConnect bool
		wantEnabled              bool
	}{
		{"normal GUI", false, false, true},
		{"manual GUI", false, true, false},
		{"headless preview", true, false, false},
		{"headless manual preview", true, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := testDesktop(t, 2025)
			defer d.close()
			d.configureAutoConnect(tc.noBrowser, tc.manualConnect)
			var starts atomic.Int32
			d.autoConnect.start = func() error { starts.Add(1); return nil }
			for _, path := range []string{"/studio", "/desktop/session", "/desktop/status"} {
				if got := request(d, http.MethodGet, path, "", ""); got.Code != http.StatusOK {
					t.Fatalf("%s: %d", path, got.Code)
				}
			}
			if starts.Load() != 0 {
				t.Fatal("loading HTML/session/status started a backend before its window connected")
			}
			for _, path := range []string{"/desktop/session", "/desktop/status"} {
				var snapshot autoConnectStatus
				if err := json.Unmarshal(request(d, http.MethodGet, path, "", "").Body.Bytes(), &snapshot); err != nil {
					t.Fatal(err)
				}
				if snapshot.AutoConnectEnabled != tc.wantEnabled || snapshot.AutoConnectPending != tc.wantEnabled || snapshot.AutoConnectAttempted {
					t.Fatalf("%s has wrong initial state: %+v", path, snapshot)
				}
			}
			d.autoConnect.windowConnected()
			wantStarts := int32(0)
			if tc.wantEnabled {
				wantStarts = 1
			}
			if starts.Load() != wantStarts {
				t.Fatalf("starts = %d, want %d", starts.Load(), wantStarts)
			}
		})
	}
}

func TestAutomaticStartupIsOneAttemptEvenAfterFailure(t *testing.T) {
	var starts atomic.Int32
	auto := newAutoConnectOnce(true, func() error {
		starts.Add(1)
		return errors.New("permission prompt declined")
	})
	var wait sync.WaitGroup
	for i := 0; i < 32; i++ {
		wait.Add(1)
		go func() { defer wait.Done(); auto.windowConnected() }()
	}
	wait.Wait()
	if starts.Load() != 1 {
		t.Fatalf("concurrent windows/reloads attempted startup %d times", starts.Load())
	}
	got := auto.status()
	if !got.AutoConnectEnabled || got.AutoConnectPending || !got.AutoConnectAttempted {
		t.Fatalf("failed startup is still pending: %+v", got)
	}
}

func TestAuthenticatedWindowTriggersAutomaticStartupOnlyOnce(t *testing.T) {
	d, _ := windowTestServer(t)
	var starts atomic.Int32
	d.autoConnect = newAutoConnectOnce(true, func() error { starts.Add(1); return nil })
	for _, tc := range []struct{ origin, token string }{
		{d.origin, "wrong"}, {"https://elsewhere.example", d.token}, {"", d.token},
	} {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		conn, resp, err := websocket.Dial(ctx, "ws://"+d.host+"/desktop/window?token="+tc.token, &websocket.DialOptions{HTTPHeader: http.Header{"Origin": {tc.origin}}})
		cancel()
		if conn != nil {
			_ = conn.CloseNow()
		}
		if err == nil || resp == nil || resp.StatusCode != http.StatusForbidden {
			t.Fatalf("invalid window accepted: response=%v, error=%v", resp, err)
		}
	}
	if starts.Load() != 0 {
		t.Fatal("unauthenticated window started service")
	}
	first := windowDial(t, d, d.token)
	_ = first.Close(websocket.StatusNormalClosure, "refresh")
	replacement := windowDial(t, d, d.token)
	_ = replacement.Close(websocket.StatusNormalClosure, "closed")
	if starts.Load() != 1 {
		t.Fatalf("expected one automatic start across refresh, got %d", starts.Load())
	}
}

func TestManualStopCancelsPendingAutomaticStartup(t *testing.T) {
	d, _ := windowTestServer(t)
	var starts atomic.Int32
	d.autoConnect = newAutoConnectOnce(true, func() error { starts.Add(1); return nil })
	if got := request(d, http.MethodPost, "/desktop/disconnect", d.origin, d.token); got.Code != http.StatusOK {
		t.Fatalf("stop: %d %s", got.Code, got.Body.String())
	}
	conn := windowDial(t, d, d.token)
	_ = conn.Close(websocket.StatusNormalClosure, "closed")
	if starts.Load() != 0 || d.autoConnect.status().AutoConnectPending {
		t.Fatal("opening/refeshing a window undid the user's stop")
	}
}

func TestAutomaticStartupCancellationWaitsForInFlightCallback(t *testing.T) {
	entered, release, finished := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var starts atomic.Int32
	auto := newAutoConnectOnce(true, func() error {
		starts.Add(1)
		close(entered)
		<-release
		return nil
	})
	go auto.windowConnected()
	<-entered
	go func() { auto.cancel(); close(finished) }()
	assertStillOpen(t, finished, 10*time.Millisecond)
	close(release)
	awaitClosed(t, finished)
	auto.windowConnected()
	if starts.Load() != 1 || auto.status().AutoConnectPending {
		t.Fatal("cancelled automatic start was scheduled again")
	}
}

func TestAutomaticStartupFailureIsVisibleWithoutRepeatedLaunch(t *testing.T) {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	d := testDesktop(t, ln.Addr().(*net.TCPAddr).Port)
	defer d.close()
	// Port ownership fails before a process or UAC request can be created.
	if err := os.WriteFile(d.backendPath, []byte("nonexecutable test sentinel"), 0600); err != nil {
		t.Fatal(err)
	}
	d.configureAutoConnect(false, false)
	if got := d.status(); got.State != "starting" || got.NeedsConnect || !got.AutoConnectPending {
		t.Fatalf("automatic startup incorrectly asks user to connect: %+v", got)
	}
	d.autoConnect.windowConnected()
	got := d.status()
	if got.State != "error" || !got.NeedsConnect || got.AutoConnectPending || !got.AutoConnectAttempted || !strings.Contains(got.Backend.Error, "已被其他程序使用") {
		t.Fatalf("automatic failure not shown for manual recovery: %+v", got)
	}
	d.autoConnect.windowConnected()
	if d.child != nil || d.starting {
		t.Fatal("failed automatic connection launched a backend")
	}
	// Explicit retry stays available, with the same accurate port error.
	if retry := request(d, http.MethodPost, "/desktop/connect", d.origin, d.token); retry.Code != http.StatusConflict {
		t.Fatalf("manual retry unavailable: %d %s", retry.Code, retry.Body.String())
	}
}

func TestAutoPendingDoesNotHideMissingBackendOrExplicitFailure(t *testing.T) {
	d := testDesktop(t, 2025)
	defer d.close()
	d.configureAutoConnect(false, false)
	if got := d.status(); got.State != "backend_missing" || !got.NeedsConnect {
		t.Fatalf("missing backend hidden by automatic startup: %+v", got)
	}
	if err := os.WriteFile(d.backendPath, []byte("nonexecutable test sentinel"), 0600); err != nil {
		t.Fatal(err)
	}
	d.lastError = "specific startup failure"
	if got := d.status(); got.State != "error" || got.Hint != d.lastError || !got.NeedsConnect {
		t.Fatalf("startup failure hidden by automatic startup: %+v", got)
	}
}

func TestClosingDesktopPreventsLateStartup(t *testing.T) {
	d := testDesktop(t, 2025)
	d.configureAutoConnect(false, false)
	d.close()
	d.autoConnect.windowConnected()
	if err := d.connect(); err == nil || !strings.Contains(err.Error(), "正在关闭") {
		t.Fatalf("closed desktop accepted a late connection: %v", err)
	}
	if d.child != nil || d.starting || d.autoConnect.status().AutoConnectPending {
		t.Fatal("closed desktop has a pending backend start")
	}
	if _, err := os.Stat(d.workDir); !os.IsNotExist(err) {
		t.Fatal("closed desktop created backend working files")
	}
}
