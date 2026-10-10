package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

func readErrUnlessEOF(err error) error {
	if err == io.EOF {
		return nil
	}
	return err
}
func remoteCursorAtEnd(path string) (remoteLogCursor, error) {
	var cursor remoteLogCursor
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return cursor, nil
	}
	if err != nil {
		return cursor, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return cursor, err
	}
	cursor.Offset = info.Size()
	prefix := make([]byte, 32)
	if n, _ := f.ReadAt(prefix, 0); n == 32 {
		sum := sha256.Sum256(prefix)
		cursor.Prefix = hex.EncodeToString(sum[:])
	}
	if cursor.Offset > 0 {
		var last [1]byte
		if _, err = f.ReadAt(last[:], cursor.Offset-1); err != nil {
			return cursor, err
		}
		cursor.SkipPartial = last[0] != '\n'
	}
	return cursor, nil
}
func (u *remoteLogUploader) signal() {
	select {
	case u.wake <- struct{}{}:
	default:
	}
}
func (u *remoteLogUploader) setAllowed(value bool) error {
	u.settingsMu.Lock()
	defer u.settingsMu.Unlock()
	previous := u.enabled.Load()
	if previous == value {
		return nil
	}
	if !value {
		u.controlMu.Lock()
		u.enabled.Store(false)
		if u.requestCancel != nil {
			u.requestCancel()
		}
		u.controlMu.Unlock()
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	oldState := u.state
	clearQueue := func() error {
		files, err := u.queueFiles()
		if err != nil {
			return err
		}
		for _, f := range files {
			if err = os.Remove(filepath.Join(u.queueDir, f.Name())); err != nil {
				return err
			}
		}
		return nil
	}
	if value {
		// Re-enabling begins with new records, not logs produced while disabled.
		if err := clearQueue(); err != nil {
			return err
		}
		cursors := map[string]remoteLogCursor{}
		for source, path := range u.paths {
			cursor, err := remoteCursorAtEnd(path)
			if err != nil {
				return err
			}
			cursors[source] = cursor
		}
		u.state.Cursors = cursors
	}
	u.state.Allowed = value
	if err := atomicRemoteJSON(u.statePath, u.state); err != nil {
		u.state = oldState
		u.enabled.Store(previous)
		u.signal()
		return err
	}
	u.enabled.Store(value)
	if !value {
		if err := clearQueue(); err != nil {
			log.Print("[REMOTE_LOG_QUEUE] 上报已关闭，部分待上传记录暂未清理")
		}
	}
	u.nextUpload = time.Time{}
	u.backoff = 0
	u.lastError = ""
	log.Printf("[REMOTE_LOG_SETTINGS] enabled=%t", value)
	u.signal()
	return nil
}
func (d *desktop) handleRemoteLogSettings(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Enabled *bool `json:"enabled"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1024)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || input.Enabled == nil {
		writeError(w, 400, "故障日志设置无效")
		return
	}
	var extra any
	if decoder.Decode(&extra) != io.EOF {
		writeError(w, 400, "故障日志设置无效")
		return
	}
	d.mu.Lock()
	u := d.remoteLogs
	d.mu.Unlock()
	if u == nil {
		writeError(w, 503, "故障日志服务暂时不可用，请重新打开软件后重试。")
		return
	}
	if err := u.setAllowed(*input.Enabled); err != nil {
		writeError(w, 500, fmt.Sprintf("无法保存故障日志设置：%s", redactDesktopLog(err.Error(), d.token, d.backendToken)))
		return
	}
	writeJSON(w, 200, map[string]bool{"enabled": u.enabled.Load(), "available": true})
}
