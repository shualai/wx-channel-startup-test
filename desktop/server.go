package main

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

type desktop struct {
	operations                                           sync.RWMutex
	mu                                                   sync.Mutex
	backendPath, webRoot, dataDir, workDir, downloadsDir string
	origin, host, token, backendToken                    string
	port                                                 int
	child                                                *managedProcess
	starting                                             bool
	closed                                               bool
	generation                                           uint64
	lastError, lastProxyError, runtimeConfig             string
	lastPageReady                                        time.Time
	statusFailureSince                                   time.Time
	lastDiagnostic                                       string
	clientErrorWindow                                    time.Time
	clientErrorCount                                     int
	client                                               *http.Client
	proxy                                                *httputil.ReverseProxy
	chooseFolder                                         func(string) (string, bool, error)
	windows                                              *windowLifetime
	autoConnect                                          *autoConnectOnce
	remoteLogs                                           *remoteLogUploader
	nativeUI                                             bool
}

type backendStatus struct {
	Running   bool   `json:"running"`
	Owned     bool   `json:"owned"`
	Ready     bool   `json:"ready"`
	APIReady  bool   `json:"apiReady"`
	Starting  bool   `json:"starting"`
	Available bool   `json:"available"`
	Error     string `json:"error,omitempty"`
	Hint      string `json:"hint,omitempty"`
}
type channelsStatus struct {
	Ready         bool `json:"ready"`
	Clients       int  `json:"clients"`
	ReadyClients  int  `json:"readyClients"`
	WeChatRunning bool `json:"wechatRunning"`
}
type desktopStatus struct {
	autoConnectStatus
	State            string          `json:"state"`
	Hint             string          `json:"hint"`
	Backend          backendStatus   `json:"backend"`
	Channels         channelsStatus  `json:"channels"`
	DownloadsDir     string          `json:"downloadsDir"`
	NeedsConnect     bool            `json:"needsConnect"`
	Runtime          json.RawMessage `json:"runtime,omitempty"`
	LastProxyError   string          `json:"lastProxyError,omitempty"`
	DiagnosticCode   string          `json:"diagnosticCode,omitempty"`
	DiagnosticDetail string          `json:"diagnosticDetail,omitempty"`
}

func randomToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func newDesktop(backendPath, webRoot, dataDir string, port int, origin string) (*desktop, error) {
	u, err := url.Parse(origin)
	if err != nil {
		return nil, err
	}
	token, err := randomToken()
	if err != nil {
		return nil, err
	}
	backendPath, err = filepath.Abs(backendPath)
	if err != nil {
		return nil, err
	}
	webRoot, err = filepath.Abs(webRoot)
	if err != nil {
		return nil, err
	}
	dataDir, err = filepath.Abs(dataDir)
	if err != nil {
		return nil, err
	}
	settings, err := loadDesktopSettings(dataDir)
	if err != nil {
		return nil, err
	}
	backendToken, err := loadBackendToken(dataDir)
	if err != nil {
		return nil, err
	}
	d := &desktop{backendPath: backendPath, webRoot: webRoot, dataDir: dataDir, workDir: filepath.Join(dataDir, "backend"), downloadsDir: settings.DownloadsDir, port: port, origin: origin, host: u.Host, token: token, backendToken: backendToken, chooseFolder: chooseDownloadFolder}
	// Explicitly bypass HTTP_PROXY/HTTPS_PROXY: local control never goes via VPN proxies.
	transport := &http.Transport{Proxy: nil, DialContext: (&net.Dialer{Timeout: 2 * time.Second}).DialContext, ResponseHeaderTimeout: 3 * time.Minute}
	d.client = &http.Client{Transport: transport, Timeout: 2 * time.Second}
	target, _ := url.Parse("http://127.0.0.1:" + strconv.Itoa(port))
	d.proxy = &httputil.ReverseProxy{
		Transport: transport,
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(target)
			r.Out.Host = target.Host
			r.Out.Header.Del("X-Desktop-Token")
			r.Out.Header.Del("Cookie")
			r.Out.Header.Del("Authorization")
			r.Out.Header.Set("X-Local-Auth", d.backendToken)
			r.Out.Header.Set("Origin", target.String())
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			log.Printf("[BACKEND_REQUEST_FAILED] method=%s path=%s error=%s", r.Method, r.URL.Path, redactDesktopLog(startupNetworkCause(err), d.token, d.backendToken))
			d.mu.Lock()
			d.lastProxyError = "本地服务暂时不可用，请检查连接状态。"
			d.mu.Unlock()
			writeError(w, http.StatusServiceUnavailable, "本地服务暂时不可用，请检查连接状态。")
		},
		ModifyResponse: func(r *http.Response) error {
			r.Header.Del("Access-Control-Allow-Origin")
			r.Header.Del("Access-Control-Allow-Credentials")
			r.Header.Del("Set-Cookie")
			if r.StatusCode == http.StatusServiceUnavailable {
				d.mu.Lock()
				d.lastProxyError = "微信页面尚未就绪，请打开视频号并稍后重试。"
				d.mu.Unlock()
			}
			return nil
		},
	}
	return d, nil
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
func writeError(w http.ResponseWriter, code int, message string) {
	writeJSON(w, code, map[string]any{"ok": false, "code": code, "error": message, "message": message})
}

func (d *desktop) sameOrigin(r *http.Request) bool {
	if r.Host != d.host {
		return false
	}
	if origin := r.Header.Get("Origin"); origin != "" && origin != d.origin {
		return false
	}
	if site := r.Header.Get("Sec-Fetch-Site"); site == "cross-site" || site == "same-site" {
		return false
	}
	return true
}
func (d *desktop) hasToken(r *http.Request, allowCookie bool) bool {
	token := r.Header.Get("X-Desktop-Token")
	if token == "" && allowCookie {
		if c, err := r.Cookie(d.sessionCookieName()); err == nil {
			token = c.Value
		}
	}
	return subtle.ConstantTimeCompare([]byte(token), []byte(d.token)) == 1
}

func (d *desktop) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	if !d.sameOrigin(r) {
		writeError(w, 403, "只接受本机应用窗口请求。")
		return
	}
	path := r.URL.Path
	if path == "/desktop/window" {
		d.handleWindow(w, r)
		return
	}
	if path == "/desktop/session" && r.Method == http.MethodGet {
		http.SetCookie(w, &http.Cookie{Name: d.sessionCookieName(), Value: d.token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
		auto := d.autoConnect.status()
		writeJSON(w, 200, map[string]any{"token": d.token, "origin": d.origin, "windowSocket": !d.nativeUI,
			"autoConnectEnabled": auto.AutoConnectEnabled, "autoConnectPending": auto.AutoConnectPending, "autoConnectAttempted": auto.AutoConnectAttempted})
		return
	}
	if path == "/desktop/status" && r.Method == http.MethodGet {
		writeJSON(w, 200, d.status())
		return
	}
	if path == "/desktop/settings" && r.Method == http.MethodGet {
		if !d.hasToken(r, true) {
			writeError(w, 403, "会话已失效，请重新打开应用。")
			return
		}
		writeJSON(w, 200, d.settings())
		return
	}
	if path == "/desktop/logs" && r.Method == http.MethodGet {
		if !d.hasToken(r, true) {
			writeError(w, 403, "会话已失效，请重新打开应用。")
			return
		}
		d.handleLogs(w, r)
		return
	}
	if strings.HasPrefix(path, "/desktop/") {
		if r.Method != http.MethodPost {
			writeError(w, 405, "请使用 POST 请求。")
			return
		}
		if !d.hasToken(r, false) {
			writeError(w, 403, "会话已失效，请重新打开应用。")
			return
		}
		switch path {
		case "/desktop/diagnostics":
			d.handleRemoteLogSettings(w, r)
		case "/desktop/client-error":
			d.handleClientError(w, r)
		case "/desktop/open-logs":
			d.handleOpenLogs(w, r)
		case "/desktop/settings":
			d.handleSaveSettings(w, r)
		case "/desktop/choose-downloads":
			path, cancelled, err := d.chooseFolder(d.settings().DownloadsDir)
			if err != nil {
				writeError(w, 500, err.Error())
				return
			}
			writeJSON(w, 200, map[string]any{"path": path, "cancelled": cancelled})
		case "/desktop/connect":
			d.autoConnect.cancel()
			if err := d.connect(); err != nil {
				writeError(w, 409, err.Error())
				return
			}
			writeJSON(w, http.StatusAccepted, d.status())
		case "/desktop/disconnect":
			if err := d.disconnect(); err != nil {
				writeError(w, 500, err.Error())
				return
			}
			writeJSON(w, 200, d.status())
		case "/desktop/open-downloads":
			downloadsDir := d.settings().DownloadsDir
			if err := os.MkdirAll(downloadsDir, 0700); err != nil {
				writeError(w, 500, err.Error())
				return
			}
			if err := openLocalTarget(downloadsDir); err != nil {
				writeError(w, 500, err.Error())
				return
			}
			writeJSON(w, 200, map[string]any{"ok": true, "path": downloadsDir})
		case "/desktop/open-wechat":
			writeJSON(w, 200, map[string]any{"ok": true, "hint": "请在微信中手动打开视频号，工作台会自动检测连接。"})
		case "/desktop/refresh-wechat":
			d.mu.Lock()
			owned := d.child != nil && d.child.running()
			d.mu.Unlock()
			if !owned {
				writeError(w, 503, "请先连接本地服务。")
				return
			}
			forward := r.Clone(r.Context())
			forward.URL = &url.URL{Path: "/api/channels/page/refresh"}
			d.proxy.ServeHTTP(w, forward)
		default:
			http.NotFound(w, r)
		}
		return
	}
	if strings.HasPrefix(path, "/api/") || strings.HasPrefix(path, "/__wx_channels_api/") {
		read := r.Method == http.MethodGet || r.Method == http.MethodHead
		if !d.hasToken(r, read) {
			writeError(w, 403, "会话已失效，请重新打开应用。")
			return
		}
		if !read && (path == "/api/settings" || path == "/api/v1/settings") {
			writeError(w, 403, "桌面版运行配置由启动器管理。")
			return
		}
		// Do not let a download submission race the idle check and service stop
		// when applying a new destination. Read-only progress polling stays live.
		if !read {
			d.operations.RLock()
			defer d.operations.RUnlock()
		}
		d.mu.Lock()
		owned := d.child != nil && d.child.running()
		d.mu.Unlock()
		if !owned {
			writeError(w, 503, "请先连接本地服务。")
			return
		}
		d.proxy.ServeHTTP(w, r)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeError(w, 405, "method not allowed")
		return
	}
	if path == "/" || path == "/studio" || path == "/studio.html" {
		http.ServeFile(w, r, filepath.Join(d.webRoot, "studio.html"))
		return
	}
	// Serve only the packaged public web root, never the executable/data directories.
	http.FileServer(http.Dir(d.webRoot)).ServeHTTP(w, r)
}

func (d *desktop) status() (result desktopStatus) {
	defer func() {
		d.trackPageConnection(&result, time.Now())
		d.recordStatusDiagnostic(&result)
	}()
	auto := d.autoConnect.status()
	d.mu.Lock()
	result = desktopStatus{autoConnectStatus: auto, State: "idle", Hint: "点击连接，启动本地服务。", DownloadsDir: d.downloadsDir, NeedsConnect: true, LastProxyError: d.lastProxyError}
	result.Backend.Starting = d.starting
	result.Backend.Running = d.child != nil && d.child.running()
	result.Backend.Owned = result.Backend.Running
	result.Backend.Error = d.lastError
	d.mu.Unlock()
	if fi, err := os.Stat(d.backendPath); err == nil && !fi.IsDir() {
		result.Backend.Available = true
	}
	if !result.Backend.Available {
		result.State = "backend_missing"
		result.Hint = "缺少 wx_channel.exe，请完整解压桌面应用。"
		result.Backend.Error = result.Hint
		return result
	}
	if result.Backend.Starting {
		result.State = "starting"
		result.Hint = "正在启动服务；如出现系统权限提示，请确认。"
		result.NeedsConnect = false
		return result
	}
	if !result.Backend.Running {
		if result.Backend.Error != "" {
			result.State = "error"
			result.Hint = result.Backend.Error
		} else if result.AutoConnectPending {
			result.State = "starting"
			result.Hint = "正在启动本地服务；如出现系统权限提示，请确认。"
			result.NeedsConnect = false
		}
		return result
	}
	result.NeedsConnect = false
	result.State = "starting"
	result.Hint = "本地服务启动中，正在准备连接。"
	req, _ := http.NewRequest(http.MethodGet, "http://127.0.0.1:"+strconv.Itoa(d.port+1)+"/api/status", nil)
	req.Header.Set("X-Local-Auth", d.backendToken)
	resp, err := d.client.Do(req)
	if err != nil {
		d.statusProbeFailed(&result, "STATUS_UNREACHABLE", startupNetworkCause(err))
		result.Backend.Hint = result.Hint
		return result
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		d.statusProbeFailed(&result, "STATUS_HTTP_ERROR", fmt.Sprintf("HTTP %d", resp.StatusCode))
		return result
	}
	var envelope struct {
		Code int `json:"code"`
		Data struct {
			Clients  int `json:"clients"`
			Statuses []struct {
				Key          string `json:"key"`
				Available    bool   `json:"available"`
				ReadyClients int    `json:"ready_clients"`
			} `json:"statuses"`
			Runtime json.RawMessage `json:"runtime"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&envelope); err != nil {
		d.statusProbeFailed(&result, "STATUS_INVALID_RESPONSE", err.Error())
		return result
	}
	if envelope.Code != 0 {
		d.statusProbeFailed(&result, "STATUS_API_ERROR", fmt.Sprintf("API code=%d", envelope.Code))
		return result
	}
	d.mu.Lock()
	d.statusFailureSince = time.Time{}
	d.mu.Unlock()
	result.Backend.Ready = true
	result.Backend.APIReady = true
	result.Channels.Clients = envelope.Data.Clients
	for _, s := range envelope.Data.Statuses {
		if s.Key == "wxchannels:page" {
			result.Channels.Ready = s.Available && s.ReadyClients > 0
			result.Channels.ReadyClients = s.ReadyClients
		}
	}
	result.Runtime = envelope.Data.Runtime
	var runtime struct {
		Lifecycle struct {
			State         string `json:"state"`
			WeChatRunning bool   `json:"wechat_running"`
			LastError     string `json:"last_error"`
		} `json:"lifecycle"`
		Injection struct {
			Checked   bool   `json:"checked"`
			Started   bool   `json:"started"`
			LastError string `json:"last_error"`
		} `json:"injection"`
	}
	_ = json.Unmarshal(envelope.Data.Runtime, &runtime)
	result.Channels.WeChatRunning = runtime.Lifecycle.WeChatRunning
	result.State = "page_preparing"
	result.Hint = "请在微信中手动打开视频号，工作台会自动检测连接。"
	if runtime.Lifecycle.State == "waiting_for_wechat" {
		result.State = "waiting_wechat"
		result.Hint = "请先启动并登录电脑版微信，再打开视频号。"
	}
	if runtime.Lifecycle.State == "manual_required" {
		result.State = "needs_attention"
		if result.Channels.WeChatRunning {
			result.Hint = "微信已运行，但视频号页面尚未与下载服务连接。请刷新已打开的视频号页面，或重新打开连接页面；连接成功后会自动继续。"
		} else {
			result.Hint = "视频号页面尚未与下载服务连接。请先登录微信并打开视频号；连接成功后会自动继续。"
		}
	}
	if runtime.Lifecycle.LastError != "" {
		result.DiagnosticCode, result.Hint = lifecycleFailureHint(runtime.Lifecycle.LastError)
		result.DiagnosticDetail = runtime.Lifecycle.LastError
		result.State = "needs_attention"
	}
	if runtime.Injection.Checked && !runtime.Injection.Started {
		result.State = "error"
		result.Hint = "微信连接引擎启动失败，请停止服务后重新连接并允许管理员权限。"
		result.Backend.Error = runtime.Injection.LastError
		result.DiagnosticCode = "CONNECTION_ENGINE_FAILED"
		result.DiagnosticDetail = runtime.Injection.LastError
	}
	if result.Channels.Ready {
		result.State = "ready"
		result.Hint = "微信视频号已连接，可以搜索和下载。"
		result.LastProxyError = ""
		result.DiagnosticCode, result.DiagnosticDetail = "", ""
	}
	result.Backend.Hint = result.Hint
	return result
}

const pageReconnectGrace = 30 * time.Second

// A transient lost page must not look like first-time setup, but it must never
// report ready until the backend confirms a fresh, usable page connection.
func (d *desktop) trackPageConnection(result *desktopStatus, now time.Time) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if result.Channels.Ready {
		d.lastPageReady = now
		return
	}
	if d.lastPageReady.IsZero() || !result.Backend.Running || result.Backend.Starting {
		return
	}
	switch result.State {
	case "page_preparing", "needs_attention", "starting":
		if now.Sub(d.lastPageReady) <= pageReconnectGrace {
			result.State = "reconnecting"
			result.Hint = "视频号连接暂时中断，正在自动重连；已显示的结果会保留。"
		} else {
			result.State = "needs_attention"
			result.Hint = "视频号连接持续中断。请确认微信仍已登录，必要时刷新已打开的视频号页面；恢复后会自动继续。"
		}
		result.Backend.Hint = result.Hint
	}
}

func portFree(port int) bool {
	ln, err := net.Listen("tcp4", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		return false
	}
	ln.Close()
	return true
}

func (d *desktop) connect() (err error) {
	d.operations.Lock()
	defer d.operations.Unlock()
	d.mu.Lock()
	defer d.mu.Unlock()
	defer func() {
		if err != nil && !d.closed {
			d.lastError = err.Error()
			log.Printf("[BACKEND_START_FAILED] error=%s", redactDesktopLog(err.Error(), d.token, d.backendToken))
		}
	}()
	if d.closed {
		return fmt.Errorf("工作台正在关闭，请重新打开应用")
	}
	if d.starting || (d.child != nil && d.child.running()) {
		return nil
	}
	if fi, err := os.Stat(d.backendPath); err != nil || fi.IsDir() {
		return fmt.Errorf("缺少 wx_channel.exe，请完整解压应用")
	}
	if !portFree(d.port) || !portFree(d.port+1) {
		d.lastError = fmt.Sprintf("端口 %d 或 %d 已被其他程序使用。请先关闭已有 wx_channel；应用不会接管或终止其他进程。", d.port, d.port+1)
		return fmt.Errorf("%s", d.lastError)
	}
	if err := os.MkdirAll(d.workDir, 0700); err != nil {
		return err
	}
	if err := os.MkdirAll(d.downloadsDir, 0700); err != nil {
		return err
	}
	configFile, err := os.CreateTemp(d.workDir, "studio-runtime-*.yaml")
	if err != nil {
		return err
	}
	configPath := configFile.Name()
	content := fmt.Sprintf("# Generated only for this desktop session. Existing user configs are untouched.\nport: %d\ncloud_enabled: false\nradar_enabled: false\nauto_open_channels: false\nsecret_token: %s\ndownload_dir: %s\nstate_dir: %s\nallowed_origins:\n  - %s\n  - %s\n  - %s\n  - \"https://channels.weixin.qq.com\"\n  - \"https://mp.weixin.qq.com\"\n", d.port, strconv.Quote(d.backendToken), strconv.Quote(filepath.ToSlash(d.downloadsDir)), strconv.Quote(filepath.ToSlash(filepath.Join(d.dataDir, "Downloads"))), strconv.Quote(d.origin), strconv.Quote("http://127.0.0.1:"+strconv.Itoa(d.port)), strconv.Quote("http://localhost:"+strconv.Itoa(d.port)))
	if _, err = configFile.WriteString(content); err != nil {
		configFile.Close()
		os.Remove(configPath)
		return err
	}
	if err = configFile.Close(); err != nil {
		os.Remove(configPath)
		return err
	}
	d.starting = true
	d.lastError = ""
	d.lastProxyError = ""
	d.statusFailureSince = time.Time{}
	d.generation++
	generation := d.generation
	d.runtimeConfig = configPath
	go func() {
		d.mu.Lock()
		cancelled := d.closed || generation != d.generation
		d.mu.Unlock()
		if cancelled {
			_ = os.Remove(configPath)
			return
		}
		child, err := startBackend(d.backendPath, configPath, d.workDir)
		d.mu.Lock()
		if d.closed || generation != d.generation {
			d.mu.Unlock()
			if child != nil {
				_ = child.stop()
			}
			_ = os.Remove(configPath)
			return
		}
		d.starting = false
		if err != nil {
			d.lastError = "服务未启动：" + err.Error()
			log.Printf("Desktop service startup failed: %v; waiting for manual retry", err)
			d.mu.Unlock()
			_ = os.Remove(configPath)
			return
		}
		d.child = child
		d.mu.Unlock()
		<-child.done
		d.mu.Lock()
		if d.child == child {
			d.child = nil
			if generation == d.generation {
				d.lastError = "本地服务已退出，请重新连接。"
				log.Print("[BACKEND_UNEXPECTED_EXIT] 本地服务意外退出；退出码和异常详情见下载引擎日志")
			}
		}
		d.mu.Unlock()
		_ = os.Remove(configPath)
	}()
	return nil
}

func (d *desktop) disconnect() error {
	d.autoConnect.cancel()
	d.operations.Lock()
	defer d.operations.Unlock()
	return d.disconnectOwned()
}

// Caller holds operations to exclude a concurrent connection or download write.
func (d *desktop) disconnectOwned() error {
	d.mu.Lock()
	d.generation++
	d.starting = false
	child := d.child
	d.lastError = ""
	d.lastProxyError = ""
	d.lastPageReady = time.Time{}
	d.mu.Unlock()
	if child == nil {
		return nil
	}
	if err := child.stop(); err != nil {
		return fmt.Errorf("无法停止本应用启动的服务：%w", err)
	}
	select {
	case <-child.done:
	case <-time.After(3 * time.Second):
		return fmt.Errorf("服务仍在退出，请稍后重试")
	}
	d.mu.Lock()
	if d.child == child {
		d.child = nil
	}
	d.mu.Unlock()
	return nil
}
func (d *desktop) close() {
	d.autoConnect.cancel()
	d.operations.Lock()
	d.mu.Lock()
	d.closed = true
	d.mu.Unlock()
	_ = d.disconnectOwned()
	d.operations.Unlock()
	d.client.CloseIdleConnections()
}
