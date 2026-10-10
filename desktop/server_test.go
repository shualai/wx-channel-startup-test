package main

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func testDesktop(t *testing.T, port int) *desktop {
	t.Helper()
	root := t.TempDir()
	web := filepath.Join(root, "web")
	if err := os.Mkdir(web, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(web, "studio.html"), []byte("<!doctype html><title>Studio</title>"), 0600); err != nil {
		t.Fatal(err)
	}
	d, err := newDesktop(filepath.Join(root, "missing-backend.exe"), web, filepath.Join(root, "data"), port, "http://127.0.0.1:34567")
	if err != nil {
		t.Fatal(err)
	}
	return d
}
func request(d *desktop, method, path, origin, token string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, d.origin+path, nil)
	if origin != "" {
		r.Header.Set("Origin", origin)
	}
	if token != "" {
		r.Header.Set("X-Desktop-Token", token)
	}
	w := httptest.NewRecorder()
	d.ServeHTTP(w, r)
	return w
}
func fakeOwned(d *desktop) {
	d.child = &managedProcess{done: make(chan struct{}), stopFn: func() error { return nil }}
}

func TestOpeningUIAndSessionNeverStartsBackend(t *testing.T) {
	d := testDesktop(t, 2025)
	for _, path := range []string{"/", "/desktop/session", "/desktop/status"} {
		w := request(d, "GET", path, "", "")
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
		}
	}
	if d.child != nil || d.starting {
		t.Fatal("visiting UI must not start backend")
	}
	if _, err := os.Stat(d.workDir); !os.IsNotExist(err) {
		t.Fatal("preview must not create backend work directory")
	}
}

func TestLocalSecurityBoundary(t *testing.T) {
	d := testDesktop(t, 2025)
	tests := []struct {
		name, host, origin, site, token string
		want                            int
	}{
		{"foreign origin", d.host, "https://evil.example", "", d.token, 403},
		{"null origin", d.host, "null", "", d.token, 403},
		{"rebound hostname", "evil.example:34567", "", "", d.token, 403},
		{"cross site", d.host, "", "cross-site", d.token, 403},
		{"other localhost origin", d.host, "", "same-site", d.token, 403},
		{"no token", d.host, d.origin, "same-origin", "", 403},
		{"wrong token", d.host, d.origin, "same-origin", "wrong", 403},
		{"authorized but missing backend", d.host, d.origin, "same-origin", d.token, 409},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest("POST", d.origin+"/desktop/connect", nil)
			r.Host = tt.host
			r.Header.Set("Origin", tt.origin)
			r.Header.Set("Sec-Fetch-Site", tt.site)
			r.Header.Set("X-Desktop-Token", tt.token)
			w := httptest.NewRecorder()
			d.ServeHTTP(w, r)
			if w.Code != tt.want {
				t.Fatalf("got %d: %s", w.Code, w.Body.String())
			}
		})
	}
	// A browser cookie alone must never authorize a mutation.
	r := httptest.NewRequest("POST", d.origin+"/desktop/disconnect", nil)
	r.AddCookie(&http.Cookie{Name: d.sessionCookieName(), Value: d.token})
	w := httptest.NewRecorder()
	d.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatal("write accepted cookie without header token")
	}
}

func TestSessionCookieAndCrossOriginDenial(t *testing.T) {
	d := testDesktop(t, 2025)
	w := request(d, "GET", "/desktop/session", "", "")
	cookies := w.Result().Cookies()
	if len(cookies) != 1 || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode {
		t.Fatal("session cookie lacks security attributes")
	}
	if request(d, "GET", "/desktop/session", "https://evil.example", "").Code != 403 {
		t.Fatal("foreign page can acquire token")
	}
}

func TestConnectDoesNotTakeOverOccupiedBackend(t *testing.T) {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	d := testDesktop(t, ln.Addr().(*net.TCPAddr).Port)
	// Nonexecutable sentinel: the occupied-port check must happen before launch.
	if err := os.WriteFile(d.backendPath, []byte("not executable"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := d.connect(); err == nil || !strings.Contains(err.Error(), "已被其他程序使用") {
		t.Fatalf("unexpected: %v", err)
	}
	if d.child != nil || d.starting {
		t.Fatal("attempted to start or adopt another backend")
	}
	if _, err := os.Stat(d.workDir); !os.IsNotExist(err) {
		t.Fatal("occupied backend changed working directory")
	}
}

func TestProxyRetainsBatchPathAndAddsBackendAuthentication(t *testing.T) {
	var capturedPath, capturedToken, capturedDesktopToken, capturedCookie string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedPath = r.URL.RequestURI()
		capturedToken = r.Header.Get("X-Local-Auth")
		capturedDesktopToken = r.Header.Get("X-Desktop-Token")
		capturedCookie = r.Header.Get("Cookie")
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.WriteHeader(503)
		_, _ = w.Write([]byte(`{"message":"page not ready"}`))
	}))
	defer upstream.Close()
	u, _ := url.Parse(upstream.URL)
	_, portText, _ := net.SplitHostPort(u.Host)
	port, _ := strconv.Atoi(portText)
	d := testDesktop(t, port)
	fakeOwned(d)
	w := request(d, "POST", "/__wx_channels_api/batch_download?x=1", d.origin, d.token)
	if w.Code != 503 || !strings.Contains(w.Body.String(), "page not ready") {
		t.Fatalf("upstream status/body lost: %d %s", w.Code, w.Body.String())
	}
	if capturedPath != "/__wx_channels_api/batch_download?x=1" {
		t.Fatalf("batch path rewritten: %s", capturedPath)
	}
	if capturedToken != d.backendToken || capturedDesktopToken != "" || capturedCookie != "" {
		t.Fatal("proxy authentication separation failed")
	}
	if w.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatal("upstream CORS leaked")
	}
	if d.lastProxyError == "" {
		t.Fatal("503 not recorded for desktop state")
	}
}

func TestProxyRequiresOwnedBackendAndProtectsRuntimeSettings(t *testing.T) {
	d := testDesktop(t, 2025)
	if request(d, "GET", "/api/status", d.origin, d.token).Code != 503 {
		t.Fatal("proxy accessed unowned backend")
	}
	fakeOwned(d)
	if request(d, "POST", "/api/settings", d.origin, d.token).Code != 403 {
		t.Fatal("fixed runtime settings may be overwritten")
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestStatusNeedsFreshReadyPage(t *testing.T) {
	d := testDesktop(t, 2025)
	fakeOwned(d)
	if err := os.WriteFile(d.backendPath, []byte("not executable"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		body, state string
		ready       bool
	}{
		{`{"code":0,"data":{"clients":1,"statuses":[{"key":"wxchannels:page","available":false,"ready_clients":0}],"runtime":{"lifecycle":{"state":"waiting_for_wechat","wechat_running":false}}}}`, "waiting_wechat", false},
		{`{"code":0,"data":{"clients":1,"statuses":[{"key":"wxchannels:page","available":true,"ready_clients":0}],"runtime":{"lifecycle":{"state":"waiting_for_client","wechat_running":true}}}}`, "page_preparing", false},
		{`{"code":0,"data":{"clients":0,"statuses":[{"key":"wxchannels:page","available":false,"ready_clients":0}],"runtime":{"lifecycle":{"state":"manual_required","wechat_running":true}}}}`, "needs_attention", false},
		{`{"code":0,"data":{"clients":1,"statuses":[{"key":"wxchannels:page","available":true,"ready_clients":1}],"runtime":{"lifecycle":{"state":"manual_required","wechat_running":true}}}}`, "ready", true},
		{`{"code":0,"data":{"clients":1,"statuses":[{"key":"wxchannels:page","available":true,"ready_clients":1}],"runtime":{"lifecycle":{"state":"healthy","wechat_running":true}}}}`, "ready", true},
	} {
		d.client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if r.Header.Get("X-Local-Auth") != d.backendToken {
				t.Fatal("status probe missing auth")
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(tt.body)), Header: make(http.Header)}, nil
		})}
		s := d.status()
		if s.State != tt.state || s.Channels.Ready != tt.ready {
			t.Fatalf("got %+v", s)
		}
		if s.State == "needs_attention" {
			if !s.Backend.Running || !s.Backend.APIReady || s.NeedsConnect {
				t.Fatalf("page connection failure must preserve the running service: %+v", s)
			}
			if !strings.HasPrefix(s.Hint, "微信已运行，但视频号页面尚未与下载服务连接") || !strings.Contains(s.Hint, "刷新已打开的视频号页面") {
				t.Fatalf("missing accurate state and recovery instructions: %q", s.Hint)
			}
		}
	}
}

func TestDisconnectStopsOnlyOwnedProcess(t *testing.T) {
	d := testDesktop(t, 2025)
	if err := d.disconnect(); err != nil {
		t.Fatal(err)
	}
	stopped := make(chan struct{})
	d.child = newManagedProcess(func() error { close(stopped); return nil }, func() { <-stopped }, nil)
	if err := d.disconnect(); err != nil {
		t.Fatal(err)
	}
	if d.child != nil {
		t.Fatal("owned process still registered after stop")
	}
}

func TestStatusReconnectIsHonestAndBounded(t *testing.T) {
	d := testDesktop(t, 2025)
	fakeOwned(d)
	if err := os.WriteFile(d.backendPath, []byte("not executable"), 0600); err != nil {
		t.Fatal(err)
	}
	ready := `{"code":0,"data":{"clients":1,"statuses":[{"key":"wxchannels:page","available":true,"ready_clients":1}],"runtime":{"lifecycle":{"state":"healthy","wechat_running":true}}}}`
	disconnected := `{"code":0,"data":{"clients":0,"statuses":[{"key":"wxchannels:page","available":false,"ready_clients":0}],"runtime":{"lifecycle":{"state":"manual_required","wechat_running":true}}}}`
	body := ready
	responseCode := http.StatusOK
	d.client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: responseCode, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
	})}
	if got := d.status(); got.State != "ready" || !got.Channels.Ready {
		t.Fatalf("initial connection: %+v", got)
	}
	responseCode = http.StatusServiceUnavailable
	if got := d.status(); got.State != "reconnecting" || got.Channels.Ready || got.Backend.APIReady {
		t.Fatalf("status probe failure was reported as ready or fresh setup: %+v", got)
	}
	responseCode = http.StatusOK
	body = disconnected
	if got := d.status(); got.State != "reconnecting" || got.Channels.Ready || got.NeedsConnect {
		t.Fatalf("brief disconnect: %+v", got)
	}
	d.lastPageReady = time.Now().Add(-pageReconnectGrace - time.Second)
	if got := d.status(); got.State != "needs_attention" || got.Channels.Ready {
		t.Fatalf("persistent disconnect hidden: %+v", got)
	}
	body = ready
	if got := d.status(); got.State != "ready" || !got.Channels.Ready {
		t.Fatalf("connection did not recover: %+v", got)
	}
	body = disconnected
	if got := d.status(); got.State != "reconnecting" || got.Channels.Ready {
		t.Fatalf("new disconnect did not get a fresh grace period: %+v", got)
	}
}

func TestReconnectDoesNotHideExplicitFailures(t *testing.T) {
	d := testDesktop(t, 2025)
	d.lastPageReady = time.Now()
	for _, state := range []string{"waiting_wechat", "error", "backend_missing", "idle"} {
		result := desktopStatus{State: state, Hint: "specific failure", Backend: backendStatus{Running: true}}
		d.trackPageConnection(&result, time.Now())
		if result.State != state || result.Hint != "specific failure" {
			t.Fatalf("explicit %s state was hidden", state)
		}
	}
}
