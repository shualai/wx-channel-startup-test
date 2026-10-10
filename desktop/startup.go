package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"log"
	"mime"
	"net"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"
	"syscall"
	"time"
)

const startupCheckUserAgent = "WxChannelStudio-StartupCheck"

type startupNetworkError struct {
	Address, Resource string
	Attempts          int
	Err               error
}

func (e *startupNetworkError) Error() string {
	return fmt.Sprintf("本机界面无法访问（%s%s，尝试 %d 次）：%s", e.Address, e.Resource, e.Attempts, startupNetworkCause(e.Err))
}

func (e *startupNetworkError) Unwrap() error { return e.Err }

func startupNetworkCause(err error) string {
	// URL errors include the entire request URL. Only retain their underlying
	// socket cause, never an asset's query string or credentials.
	var requestErr *url.Error
	for errors.As(err, &requestErr) {
		err = requestErr.Err
	}
	cause := redactDesktopLog(err.Error())
	cause = strings.ReplaceAll(strings.ReplaceAll(cause, "\r", " "), "\n", " ")
	if len(cause) > 600 {
		cause = cause[:600]
	}
	var code syscall.Errno
	if errors.As(err, &code) {
		cause += fmt.Sprintf("（系统错误 %d）", uint64(code))
	}
	return cause
}

func readStartupResource(ctx context.Context, client *http.Client, origin string, resource desktopUIResource) ([]byte, http.Header, error) {
	var last error
	for attempt := 1; attempt <= 3; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, origin+resource.uri, nil)
		if err != nil {
			return nil, nil, err
		}
		req.Header.Set("User-Agent", startupCheckUserAgent)
		resp, err := client.Do(req)
		if err == nil {
			body, readErr := io.ReadAll(io.LimitReader(resp.Body, (2<<20)+1))
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				return nil, nil, fmt.Errorf("界面资源 %s 返回 HTTP %d，请重新获取完整程序", resource.path, resp.StatusCode)
			}
			if readErr == nil {
				if len(body) == 0 || len(body) > 2<<20 {
					return nil, nil, fmt.Errorf("界面资源 %s 无法完整读取，请重新获取完整程序", resource.path)
				}
				return body, resp.Header, nil
			}
			err = readErr
		}
		last = &startupNetworkError{Address: strings.TrimPrefix(origin, "http://"), Resource: resource.path, Attempts: attempt, Err: err}
		log.Printf("Desktop UI selfcheck transport failure: %v", last)
		if ctx.Err() != nil || attempt == 3 {
			break
		}
		timer := time.NewTimer(time.Duration(attempt) * 150 * time.Millisecond)
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return nil, nil, last
		}
	}
	return nil, nil, last
}

var startupHTMLComments = regexp.MustCompile(`(?s)<!--.*?-->`)
var startupHTMLTags = regexp.MustCompile(`(?is)<(script|link|div|base)\b((?:[^"'<>]|"[^"]*"|'[^']*')*)>`)
var startupHTMLAttributes = regexp.MustCompile(`(?is)([a-z_:][a-z0-9_.:-]*)(?:\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'=<>` + "`" + `]+)))?`)
var startupHTMLTitle = regexp.MustCompile(`(?is)<title\s*>\s*视频号下载工作台\s*</title\s*>`)
var startupHashedAsset = regexp.MustCompile(`^/studio-assets/[^/]+-[A-Za-z0-9_-]+\.(js|css)$`)

type desktopUIResource struct {
	path string
	uri  string
	kind string
}

// Inspect only our generated entry document. References must be root-relative
// files; no external URL, traversal, base URL, or redirect can escape our host.
func desktopUIResources(body []byte) ([]desktopUIResource, error) {
	document := startupHTMLComments.ReplaceAllString(string(body), "")
	if !startupHTMLTitle.MatchString(document) {
		return nil, fmt.Errorf("工作台页面不完整或版本不匹配，请重新安装工作台")
	}
	resources := []desktopUIResource{}
	seen := map[string]bool{}
	vueRoot, moduleScript, stylesheet, bootstrap := false, false, false, false
	for _, tag := range startupHTMLTags.FindAllStringSubmatch(document, -1) {
		if strings.EqualFold(tag[1], "base") {
			return nil, fmt.Errorf("工作台页面不允许改变资源基准地址，请重新构建工作台")
		}
		attributes := map[string]string{}
		for _, attr := range startupHTMLAttributes.FindAllStringSubmatch(tag[2], -1) {
			name := strings.ToLower(attr[1])
			if _, exists := attributes[name]; exists {
				return nil, fmt.Errorf("工作台页面包含重复属性，请重新构建工作台")
			}
			attributes[name] = html.UnescapeString(attr[2] + attr[3] + attr[4])
		}
		tagName := strings.ToLower(tag[1])
		if tagName == "div" && attributes["id"] == "app" && attributes["data-ui"] == "vue3" {
			vueRoot = true
		}
		var reference, kind string
		switch tagName {
		case "script":
			reference = attributes["src"]
			kind = "script"
		case "link":
			for _, relation := range strings.Fields(strings.ToLower(attributes["rel"])) {
				if relation == "stylesheet" || relation == "modulepreload" {
					reference = attributes["href"]
					kind = "script"
					if relation == "stylesheet" {
						kind = "style"
					}
				}
			}
		}
		if reference == "" {
			continue
		}
		u, err := url.Parse(reference)
		if err != nil || u.IsAbs() || u.Host != "" || u.User != nil || u.Opaque != "" || u.Fragment != "" || !strings.HasPrefix(u.Path, "/") || strings.Contains(u.Path, "//") || strings.ContainsAny(u.Path, "\\%\r\n\t") || u.RawPath != "" || path.Clean(u.Path) != u.Path {
			return nil, fmt.Errorf("工作台资源地址必须是安全的本机根路径，请重新构建工作台")
		}
		scriptType := strings.ToLower(strings.TrimSpace(attributes["type"]))
		if u.Path == "/js/window-lifetime.js" && tagName == "script" && (scriptType == "" || scriptType == "text/javascript" || scriptType == "application/javascript") {
			bootstrap = true
		}
		if startupHashedAsset.MatchString(u.Path) {
			moduleScript = moduleScript || tagName == "script" && scriptType == "module" && strings.HasSuffix(u.Path, ".js")
			stylesheet = stylesheet || kind == "style" && strings.HasSuffix(u.Path, ".css")
		}
		if !seen[u.RequestURI()] {
			resources = append(resources, desktopUIResource{path: u.Path, uri: u.RequestURI(), kind: kind})
			seen[u.RequestURI()] = true
		}
	}
	if !bootstrap || !stylesheet || !vueRoot || !moduleScript {
		return nil, fmt.Errorf("工作台页面不完整或版本不匹配，请重新安装工作台")
	}
	return resources, nil
}

// Verify the server on our own listener before opening the application window.
// This client never inherits the user's system or environment proxy settings.
func checkDesktopUI(ctx context.Context, origin string) error {
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || u.Port() == "" || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
		return fmt.Errorf("界面自检只能访问当前本机监听地址")
	}
	dialer := &net.Dialer{Timeout: 1500 * time.Millisecond}
	transport := &http.Transport{Proxy: nil, DialContext: func(ctx context.Context, _ string, address string) (net.Conn, error) {
		return dialer.DialContext(ctx, "tcp4", address)
	}}
	defer transport.CloseIdleConnections()
	client := &http.Client{
		Transport: transport,
		Timeout:   2500 * time.Millisecond,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resources := []desktopUIResource{{path: "/studio", uri: "/studio", kind: "html"}}
	for index := 0; index < len(resources); index++ {
		resource := resources[index]
		body, headers, err := readStartupResource(ctx, client, origin, resource)
		if err != nil {
			return err
		}
		mediaType, _, typeErr := mime.ParseMediaType(headers.Get("Content-Type"))
		if typeErr != nil || resource.kind == "html" && mediaType != "text/html" || resource.kind == "style" && mediaType != "text/css" || resource.kind == "script" && mediaType != "text/javascript" && mediaType != "application/javascript" {
			return fmt.Errorf("界面资源 %s 返回了不正确的内容类型，请重新构建工作台", resource.path)
		}
		if resource.path == "/studio" {
			assets, err := desktopUIResources(body)
			if err != nil {
				return err
			}
			resources = append(resources, assets...)
		}
	}
	return nil
}

// Log enough to diagnose a browser-only 404 without recording credentials,
// query strings, cookies, request bodies, or response bodies.
func logUIRequests(next http.Handler, logger *log.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		observed := &uiResponseWriter{ResponseWriter: w}
		next.ServeHTTP(observed, r)
		status := observed.status
		if status == 0 {
			status = http.StatusOK
		}
		if status < 200 || status >= 300 || r.URL.Path == "/" || r.URL.Path == "/studio" || r.URL.Path == "/studio.html" {
			source := "browser"
			if r.UserAgent() == startupCheckUserAgent {
				source = "selfcheck"
			}
			logger.Printf("Desktop HTTP source=%s method=%q path=%q status=%d host=%q", source, r.Method, r.URL.Path, status, r.Host)
		}
	})
}

type uiResponseWriter struct {
	http.ResponseWriter
	status int
}

func (w *uiResponseWriter) WriteHeader(status int) {
	if w.status == 0 && (status >= 200 || status == http.StatusSwitchingProtocols) {
		w.status = status
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *uiResponseWriter) Write(body []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(body)
}

func (w *uiResponseWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *uiResponseWriter) Flush() {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	_ = http.NewResponseController(w.ResponseWriter).Flush()
}

func (w *uiResponseWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return http.NewResponseController(w.ResponseWriter).Hijack()
}
