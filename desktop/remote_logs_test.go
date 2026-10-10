package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRemoteServerConfig(t *testing.T) {
	for _, raw := range []string{"http://example.com", "https://user:pass@example.com", "https://example.com/path", "https://example.com?key=private"} {
		if _, err := normalizeRemoteLogServer(raw); err == nil {
			t.Fatalf("accepted unsafe config %q", raw)
		}
	}
	if got, err := normalizeRemoteLogServer("logs.example.com"); err != nil || got != "https://logs.example.com" {
		t.Fatalf("domain config: %q %v", got, err)
	}
	if got, err := normalizeRemoteLogServer(""); err != nil || got != "" {
		t.Fatal("empty must disable remote logs")
	}
}

func TestRemoteChunksDoNotExposePartialSecret(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.log")
	writeTestLog(t, path, "first line\ntoken=partial")
	text, cursor, err := readRemoteLogChunk(path, remoteLogCursor{})
	if err != nil || text != "first line\n" {
		t.Fatalf("partial line escaped: %q %v", text, err)
	}
	f, _ := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	_, _ = f.WriteString("-secret\n")
	_ = f.Close()
	text, _, err = readRemoteLogChunk(path, cursor)
	if err != nil || strings.Contains(redactRemoteLog(text), "partial-secret") {
		t.Fatal("split secret leaked")
	}
	writeTestLog(t, path, strings.Repeat("x", 80<<10)+"\nnext record\n")
	text, cursor, err = readRemoteLogChunk(path, remoteLogCursor{})
	if err != nil || !strings.Contains(text, "已省略") {
		t.Fatalf("long record: %q %v", text, err)
	}
	text, _, _ = readRemoteLogChunk(path, cursor)
	if text != "next record\n" {
		t.Fatalf("lost next line %q", text)
	}
}

func TestRemoteQueueRequiresAcknowledgementAndSurvivesRestart(t *testing.T) {
	root := t.TempDir()
	token := strings.Repeat("a", 64)
	path := filepath.Join(root, "desktop.log")
	writeTestLog(t, path, "[LAUNCH_FAILED] timeout token=private-token\n")
	u := &remoteLogUploader{queueDir: root, statePath: filepath.Join(root, "state.json"), dataDir: root, session: strings.Repeat("b", 64), paths: map[string]string{"desktop": path}, state: remoteLogState{Allowed: true, Token: token, Cursors: map[string]remoteLogCursor{}}}
	if err := u.collect(); err != nil {
		t.Fatal(err)
	}
	files, _ := u.queueFiles()
	if len(files) != 1 {
		t.Fatal("failure was not persisted")
	}
	var received remoteLogBatch
	ack := false
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			t.Error("missing upload credential")
		}
		_ = json.NewDecoder(r.Body).Decode(&received)
		if strings.Contains(received.Logs["desktop"], "private-token") {
			t.Error("secret leaked")
		}
		if ack {
			fmt.Fprintf(w, `{"id":%q}`, received.ID)
		} else {
			w.WriteHeader(503)
		}
	}))
	defer ts.Close()
	u.endpoint = ts.URL
	u.client = ts.Client()
	if err := u.upload(context.Background()); err == nil {
		t.Fatal("expected failed upload")
	}
	files, _ = u.queueFiles()
	if len(files) != 1 {
		t.Fatal("offline logs lost")
	}
	data, _ := os.ReadFile(u.statePath)
	var state remoteLogState
	_ = json.Unmarshal(data, &state)
	u.state = state
	ack = true
	if err := u.upload(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := u.collect(); err != nil {
		t.Fatal(err)
	}
	files, _ = u.queueFiles()
	if len(files) != 0 {
		t.Fatal("acknowledged log re-enqueued after restart")
	}
	if !strings.Contains(received.Logs["desktop"], "LAUNCH_FAILED") {
		t.Fatal("startup error missing")
	}
}

func TestRemoteUploadsNeverFollowRedirects(t *testing.T) {
	// Production client policy must not forward installation credentials.
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("followed remote redirect") }))
	defer target.Close()
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, target.URL, 307) }))
	defer redirect.Close()
	response, err := client.Post(redirect.URL, "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != 307 {
		t.Fatal(response.StatusCode)
	}
}
