package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

func serveDesktopForStartupTest(t *testing.T, webRoot string) (*desktop, *httptest.Server) {
	t.Helper()
	server := httptest.NewUnstartedServer(nil)
	dataRoot := t.TempDir()
	d, err := newDesktop(filepath.Join(dataRoot, "missing-backend.exe"), webRoot, dataRoot, 2025, "http://"+server.Listener.Addr().String())
	if err != nil {
		server.Close()
		t.Fatal(err)
	}
	server.Config.Handler = d
	server.Start()
	t.Cleanup(server.Close)
	t.Cleanup(d.close)
	return d, server
}

func TestStartupCheckActualUIIgnoresProxyAndDoesNotStartBackend(t *testing.T) {
	for _, name := range []string{"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "http_proxy", "https_proxy", "all_proxy"} {
		t.Setenv(name, "http://127.0.0.1:1")
	}
	t.Setenv("NO_PROXY", "")
	t.Setenv("no_proxy", "")
	webRoot, err := filepath.Abs("../frontend/dist")
	if err != nil {
		t.Fatal(err)
	}
	if !hasDesktopFile(filepath.Join(webRoot, "studio.html")) {
		t.Skip("build the Vue frontend with npm run build before checking the generated UI")
	}
	d, server := serveDesktopForStartupTest(t, webRoot)
	if err := checkDesktopUI(context.Background(), server.URL); err != nil {
		t.Fatal(err)
	}
	if d.child != nil || d.starting {
		t.Fatal("startup self-check started the backend")
	}
	if _, err := os.Stat(d.workDir); !os.IsNotExist(err) {
		t.Fatal("startup self-check created the backend work directory")
	}
}

func copyStartupFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	fixtures := map[string]string{
		"studio.html":                     vueStartupHTML,
		"studio-assets/studio-D4e5f6.css": "body { color: black; }",
		"js/window-lifetime.js":           "/* independent bootstrap */",
		"studio-assets/vendor-Q4w5e6.js":  "/* Vue runtime */",
		"studio-assets/studio-A1b2c3.js":  "/* Vue application */",
	}
	for name, body := range fixtures {
		dest := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(dest), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dest, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

const vueStartupHTML = `<!doctype html><html><head><title>视频号下载工作台</title><script src="/js/window-lifetime.js"></script><script type="module" crossorigin src="/studio-assets/studio-A1b2c3.js"></script><link rel="modulepreload" crossorigin href="/studio-assets/vendor-Q4w5e6.js"><link rel="stylesheet" crossorigin href="/studio-assets/studio-D4e5f6.css"></head><body><div id="app" data-ui="vue3"></div></body></html>`

func serveVueStartupFixture(t *testing.T, document string, missing string) (*httptest.Server, *[]string) {
	t.Helper()
	requested := []string{}
	resources := map[string]string{
		"/studio":                          document,
		"/js/window-lifetime.js":           "/* independent bootstrap */",
		"/studio-assets/studio-A1b2c3.js":  "/* Vue application */",
		"/studio-assets/vendor-Q4w5e6.js":  "/* Vue runtime */",
		"/studio-assets/studio-D4e5f6.css": "body { color: black; }",
	}
	delete(resources, missing)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requested = append(requested, r.URL.Path)
		if body, ok := resources[r.URL.Path]; ok {
			switch {
			case r.URL.Path == "/studio":
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
			case strings.HasSuffix(r.URL.Path, ".css"):
				w.Header().Set("Content-Type", "text/css; charset=utf-8")
			default:
				w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
			}
			_, _ = w.Write([]byte(body))
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(server.Close)
	return server, &requested
}

func TestStartupCheckVueHashedAssets(t *testing.T) {
	server, requested := serveVueStartupFixture(t, vueStartupHTML, "")
	if err := checkDesktopUI(context.Background(), server.URL); err != nil {
		t.Fatal(err)
	}
	expected := []string{"/studio", "/js/window-lifetime.js", "/studio-assets/studio-A1b2c3.js", "/studio-assets/vendor-Q4w5e6.js", "/studio-assets/studio-D4e5f6.css"}
	if !reflect.DeepEqual(*requested, expected) {
		t.Fatalf("should request the Vue entry's actual hash assets: %v", *requested)
	}
	_, packaged := serveDesktopForStartupTest(t, copyStartupFixture(t))
	if err := checkDesktopUI(context.Background(), packaged.URL); err != nil {
		t.Fatalf("packaged Vue entry and assets must pass startup: %v", err)
	}
}

func TestStartupCheckVueRejectsMissingHashedBundle(t *testing.T) {
	for _, missing := range []string{"/studio-assets/studio-A1b2c3.js", "/studio-assets/vendor-Q4w5e6.js", "/studio-assets/studio-D4e5f6.css", "/js/window-lifetime.js"} {
		t.Run(missing, func(t *testing.T) {
			server, _ := serveVueStartupFixture(t, vueStartupHTML, missing)
			if err := checkDesktopUI(context.Background(), server.URL); err == nil || !strings.Contains(err.Error(), "HTTP 404") || !strings.Contains(err.Error(), missing) {
				t.Fatalf("missing Vue asset should explain startup failure: %v", err)
			}
		})
	}
}

func TestStartupCheckRejectsUnsafeAssetURLsBeforeFetching(t *testing.T) {
	for _, source := range []string{"https://example.com/studio.js?token=secret", "//127.0.0.1:1/studio.js", "http://127.0.0.1:1/studio.js", "./studio.js", "/../studio.js", "/studio-assets/%2e%2e/studio.js", "/studio-assets/..%2f/studio.js", `/studio-assets\studio.js`, "javascript:alert(1)", "https&#58;//example.com/studio.js"} {
		t.Run(source, func(t *testing.T) {
			document := strings.Replace(vueStartupHTML, "/studio-assets/studio-A1b2c3.js", source, 1)
			server, requested := serveVueStartupFixture(t, document, "")
			err := checkDesktopUI(context.Background(), server.URL)
			if err == nil || !strings.Contains(err.Error(), "安全的本机根路径") || strings.Contains(err.Error(), "secret") {
				t.Fatalf("unsafe URL must be rejected without logging secrets: %v", err)
			}
			if len(*requested) != 1 {
				t.Fatalf("unsafe HTML must stop asset fetching: %v", *requested)
			}
		})
	}
}

func TestStartupCheckVueRequiresRootAndIndependentBootstrap(t *testing.T) {
	for name, document := range map[string]string{
		"missing root":           strings.Replace(vueStartupHTML, `data-ui="vue3"`, "", 1),
		"wrong mount element":    strings.Replace(vueStartupHTML, `<div id="app" data-ui="vue3"></div>`, `<button id="app" data-ui="vue3"></button>`, 1),
		"missing module":         strings.Replace(vueStartupHTML, `type="module"`, "", 1),
		"unbuilt module":         strings.Replace(vueStartupHTML, `/studio-assets/studio-A1b2c3.js`, `/src/main.js`, 1),
		"unhashed stylesheet":    strings.Replace(vueStartupHTML, `/studio-assets/studio-D4e5f6.css`, `/studio-assets/studio.css`, 1),
		"dependent bootstrap":    strings.Replace(vueStartupHTML, `<script src="/js/window-lifetime.js">`, `<script type="module" src="/js/window-lifetime.js">`, 1),
		"nonexecuting bootstrap": strings.Replace(vueStartupHTML, `<script src="/js/window-lifetime.js">`, `<script type="application/json" src="/js/window-lifetime.js">`, 1),
		"commented root":         strings.Replace(vueStartupHTML, `<div id="app" data-ui="vue3"></div>`, `<!-- <div id="app" data-ui="vue3"></div> -->`, 1),
		"duplicate attribute":    strings.Replace(vueStartupHTML, `data-ui="vue3"`, `data-ui="vue3" data-ui="vue3"`, 1),
		"foreign base":           strings.Replace(vueStartupHTML, "<head>", `<head><base href="https://example.com/">`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			server, _ := serveVueStartupFixture(t, document, "")
			if err := checkDesktopUI(context.Background(), server.URL); err == nil {
				t.Fatal("invalid Vue entry should stop startup")
			}
		})
	}
}

func TestStartupCheckRejectsMissingResourcesAndWrongPage(t *testing.T) {
	for _, name := range []string{"studio.html", "studio-assets/studio-D4e5f6.css", "js/window-lifetime.js", "studio-assets/vendor-Q4w5e6.js", "studio-assets/studio-A1b2c3.js"} {
		t.Run(name, func(t *testing.T) {
			root := copyStartupFixture(t)
			if err := os.Remove(filepath.Join(root, filepath.FromSlash(name))); err != nil {
				t.Fatal(err)
			}
			_, server := serveDesktopForStartupTest(t, root)
			if err := checkDesktopUI(context.Background(), server.URL); err == nil || !strings.Contains(err.Error(), "HTTP 404") {
				t.Fatalf("missing resource should stop startup with an explicit error: %v", err)
			}
		})
	}
	t.Run("wrong page with success status", func(t *testing.T) {
		root := copyStartupFixture(t)
		if err := os.WriteFile(filepath.Join(root, "studio.html"), []byte("<!doctype html><title>404</title>"), 0600); err != nil {
			t.Fatal(err)
		}
		_, server := serveDesktopForStartupTest(t, root)
		if err := checkDesktopUI(context.Background(), server.URL); err == nil || !strings.Contains(err.Error(), "版本不匹配") {
			t.Fatalf("wrong HTML should stop startup: %v", err)
		}
	})
}

func TestStartupCheckRejectsInvalidResourceResponses(t *testing.T) {
	oversized := strings.Repeat("x", (2<<20)+1)
	for _, test := range []struct {
		name, target, contentType, body, want string
	}{
		{"entry plain text", "/studio", "text/plain", vueStartupHTML, "内容类型"},
		{"entry invalid HTML type", "/studio", "text/html-invalid", vueStartupHTML, "内容类型"},
		{"module HTML fallback", "/studio-assets/studio-A1b2c3.js", "text/html", "<!doctype html><title>Not found</title>", "内容类型"},
		{"stylesheet plain text", "/studio-assets/studio-D4e5f6.css", "text/plain", "body{}", "内容类型"},
		{"bootstrap JSON", "/js/window-lifetime.js", "application/json", "{}", "内容类型"},
		{"empty entry", "/studio", "text/html", "", "无法完整读取"},
		{"empty module", "/studio-assets/studio-A1b2c3.js", "text/javascript", "", "无法完整读取"},
		{"oversized entry", "/studio", "text/html", oversized, "无法完整读取"},
		{"oversized module", "/studio-assets/studio-A1b2c3.js", "text/javascript", oversized, "无法完整读取"},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == test.target {
					w.Header().Set("Content-Type", test.contentType)
					_, _ = w.Write([]byte(test.body))
					return
				}
				if r.URL.Path == "/studio" {
					w.Header().Set("Content-Type", "text/html")
					_, _ = w.Write([]byte(vueStartupHTML))
					return
				}
				if strings.HasSuffix(r.URL.Path, ".css") {
					w.Header().Set("Content-Type", "text/css")
				} else {
					w.Header().Set("Content-Type", "application/javascript")
				}
				_, _ = w.Write([]byte("/* asset */"))
			}))
			defer server.Close()
			if err := checkDesktopUI(context.Background(), server.URL); err == nil || !strings.Contains(err.Error(), test.want) || !strings.Contains(err.Error(), test.target) {
				t.Fatalf("invalid resource response should identify the failed resource: %v", err)
			}
		})
	}
}

func TestStartupCheckVueAssetRedirectIsNotFollowed(t *testing.T) {
	requested := []string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requested = append(requested, r.URL.Path)
		switch r.URL.Path {
		case "/studio":
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(vueStartupHTML))
		case "/js/window-lifetime.js":
			w.Header().Set("Content-Type", "text/javascript")
			_, _ = w.Write([]byte("/* independent bootstrap */"))
		default:
			http.Redirect(w, r, "/unexpected", http.StatusFound)
		}
	}))
	defer server.Close()
	if err := checkDesktopUI(context.Background(), server.URL); err == nil || !strings.Contains(err.Error(), "HTTP 302") || !strings.Contains(err.Error(), "/studio-assets/studio-A1b2c3.js") {
		t.Fatalf("redirected Vue module must stop startup: %v", err)
	}
	if !reflect.DeepEqual(requested, []string{"/studio", "/js/window-lifetime.js", "/studio-assets/studio-A1b2c3.js"}) {
		t.Fatalf("startup check followed an asset redirect: %v", requested)
	}
}

func TestStartupCheckNeverFollowsRedirects(t *testing.T) {
	followed := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.UserAgent() != startupCheckUserAgent {
			t.Errorf("startup request has no diagnostic identifier")
		}
		if r.URL.Path != "/studio" {
			followed = true
		}
		http.Redirect(w, r, "/unexpected", http.StatusFound)
	}))
	defer server.Close()
	if err := checkDesktopUI(context.Background(), server.URL); err == nil || !strings.Contains(err.Error(), "HTTP 302") {
		t.Fatalf("redirect should fail startup: %v", err)
	}
	if followed {
		t.Fatal("startup check followed a redirect")
	}
	if err := checkDesktopUI(context.Background(), "https://example.com"); err == nil {
		t.Fatal("startup check accepted a remote origin")
	}
}

func TestStartupRequestLogDoesNotIncludeCredentials(t *testing.T) {
	var output bytes.Buffer
	handler := logUIRequests(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/missing" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte("page"))
	}), log.New(&output, "", 0))
	for _, path := range []string{"/studio", "/missing", "/studio-assets/studio-A1b2c3.js"} {
		r := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:34567"+path+"?token=secret-query", nil)
		r.Header.Set("Cookie", "secret-cookie")
		r.Header.Set("X-Desktop-Token", "secret-token")
		r.Header.Set("User-Agent", "secret-browser-agent")
		if path == "/studio" {
			r.Header.Set("User-Agent", startupCheckUserAgent)
		}
		handler.ServeHTTP(httptest.NewRecorder(), r)
	}
	text := output.String()
	if strings.Contains(text, "secret") || strings.Contains(text, "?") || strings.Contains(text, "/studio-assets/studio-A1b2c3.js") {
		t.Fatalf("log contains sensitive data or successful asset noise: %s", text)
	}
	for _, expected := range []string{"source=selfcheck", "source=browser", `path="/studio"`, `path="/missing"`, "status=200", "status=404", `host="127.0.0.1:34567"`} {
		if !strings.Contains(text, expected) {
			t.Fatalf("diagnostic log missing %s: %s", expected, text)
		}
	}
}

func TestStartupCheckRecoversAfterFirstSocketIsClosed(t *testing.T) {
	root := copyStartupFixture(t)
	var attempts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/studio" {
			if attempts.Add(1) == 1 {
				conn, _, err := w.(http.Hijacker).Hijack()
				if err != nil {
					t.Error(err)
					return
				}
				_ = conn.Close()
				return
			}
			http.ServeFile(w, r, filepath.Join(root, "studio.html"))
			return
		}
		http.FileServer(http.Dir(root)).ServeHTTP(w, r)
	}))
	defer server.Close()
	if err := checkDesktopUI(context.Background(), server.URL); err != nil {
		t.Fatal(err)
	}
	if attempts.Load() != 2 {
		t.Fatalf("expected a fresh connection after initial EOF, got %d", attempts.Load())
	}
}

type startupRoundTripFunc func(*http.Request) (*http.Response, error)

func (f startupRoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestStartupTransportFailureRetainsSystemCauseWithoutSecretURL(t *testing.T) {
	socketErr := &net.OpError{Op: "dial", Net: "tcp4", Err: os.NewSyscallError("connectex", syscall.Errno(10061))}
	client := &http.Client{Transport: startupRoundTripFunc(func(*http.Request) (*http.Response, error) { return nil, socketErr })}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	_, _, err := readStartupResource(ctx, client, "http://127.0.0.1:60727", desktopUIResource{path: "/studio", uri: "/studio?token=secret-query", kind: "html"})
	var networkErr *startupNetworkError
	if !errors.As(err, &networkErr) || !errors.Is(err, syscall.Errno(10061)) {
		t.Fatalf("socket error discarded: %v", err)
	}
	if !strings.Contains(err.Error(), "10061") || strings.Contains(err.Error(), "secret-query") {
		t.Fatalf("unsafe or incomplete error: %v", err)
	}
	cause := startupNetworkCause(&url.Error{Op: "Get", URL: "http://127.0.0.1/studio?secret=hidden", Err: io.EOF})
	if cause != "EOF" {
		t.Fatalf("URL was retained: %s", cause)
	}
}
