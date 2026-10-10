package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRunRecordsMissingResourcesBeforeWindowOpens(t *testing.T) {
	root := t.TempDir()
	oldFlags, oldArgs := flag.CommandLine, os.Args
	flag.CommandLine = flag.NewFlagSet("diagnostic-test", flag.ContinueOnError)
	flag.CommandLine.SetOutput(io.Discard)
	os.Args = []string{"diagnostic-test", "--no-browser", "--backend", filepath.Join(root, "missing.exe"), "--web-root", filepath.Join(root, "missing-web"), "--data-dir", root}
	defer func() { flag.CommandLine, os.Args = oldFlags, oldArgs }()
	err := run()
	if err == nil || !strings.Contains(err.Error(), "诊断日志") {
		t.Fatalf("missing visible error: %v", err)
	}
	content, readErr := os.ReadFile(filepath.Join(root, "desktop.log"))
	if readErr != nil || !strings.Contains(string(content), "LAUNCH_FAILED") || !strings.Contains(string(content), "studio.html") {
		t.Fatalf("early startup failure not recorded: %v %s", readErr, content)
	}
}

func TestProcessProbeErrorIsNotReportedAsMissingWeChat(t *testing.T) {
	d := testDesktop(t, 2025)
	fakeOwned(d)
	writeTestLog(t, d.backendPath, "fake executable")
	body := `{"code":0,"data":{"runtime":{"lifecycle":{"state":"waiting_for_wechat","wechat_running":false,"last_error":"process probe failed: access denied"}}}}`
	d.client = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	s := d.status()
	if s.State != "needs_attention" || s.DiagnosticCode != "WECHAT_DETECTION_FAILED" || !strings.Contains(s.DiagnosticDetail, "access denied") {
		t.Fatalf("lost process error: %+v", s)
	}
}

func TestStatusDiagnosticLogsOnlyTransitions(t *testing.T) {
	d := testDesktop(t, 2025)
	var output bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&output)
	defer log.SetOutput(previous)
	s := desktopStatus{State: "error", DiagnosticDetail: "token=" + d.token}
	d.recordStatusDiagnostic(&s)
	d.recordStatusDiagnostic(&s)
	if strings.Count(output.String(), "CONNECTION_STATUS") != 1 || strings.Contains(output.String(), d.token) {
		t.Fatalf("duplicate or unsanitized status: %s", output.String())
	}
	s.State = "ready"
	d.recordStatusDiagnostic(&s)
	if strings.Count(output.String(), "CONNECTION_STATUS") != 2 {
		t.Fatal("recovery not recorded")
	}
}

func TestStatusProbeTimeoutBecomesActionable(t *testing.T) {
	d := testDesktop(t, 2025)
	d.statusFailureSince = time.Now().Add(-20 * time.Second)
	s := desktopStatus{State: "starting"}
	d.statusProbeFailed(&s, "STATUS_HTTP_ERROR", "HTTP 401")
	if s.State != "error" || s.DiagnosticDetail != "HTTP 401" {
		t.Fatalf("lost timeout: %+v", s)
	}
}

func TestDiagnosticReportIncludesAllSourcesAndRequiresAuth(t *testing.T) {
	d := testDesktop(t, 2025)
	writeTestLog(t, filepath.Join(d.dataDir, "desktop.log"), "[LAUNCH_FAILED] test\n")
	writeTestLog(t, filepath.Join(d.workDir, "desktop-backend.log"), "[BACKEND_EXIT] exit_code=2 token="+d.backendToken+"\n")
	writeTestLog(t, filepath.Join(d.workDir, "logs", "wx_channel.log"), "[微信连接] failed https://media.example/v?token=private-media\n")
	if w := request(d, "GET", "/desktop/logs?source=diagnostics", "", ""); w.Code != 403 {
		t.Fatal("report must require authentication")
	}
	w := request(d, "GET", "/desktop/logs?source=diagnostics", d.origin, d.token)
	var report desktopLog
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &report) != nil {
		t.Fatal(w.Body.String())
	}
	for _, want := range []string{"软件构建", "LAUNCH_FAILED", "BACKEND_EXIT", "[微信连接]", "BACKEND_MISSING"} {
		if !strings.Contains(report.Text, want) {
			t.Fatalf("missing %s", want)
		}
	}
	if strings.Contains(report.Text, d.backendToken) || strings.Contains(report.Text, "private-media") {
		t.Fatal("report leaked a credential")
	}
}

func TestStartupLoggingWorksBeforeResourcesAndWithDeniedDirectory(t *testing.T) {
	root := t.TempDir()
	f, err := openStartupLog(filepath.Join(root, "new-data"))
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("extraction failed\n")
	path := f.Name()
	_ = f.Close()
	b, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(b), "extraction failed") {
		t.Fatal("early error missing")
	}
	blocked := filepath.Join(root, "blocked")
	writeTestLog(t, blocked, "regular file")
	f, err = openStartupLog(filepath.Join(blocked, "child"))
	if err != nil {
		t.Fatal(err)
	}
	path = f.Name()
	_ = f.Close()
	defer os.Remove(path)
	b, _ = os.ReadFile(path)
	if !strings.Contains(string(b), "LOG_DIRECTORY_FAILED") {
		t.Fatal("fallback lost filesystem error")
	}
}

func TestClientErrorsAreAuthenticatedRedactedAndRateLimited(t *testing.T) {
	d := testDesktop(t, 2025)
	var output bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&output)
	defer log.SetOutput(previous)
	for i := 0; i < 12; i++ {
		r := httptest.NewRequest("POST", d.origin+"/desktop/client-error", strings.NewReader(`{"source":"vue","message":"token=`+d.token+`"}`))
		r.Header.Set("Origin", d.origin)
		if i > 0 {
			r.Header.Set("X-Desktop-Token", d.token)
		}
		w := httptest.NewRecorder()
		d.ServeHTTP(w, r)
		want := 200
		if i == 0 {
			want = 403
		}
		if i == 11 {
			want = 429
		}
		if w.Code != want {
			t.Fatalf("request %d: got %d want %d", i, w.Code, want)
		}
	}
	if strings.Contains(output.String(), d.token) || !strings.Contains(output.String(), "UI_ERROR") {
		t.Fatal("missing or unsafe UI diagnostics")
	}
}
