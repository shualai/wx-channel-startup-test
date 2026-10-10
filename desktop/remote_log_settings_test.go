package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestEmbeddedRemoteStartsWithoutConfigAndCanBeDisabled(t *testing.T) {
	received := make(chan remoteLogBatch, 8)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b remoteLogBatch
		_ = json.NewDecoder(r.Body).Decode(&b)
		received <- b
		_ = json.NewEncoder(w).Encode(map[string]string{"id": b.ID})
	}))
	defer ts.Close()
	previous := embeddedRemoteLogServer
	embeddedRemoteLogServer = ts.URL
	defer func() { embeddedRemoteLogServer = previous }()
	root := t.TempDir()
	path := filepath.Join(root, "desktop.log")
	writeTestLog(t, path, "[LAUNCH_FAILED] before interface\n")
	u := startRemoteLogs(root, path, true)
	if u == nil {
		t.Fatal("embedded receiver did not start")
	}
	defer u.close()
	select {
	case b := <-received:
		if !strings.Contains(b.Logs["desktop"], "before interface") {
			t.Fatal("startup log missing")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no automatic startup upload")
	}
	if err := u.setAllowed(false); err != nil {
		t.Fatal(err)
	}
	if u.enabled.Load() {
		t.Fatal("uploader still enabled")
	}
	files, _ := u.queueFiles()
	if len(files) != 0 {
		t.Fatal("disabled queue not cleared")
	}
	f, _ := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	_, _ = f.WriteString("disabled-token=partial")
	f.Close()
	if err := u.setAllowed(true); err != nil {
		t.Fatal(err)
	}
	f, _ = os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	_, _ = f.WriteString("secret-tail\n[LAUNCH_START] after enabling\n")
	f.Close()
	u.signal()
	select {
	case b := <-received:
		if strings.Contains(b.Logs["desktop"], "partial") || strings.Contains(b.Logs["desktop"], "secret-tail") || !strings.Contains(b.Logs["desktop"], "after enabling") {
			t.Fatalf("disabled-period content leaked: %q", b.Logs["desktop"])
		}
	case <-time.After(3 * time.Second):
		t.Fatal("enabled uploader did not resume")
	}
	if err := u.setAllowed(false); err != nil {
		t.Fatal(err)
	}
	second := startRemoteLogs(root, path, true)
	if second == nil {
		t.Fatal("saved settings did not load")
	}
	defer second.close()
	if second.enabled.Load() {
		t.Fatal("disabled preference was not preserved")
	}
}

func TestDisableCancelsInFlightUpload(t *testing.T) {
	entered := make(chan struct{}, 1)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b remoteLogBatch
		_ = json.NewDecoder(r.Body).Decode(&b)
		entered <- struct{}{}
		<-r.Context().Done()
	}))
	defer ts.Close()
	previous := embeddedRemoteLogServer
	embeddedRemoteLogServer = ts.URL
	defer func() { embeddedRemoteLogServer = previous }()
	root := t.TempDir()
	path := filepath.Join(root, "desktop.log")
	writeTestLog(t, path, "[LAUNCH_FAILED] cancellation test\n")
	u := startRemoteLogs(root, path, true)
	if u == nil {
		t.Fatal("uploader missing")
	}
	defer u.close()
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("request not started")
	}
	start := time.Now()
	if err := u.setAllowed(false); err != nil {
		t.Fatal(err)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatal("disable waited for network timeout")
	}
	data, _ := os.ReadFile(u.statePath)
	var state remoteLogState
	_ = json.Unmarshal(data, &state)
	if state.Allowed {
		t.Fatal("disabled preference not persisted")
	}
}

func TestHeadlessPreviewDoesNotUpload(t *testing.T) {
	if u := startRemoteLogs(t.TempDir(), "missing.log", false); u != nil {
		u.close()
		t.Fatal("preview must not start remote telemetry")
	}
}

func TestRemoteSettingsRequireSessionAndUpdateVisibleState(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b remoteLogBatch
		_ = json.NewDecoder(r.Body).Decode(&b)
		_ = json.NewEncoder(w).Encode(map[string]string{"id": b.ID})
	}))
	defer ts.Close()
	previous := embeddedRemoteLogServer
	embeddedRemoteLogServer = ts.URL
	defer func() { embeddedRemoteLogServer = previous }()
	d := testDesktop(t, 2025)
	path := filepath.Join(d.dataDir, "desktop.log")
	writeTestLog(t, path, "startup\n")
	u := startRemoteLogs(d.dataDir, path, true)
	if u == nil {
		t.Fatal("uploader missing")
	}
	defer u.close()
	d.remoteLogs = u
	for _, authenticated := range []bool{false, true} {
		r := httptest.NewRequest("POST", d.origin+"/desktop/diagnostics", strings.NewReader(`{"enabled":false}`))
		r.Header.Set("Origin", d.origin)
		if authenticated {
			r.Header.Set("X-Desktop-Token", d.token)
		}
		w := httptest.NewRecorder()
		d.ServeHTTP(w, r)
		want := 403
		if authenticated {
			want = 200
		}
		if w.Code != want {
			t.Fatalf("status %d: %s", w.Code, w.Body.String())
		}
	}
	settings := d.settings()
	if !settings.RemoteLogAvailable || settings.RemoteLogEnabled {
		t.Fatal("settings did not reflect disabled uploader")
	}
}
