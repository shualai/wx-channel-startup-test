package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNativeUIUsesInProcessHandlerWithoutWindowSocket(t *testing.T) {
	root := t.TempDir()
	web := copyStartupFixture(t)
	if err := validateNativeAssets(web); err != nil {
		t.Fatal(err)
	}
	d, err := newDesktop(filepath.Join(root, "missing.exe"), web, root, 2025, nativeOrigin)
	if err != nil {
		t.Fatal(err)
	}
	defer d.close()
	d.nativeUI = true
	d.configureAutoConnect(false, true)
	handler := nativeUIHandler(d)
	for _, path := range []string{"/", "/index.html", "/studio", "/js/window-lifetime.js"} {
		r := httptest.NewRequest("GET", nativeOrigin+path, nil)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatalf("native resource %s: %d %s", path, w.Code, w.Body.String())
		}
		if path == "/" && !strings.Contains(w.Body.String(), `data-ui="vue3"`) {
			t.Fatal("native entry is not the Vue UI")
		}
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest("GET", nativeOrigin+"/desktop/session", nil))
	var session struct {
		Token        string `json:"token"`
		WindowSocket bool   `json:"windowSocket"`
	}
	if json.Unmarshal(w.Body.Bytes(), &session) != nil || session.Token == "" || session.WindowSocket {
		t.Fatal("native page requested a TCP WebSocket")
	}
	r := httptest.NewRequest("GET", nativeOrigin+"/desktop/settings", nil)
	r.Header.Set("X-Desktop-Token", session.Token)
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatal("native API failed", w.Body.String())
	}
	r = httptest.NewRequest("GET", nativeOrigin+"/desktop/settings", nil)
	r.Header.Set("Origin", "https://evil.example")
	r.Header.Set("X-Desktop-Token", session.Token)
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	if w.Code != http.StatusForbidden {
		t.Fatal("native origin validation bypassed")
	}
	if d.child != nil || d.starting {
		t.Fatal("manual native UI started backend")
	}
}
func TestNativeAssetsRejectMissingBundle(t *testing.T) {
	root := copyStartupFixture(t)
	if err := os.Remove(filepath.Join(root, "studio-assets", "studio-A1b2c3.js")); err != nil {
		t.Fatal(err)
	}
	if err := validateNativeAssets(root); err == nil || !strings.Contains(err.Error(), "studio-A1b2c3.js") {
		t.Fatal("missing asset not diagnosed", err)
	}
}
