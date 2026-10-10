package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Optional protocol test against any separately running compatible receiver.
// The executable and test data are isolated; no real user logs are uploaded.
func TestRemoteEarlyStartupIntegration(t *testing.T) {
	endpoint := os.Getenv("WX_DIAGNOSTICS_TEST_URL")
	if endpoint == "" {
		t.Skip("set a local receiver URL to run the separate-project integration test")
	}
	u, err := url.Parse(endpoint)
	if err != nil || u.Hostname() != "127.0.0.1" {
		t.Fatal("integration test accepts loopback only")
	}
	root := t.TempDir()
	previousEndpoint := embeddedRemoteLogServer
	embeddedRemoteLogServer = endpoint
	defer func() { embeddedRemoteLogServer = previousEndpoint }()
	sum := sha256.Sum256([]byte(endpoint))
	dir := filepath.Join(root, "remote-logs", hex.EncodeToString(sum[:16]))
	_ = os.MkdirAll(dir, 0700)
	token, _ := randomToken()
	state := remoteLogState{Allowed: true, Token: token, Cursors: map[string]remoteLogCursor{}}
	if err = atomicRemoteJSON(filepath.Join(dir, "state.json"), state); err != nil {
		t.Fatal(err)
	}
	oldFlags, oldArgs := flag.CommandLine, os.Args
	flag.CommandLine = flag.NewFlagSet("remote-test", flag.ContinueOnError)
	flag.CommandLine.SetOutput(io.Discard)
	os.Args = []string{"remote-test", "--backend", filepath.Join(root, "missing.exe"), "--web-root", filepath.Join(root, "missing-web"), "--data-dir", root}
	defer func() { flag.CommandLine, os.Args = oldFlags, oldArgs }()
	if err = run(); err == nil {
		t.Fatal("expected UI resource startup failure")
	}
	id := sha256.Sum256([]byte(token))
	request, _ := http.NewRequest("GET", endpoint+"/admin/api/device/"+hex.EncodeToString(id[:])+"/export", nil)
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	bodyJSON, _ := json.Marshal(map[string]string{"username": "admin", "password": os.Getenv("WX_DIAGNOSTICS_TEST_PASSWORD")})
	loginRequest, _ := http.NewRequest("POST", endpoint+"/admin/api/auth/login", strings.NewReader(string(bodyJSON)))
	loginRequest.Header.Set("Origin", endpoint)
	loginRequest.Header.Set("Content-Type", "application/json")
	loginResponse, loginErr := client.Do(loginRequest)
	if loginErr != nil {
		t.Fatal(loginErr)
	}
	loginResponse.Body.Close()
	if loginResponse.StatusCode != 200 {
		t.Fatal("test admin login failed")
	}
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(response.Body)
	if response.StatusCode != 200 || !strings.Contains(string(body), "LAUNCH_FAILED") || !strings.Contains(string(body), "studio.html") {
		t.Fatalf("startup failure did not reach independent receiver: status=%d body=%s", response.StatusCode, body)
	}
	if strings.Contains(string(body), token) {
		t.Fatal("upload credential leaked")
	}
}
