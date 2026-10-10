package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func saveDownloads(t *testing.T, d *desktop, path string) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(map[string]string{"downloadsDir": path})
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, d.origin+"/desktop/settings", strings.NewReader(string(body)))
	r.Header.Set("X-Desktop-Token", d.token)
	r.Header.Set("Origin", d.origin)
	w := httptest.NewRecorder()
	d.ServeHTTP(w, r)
	return w
}

func TestDownloadsSettingsPersistAndKeepOldFiles(t *testing.T) {
	d := testDesktop(t, 2025)
	oldDir := d.downloadsDir
	if err := os.MkdirAll(oldDir, 0700); err != nil {
		t.Fatal(err)
	}
	oldFile := filepath.Join(oldDir, "已有视频.mp4")
	if err := os.WriteFile(oldFile, []byte("old video"), 0600); err != nil {
		t.Fatal(err)
	}
	destination := filepath.Join(t.TempDir(), "新建文件夹 带空格", "视频")
	w := saveDownloads(t, d, destination)
	if w.Code != 200 {
		t.Fatalf("save: %d %s", w.Code, w.Body.String())
	}
	if d.child != nil || d.starting {
		t.Fatal("saving a destination launched the backend")
	}
	if d.downloadsDir != destination {
		t.Fatalf("wrong destination: %s", d.downloadsDir)
	}
	if data, err := os.ReadFile(oldFile); err != nil || string(data) != "old video" {
		t.Fatal("old media moved or changed")
	}
	loaded, err := newDesktop(d.backendPath, d.webRoot, d.dataDir, d.port, d.origin)
	if err != nil || loaded.downloadsDir != destination {
		t.Fatalf("settings not restored: %v", err)
	}
	if loaded.backendToken != d.backendToken || loaded.dataDir != d.dataDir {
		t.Fatal("runtime identity changed with media destination")
	}
	files, err := os.ReadDir(destination)
	if err != nil || len(files) != 0 {
		t.Fatalf("write probe was left behind: %v", err)
	}
	// Exercise atomic replacement of an existing settings file too.
	w = saveDownloads(t, d, oldDir)
	if w.Code != 200 {
		t.Fatalf("replace: %d %s", w.Code, w.Body.String())
	}
	saved, err := loadDesktopSettings(d.dataDir)
	if err != nil || saved.DownloadsDir != oldDir {
		t.Fatalf("replacement not persisted: %+v %v", saved, err)
	}
}

func TestDownloadsSettingsRejectInvalidAndDamagedData(t *testing.T) {
	d := testDesktop(t, 2025)
	previous := d.downloadsDir
	for _, path := range []string{"", "relative/path", "D:relative", "\x00bad", `\\.\PhysicalDrive0`} {
		if w := saveDownloads(t, d, path); w.Code != 400 {
			t.Fatalf("accepted %q: %d %s", path, w.Code, w.Body.String())
		}
	}
	blocked := filepath.Join(t.TempDir(), "file-not-directory")
	if err := os.WriteFile(blocked, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if w := saveDownloads(t, d, filepath.Join(blocked, "child")); w.Code != 400 {
		t.Fatalf("accepted invalid directory: %s", w.Body.String())
	}
	if d.downloadsDir != previous {
		t.Fatal("invalid request changed destination")
	}
	settingsPath := filepath.Join(d.dataDir, desktopSettingsFile)
	if err := os.WriteFile(settingsPath, []byte(`{"downloadsDir":`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadDesktopSettings(d.dataDir); err == nil {
		t.Fatal("corrupt settings were ignored")
	}
	if _, err := newDesktop(d.backendPath, d.webRoot, d.dataDir, d.port, d.origin); err == nil {
		t.Fatal("startup silently ignored corrupt settings")
	}
	if w := saveDownloads(t, d, filepath.Join(t.TempDir(), "new")); w.Code != 500 {
		t.Fatalf("corrupt settings overwritten: %s", w.Body.String())
	}
	if data, _ := os.ReadFile(settingsPath); string(data) != `{"downloadsDir":` {
		t.Fatal("corrupt settings file changed")
	}
}

func TestFolderPickerRequiresAuthenticatedUserActionAndCancelDoesNotSave(t *testing.T) {
	d := testDesktop(t, 2025)
	called := 0
	d.chooseFolder = func(initial string) (string, bool, error) {
		called++
		if initial != d.downloadsDir {
			t.Fatal("wrong starting folder")
		}
		return "", true, nil
	}
	for _, path := range []string{"/desktop/settings", "/desktop/choose-downloads"} {
		if w := request(d, "POST", path, d.origin, ""); w.Code != 403 {
			t.Fatalf("unauthenticated mutation: %s", path)
		}
		if w := request(d, "POST", path, "https://evil.example", d.token); w.Code != 403 {
			t.Fatalf("foreign origin accepted: %s", path)
		}
	}
	if called != 0 {
		t.Fatal("picker opened without authorization")
	}
	w := request(d, "POST", "/desktop/choose-downloads", d.origin, d.token)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"cancelled":true`) || called != 1 {
		t.Fatalf("picker cancel: %s", w.Body.String())
	}
	if _, err := os.Stat(filepath.Join(d.dataDir, desktopSettingsFile)); !os.IsNotExist(err) {
		t.Fatal("cancel persisted settings")
	}
	if request(d, "GET", "/desktop/settings", d.origin, "").Code != 403 {
		t.Fatal("settings exposed without session")
	}
	if request(d, "GET", "/desktop/settings", d.origin, d.token).Code != 200 {
		t.Fatal("authorized settings failed")
	}
}

func TestDownloadsSettingsRefuseBusyOrUncertainBackend(t *testing.T) {
	for _, tt := range []struct {
		name, body string
		code       int
	}{
		{"active", `{"code":0,"data":{"total":1,"running":1,"isRunning":true,"tasks":[{"status":"downloading"}]}}`, 200},
		{"starting batch", `{"code":0,"data":{"total":0,"running":0,"isRunning":true,"tasks":null}}`, 200},
		{"paused pending", `{"code":0,"data":{"total":1,"running":0,"isRunning":false,"tasks":[{"status":"pending"}]}}`, 200},
		{"stopping download", `{"code":0,"data":{"total":1,"running":0,"isRunning":false,"tasks":[{"status":"downloading"}]}}`, 200},
		{"unknown task", `{"code":0,"data":{"total":1,"running":0,"isRunning":false,"tasks":[{"status":"surprise"}]}}`, 200},
		{"incomplete snapshot", `{"code":0,"data":{"total":1,"running":0,"isRunning":false,"tasks":[]}}`, 200},
		{"missing state", `{"code":0,"data":{}}`, 200},
		{"malformed", `not JSON`, 200},
		{"server error", `{"code":0,"data":{"total":0,"running":0,"isRunning":false,"tasks":[]}}`, 500},
	} {
		t.Run(tt.name, func(t *testing.T) {
			d := testDesktop(t, 2025)
			old := d.downloadsDir
			fakeOwned(d)
			d.child.stopFn = func() error { t.Fatal("busy backend was stopped"); return nil }
			d.client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				if r.URL.Path != "/__wx_channels_api/batch_progress" || r.Header.Get("X-Local-Auth") != d.backendToken {
					t.Fatal("invalid state probe")
				}
				return &http.Response{StatusCode: tt.code, Body: io.NopCloser(strings.NewReader(tt.body))}, nil
			})}
			w := saveDownloads(t, d, filepath.Join(t.TempDir(), "new"))
			if w.Code != 409 || d.downloadsDir != old {
				t.Fatalf("busy/uncertain backend allowed save: %d %s", w.Code, w.Body.String())
			}
			if _, err := os.Stat(filepath.Join(d.dataDir, desktopSettingsFile)); !os.IsNotExist(err) {
				t.Fatal("rejected setting persisted")
			}
		})
	}
}

func TestDownloadsSettingsStopOnlyIdleOwnedBackendAndRequestReconnect(t *testing.T) {
	d := testDesktop(t, 2025)
	stopped := make(chan struct{})
	d.child = newManagedProcess(func() error { close(stopped); return nil }, func() { <-stopped }, nil)
	d.client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"code":0,"data":{"total":2,"running":0,"isRunning":false,"tasks":[{"status":"done"},{"status":"failed"}]}}`))}, nil
	})}
	dir := filepath.Join(t.TempDir(), "new")
	w := saveDownloads(t, d, dir)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"reconnectRequired":true`) || d.downloadsDir != dir {
		t.Fatalf("idle save failed: %d %s", w.Code, w.Body.String())
	}
	if d.child != nil || d.starting {
		t.Fatal("service was not stopped, or was restarted automatically")
	}
}
