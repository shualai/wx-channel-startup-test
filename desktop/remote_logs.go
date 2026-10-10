package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var embeddedRemoteLogServer = "https://admin.s-sir.com"

type remoteLogCursor struct {
	Offset      int64  `json:"offset"`
	Prefix      string `json:"prefix"`
	SkipPartial bool   `json:"skip_partial,omitempty"`
}
type remoteLogState struct {
	Allowed bool                       `json:"allowed"`
	Token   string                     `json:"token"`
	Cursors map[string]remoteLogCursor `json:"cursors"`
}
type remoteLogBatch struct {
	ID        string            `json:"id"`
	Session   string            `json:"session"`
	Build     string            `json:"build"`
	Platform  string            `json:"platform"`
	CreatedAt string            `json:"created_at"`
	Logs      map[string]string `json:"logs"`
}
type remoteLogUploader struct {
	endpoint, queueDir, statePath, session, dataDir string
	paths                                           map[string]string
	state                                           remoteLogState
	client                                          *http.Client
	mu                                              sync.Mutex
	cancel                                          context.CancelFunc
	done                                            chan struct{}
	lastError                                       string
	nextUpload                                      time.Time
	backoff                                         time.Duration
	enabled                                         atomic.Bool
	controlMu                                       sync.Mutex
	settingsMu                                      sync.Mutex
	requestCancel                                   context.CancelFunc
	wake                                            chan struct{}
}

func normalizeRemoteLogServer(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return "", fmt.Errorf("日志服务器请填写域名或 HTTPS 地址，不要包含接口路径或密码")
	}
	local := u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost" || u.Hostname() == "::1"
	if u.Scheme != "https" && !(u.Scheme == "http" && local) {
		return "", fmt.Errorf("远程日志必须使用 HTTPS；HTTP 仅允许本机测试")
	}
	u.Path = ""
	return strings.TrimRight(u.String(), "/"), nil
}

func atomicRemoteJSON(path string, value any) error {
	b, err := json.Marshal(value)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".remote-*.tmp")
	if err != nil {
		return err
	}
	name := f.Name()
	defer os.Remove(name)
	if err = f.Chmod(0600); err == nil {
		_, err = f.Write(b)
	}
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return replaceSettingsFile(name, path)
}

func startRemoteLogs(dataDir, logPath string, active bool) *remoteLogUploader {
	if !active {
		return nil
	}
	endpoint, err := normalizeRemoteLogServer(embeddedRemoteLogServer)
	if err != nil {
		log.Printf("[REMOTE_LOG_CONFIG_ERROR] %v", err)
		return nil
	}
	if endpoint == "" {
		return nil
	}
	sum := sha256.Sum256([]byte(endpoint))
	dir := filepath.Join(dataDir, "remote-logs", hex.EncodeToString(sum[:16]))
	if err = os.MkdirAll(dir, 0700); err != nil {
		log.Printf("[REMOTE_LOG_STORAGE_ERROR] %v", err)
		return nil
	}
	u := &remoteLogUploader{endpoint: endpoint, queueDir: dir, statePath: filepath.Join(dir, "state.json"), dataDir: dataDir, done: make(chan struct{}), wake: make(chan struct{}, 1), paths: map[string]string{"desktop": logPath, "backend": filepath.Join(dataDir, "backend", "desktop-backend.log"), "engine": filepath.Join(dataDir, "backend", "logs", "wx_channel.log")}}
	b, readErr := os.ReadFile(u.statePath)
	if readErr == nil {
		if len(b) > 16384 || json.Unmarshal(b, &u.state) != nil {
			log.Print("[REMOTE_LOG_STATE_ERROR] 故障日志设置损坏，未启用上传")
			return nil
		}
	} else if !os.IsNotExist(readErr) {
		log.Printf("[REMOTE_LOG_STATE_ERROR] %v", readErr)
		return nil
	} else {
		u.state.Allowed = true
		u.state.Token, err = randomToken()
		if err != nil {
			return nil
		}
		u.state.Cursors = map[string]remoteLogCursor{}
		if err = atomicRemoteJSON(u.statePath, &u.state); err != nil {
			log.Printf("[REMOTE_LOG_STATE_ERROR] %v", err)
			return nil
		}
	}
	u.enabled.Store(u.state.Allowed)
	if len(u.state.Token) != 64 {
		log.Print("[REMOTE_LOG_STATE_ERROR] 无效的诊断凭据")
		return nil
	}
	if u.state.Cursors == nil {
		u.state.Cursors = map[string]remoteLogCursor{}
	}
	u.session, _ = randomToken()
	u.client = &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	ctx, cancel := context.WithCancel(context.Background())
	u.cancel = cancel
	log.Printf("[REMOTE_LOG_SETTINGS] enabled=%t server=%s", u.state.Allowed, endpoint)
	go func() {
		defer close(u.done)
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		for {
			u.cycle(ctx)
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			case <-u.wake:
			}
		}
	}()
	return u
}

func (u *remoteLogUploader) close() {
	if u == nil {
		return
	}
	u.cancel()
	<-u.done
	u.mu.Lock()
	u.nextUpload = time.Time{}
	u.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	u.cycle(ctx) // Persist final startup/exit errors, even if the endpoint is offline.
}

// Read only newline-terminated records, so a split token is never uploaded
// without its key. Oversized individual lines are replaced with an explicit note.
func readRemoteLogChunk(path string, cursor remoteLogCursor) (string, remoteLogCursor, error) {
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return "", cursor, nil
	}
	if err != nil {
		return "", cursor, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", cursor, err
	}
	if !info.Mode().IsRegular() {
		return "", cursor, fmt.Errorf("日志不是普通文件")
	}
	prefix := make([]byte, 32)
	n, _ := f.ReadAt(prefix, 0)
	fingerprint := ""
	if n == 32 {
		sum := sha256.Sum256(prefix)
		fingerprint = hex.EncodeToString(sum[:])
	}
	if cursor.Offset > info.Size() || (cursor.Prefix != "" && cursor.Prefix != fingerprint) {
		cursor.Offset = 0
		cursor.SkipPartial = false
	}
	cursor.Prefix = fingerprint
	if cursor.SkipPartial {
		discard := make([]byte, 64<<10)
		for {
			n, readErr := f.ReadAt(discard, cursor.Offset)
			if n == 0 {
				return "", cursor, readErrUnlessEOF(readErr)
			}
			if end := bytes.IndexByte(discard[:n], '\n'); end >= 0 {
				cursor.Offset += int64(end + 1)
				cursor.SkipPartial = false
				break
			}
			cursor.Offset += int64(n)
			if readErr != nil {
				return "", cursor, readErrUnlessEOF(readErr)
			}
		}
	}
	buffer := make([]byte, 64<<10)
	n, err = f.ReadAt(buffer, cursor.Offset)
	if err != nil && err != io.EOF {
		return "", cursor, err
	}
	buffer = buffer[:n]
	end := bytes.LastIndexByte(buffer, '\n')
	if end < 0 {
		if n == len(buffer) && n == 64<<10 {
			// Consume the whole long record without keeping its content in memory.
			position := cursor.Offset + int64(n)
			for position < info.Size() {
				n, _ = f.ReadAt(buffer, position)
				if n == 0 {
					break
				}
				if i := bytes.IndexByte(buffer[:n], '\n'); i >= 0 {
					cursor.Offset = position + int64(i) + 1
					return "[日志行过长，已省略内容]\n", cursor, nil
				}
				position += int64(n)
			}
		}
		return "", cursor, nil
	}
	cursor.Offset += int64(end + 1)
	return strings.ToValidUTF8(string(buffer[:end+1]), "�"), cursor, nil
}

func redactRemoteLog(value string, secrets ...string) string {
	value = filterLegacyStartupLog(redactDesktopLog(value, secrets...))
	if profile, err := os.UserHomeDir(); err == nil && len(profile) > 3 {
		value = strings.ReplaceAll(value, profile, "[用户目录]")
		value = strings.ReplaceAll(value, strings.ReplaceAll(profile, `\`, `\\`), "[用户目录]")
	}
	return value
}

func (u *remoteLogUploader) collect() error {
	entries, err := u.queueFiles()
	if err != nil {
		return err
	}
	// Bound the spool to 10 MiB / seven days. Do not collect new data while full;
	// persistent cursors leave it available to collect after uploads resume.
	var total int64
	for _, entry := range entries {
		info, e := entry.Info()
		if e != nil {
			continue
		}
		if time.Since(info.ModTime()) > 7*24*time.Hour {
			_ = os.Remove(filepath.Join(u.queueDir, entry.Name()))
			continue
		}
		total += info.Size()
	}
	if total >= 10<<20 {
		return fmt.Errorf("诊断待上传队列已达 10 MB，暂缓采集")
	}
	batch := remoteLogBatch{Session: u.session, Build: launcherBuild, Platform: runtime.GOOS + "/" + runtime.GOARCH, CreatedAt: time.Now().UTC().Format(time.RFC3339Nano), Logs: map[string]string{}}
	cursors := map[string]remoteLogCursor{}
	known := []string{u.state.Token}
	if b, e := os.ReadFile(filepath.Join(u.dataDir, backendTokenFile)); e == nil && len(b) < 1024 {
		known = append(known, strings.TrimSpace(string(b)))
	}
	for source, path := range u.paths {
		content, cursor, e := readRemoteLogChunk(path, u.state.Cursors[source])
		if e != nil {
			batch.Logs[source] = redactRemoteLog(fmt.Sprintf("[REMOTE_LOG_READ_FAILED] %s: %v\n", source, e), known...)
			cursors[source] = u.state.Cursors[source]
			continue
		}
		cursors[source] = cursor
		if content != "" {
			batch.Logs[source] = redactRemoteLog(content, known...)
		}
	}
	if len(batch.Logs) == 0 {
		return nil
	}
	batch.ID, err = randomToken()
	if err != nil {
		return err
	}
	if err = atomicRemoteJSON(filepath.Join(u.queueDir, "batch-"+batch.ID+".json"), batch); err != nil {
		return err
	}
	u.state.Cursors = cursors
	return atomicRemoteJSON(u.statePath, u.state)
}

func (u *remoteLogUploader) queueFiles() ([]os.DirEntry, error) {
	entries, err := os.ReadDir(u.queueDir)
	if err != nil {
		return nil, err
	}
	files := []os.DirEntry{}
	for _, e := range entries {
		if !e.IsDir() && strings.HasPrefix(e.Name(), "batch-") && strings.HasSuffix(e.Name(), ".json") {
			files = append(files, e)
		}
	}
	sort.Slice(files, func(i, j int) bool {
		a, _ := files[i].Info()
		b, _ := files[j].Info()
		if a == nil || b == nil {
			return files[i].Name() < files[j].Name()
		}
		return a.ModTime().Before(b.ModTime())
	})
	return files, nil
}

func (u *remoteLogUploader) upload(ctx context.Context) error {
	files, err := u.queueFiles()
	if err != nil {
		return err
	}
	for i, entry := range files {
		if i >= 4 {
			return nil
		}
		path := filepath.Join(u.queueDir, entry.Name())
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if len(b) > 1<<20 {
			return fmt.Errorf("待上传诊断超出大小限制")
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.endpoint+"/v1/logs", bytes.NewReader(b))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+u.state.Token)
		resp, err := u.client.Do(req)
		if err != nil {
			return err
		}
		var ack struct {
			ID string `json:"id"`
		}
		decodeErr := json.NewDecoder(io.LimitReader(resp.Body, 1024)).Decode(&ack)
		resp.Body.Close()
		var batch remoteLogBatch
		_ = json.Unmarshal(b, &batch)
		if resp.StatusCode != http.StatusOK || decodeErr != nil || ack.ID != batch.ID {
			return fmt.Errorf("日志接收失败：HTTP %d（未确认保存）", resp.StatusCode)
		}
		if err = os.Remove(path); err != nil {
			return err
		}
	}
	return nil
}

func (u *remoteLogUploader) cycle(ctx context.Context) {
	if !u.enabled.Load() {
		return
	}
	ctx, cancel := context.WithCancel(ctx)
	u.controlMu.Lock()
	if !u.enabled.Load() {
		u.controlMu.Unlock()
		cancel()
		return
	}
	u.requestCancel = cancel
	u.controlMu.Unlock()
	defer func() { cancel(); u.controlMu.Lock(); u.requestCancel = nil; u.controlMu.Unlock() }()
	u.mu.Lock()
	defer u.mu.Unlock()
	if !u.enabled.Load() {
		return
	}
	err := u.collect()
	if time.Now().Before(u.nextUpload) && err == nil {
		return
	}
	if time.Now().After(u.nextUpload) {
		uploadErr := u.upload(ctx)
		if uploadErr != nil {
			if u.backoff == 0 {
				u.backoff = 15 * time.Second
			} else {
				u.backoff *= 2
			}
			if u.backoff > 5*time.Minute {
				u.backoff = 5 * time.Minute
			}
			u.nextUpload = time.Now().Add(u.backoff)
			err = uploadErr
		} else {
			u.backoff = 0
			u.nextUpload = time.Time{}
		}
	}
	if ctx.Err() != nil {
		return
	}
	message := ""
	if err != nil {
		message = redactRemoteLog(err.Error(), u.state.Token)
	}
	if message != u.lastError {
		if message != "" {
			log.Printf("[REMOTE_LOG_RETRY] %s；日志保留本机，稍后补传", message)
		} else {
			log.Print("[REMOTE_LOG_RECOVERED] 远程日志连接已恢复")
		}
		u.lastError = message
	}
}
