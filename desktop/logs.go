package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	desktopLogTailBytes = 64 << 10
	desktopLogTailLines = 500
)

type desktopLog struct {
	Source    string `json:"source"`
	FileName  string `json:"fileName"`
	Text      string `json:"text"`
	Exists    bool   `json:"exists"`
	Truncated bool   `json:"truncated"`
	UpdatedAt string `json:"updatedAt"`
}

// The client selects a known source, never a file path. These locations also
// work while the download service is stopped or could not finish starting.
func (d *desktop) logPath(source string) (string, string, error) {
	switch source {
	case "", "desktop":
		return "desktop", filepath.Join(d.dataDir, "desktop.log"), nil
	case "backend":
		return "backend", filepath.Join(d.workDir, "desktop-backend.log"), nil
	case "diagnostics":
		return "diagnostics", filepath.Join(d.dataDir, "desktop.log"), nil
	default:
		return "", "", fmt.Errorf("日志来源无效，请选择工作台日志或下载服务日志。")
	}
}

// Bound reads even when a long-running service has produced a large log. Drop
// a partial first line instead of exposing a truncated secret without its key.
func readDesktopLogTail(path string) (desktopLog, error) {
	result := desktopLog{FileName: filepath.Base(path)}
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return result, nil
	}
	if err != nil {
		return result, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return result, err
	}
	if !info.Mode().IsRegular() {
		return result, fmt.Errorf("日志路径不是普通文件")
	}
	result.Exists = true
	result.UpdatedAt = info.ModTime().UTC().Format(time.RFC3339Nano)
	start := max(int64(0), info.Size()-desktopLogTailBytes)
	result.Truncated = start > 0
	data := make([]byte, info.Size()-start)
	n, err := f.ReadAt(data, start)
	if err != nil && err != io.EOF {
		return result, err
	}
	data = data[:n]
	if start > 0 {
		var previous [1]byte
		_, _ = f.ReadAt(previous[:], start-1)
		if previous[0] != '\n' {
			if end := bytes.IndexByte(data, '\n'); end >= 0 {
				data = data[end+1:]
			} else {
				data = nil
			}
		}
	}
	// A trailing newline terminates the last line; it is not an extra line.
	end := len(data)
	if end > 0 && data[end-1] == '\n' {
		end--
	}
	lines := 1
	for i := end - 1; i >= 0; i-- {
		if data[i] == '\n' {
			lines++
			if lines > desktopLogTailLines {
				data = data[i+1:]
				result.Truncated = true
				break
			}
		}
	}
	result.Text = strings.ToValidUTF8(string(data), "�")
	return result, nil
}

var (
	// CSI colors/cursor controls and OSC terminal hyperlinks/titles.
	logANSI        = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)`)
	logURL         = regexp.MustCompile(`(?i)(?:https?|wss?)://[^\s<>"'\\]+`)
	logAuthHeader  = regexp.MustCompile(`(?im)(\b(?:authorization|proxy-authorization|cookie|set-cookie)\s*:\s*)[^\r\n]*`)
	logSecretField = regexp.MustCompile(`(?i)(\b(?:[a-z_]*token|decode[-_]?key|decrypt[-_]?key|encfilekey|secret|password|authorization|cookie|x-local-auth|x-desktop-token|key|signature|sign|pass_ticket|svrbypass|svrnonce|basedata)\b["']?\s*[:=]\s*)(?:\[已隐藏\]|"(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'|[^\s,;&}\]]+)`)
	// Chinese labels do not have the ASCII word boundaries used above.
	logChineseSecretField = regexp.MustCompile(`((?:解密密钥|加密密钥|密钥|安全令牌|令牌|密码)["']?\s*[:：=]\s*)(\[已隐藏\]|"(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'|[^\s,;&}，；\]]+)`)
	// utils.ParseKey includes the rejected input in this error, sometimes after
	// "解析密钥失败". Keep the diagnosis without exposing that input.
	logInvalidKey = regexp.MustCompile(`(?im)(\binvalid key format:\s*)[^\r\n]*`)
	// Match the old startup header as a complete block, never arbitrary log
	// messages that mention a version, repository or downloaded video title.
	logLegacyTitle   = regexp.MustCompile(`^微信视频号下载助手 v([0-9]+\.[0-9]+\.[0-9]+(?:[-+][A-Za-z0-9.-]+)?)$`)
	logLegacyProject = regexp.MustCompile(`^项目地址[：:]\s*https://github\.com/[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+/?$`)
)

// The on-disk files remain unchanged. The viewer hides credentials and signed
// URL query strings while keeping timestamps, endpoints and diagnostic errors.
func redactDesktopLog(text string, knownSecrets ...string) string {
	text = logANSI.ReplaceAllString(text, "")
	// Some serializers escape slashes in URLs; normalize just that spelling so
	// the same URL sanitizer covers JSON and plain-text records.
	text = strings.ReplaceAll(text, `\/`, `/`)
	text = logURL.ReplaceAllStringFunc(text, func(raw string) string {
		if at := strings.IndexAny(raw, "?#"); at >= 0 {
			raw = raw[:at] + "?[已隐藏参数]"
		}
		// Also remove HTTP basic-auth credentials if an error includes them.
		if scheme := strings.Index(raw, "://"); scheme >= 0 {
			rest := raw[scheme+3:]
			hostEnd := strings.IndexByte(rest, '/')
			if hostEnd < 0 {
				hostEnd = len(rest)
			}
			if at := strings.LastIndexByte(rest[:hostEnd], '@'); at >= 0 {
				raw = raw[:scheme+3] + "[已隐藏]@" + rest[at+1:]
			}
		}
		return raw
	})
	text = logAuthHeader.ReplaceAllString(text, "${1}[已隐藏]")
	text = logSecretField.ReplaceAllString(text, "${1}[已隐藏]")
	text = logChineseSecretField.ReplaceAllStringFunc(text, func(field string) string {
		parts := logChineseSecretField.FindStringSubmatch(field)
		if parts[2] == "已设置" || parts[2] == "未设置" {
			return field
		}
		return parts[1] + "[已隐藏]"
	})
	text = logInvalidKey.ReplaceAllString(text, "${1}[已隐藏]")
	for _, secret := range knownSecrets {
		if secret != "" {
			text = strings.ReplaceAll(text, secret, "[已隐藏]")
		}
	}
	return text
}

// Hide historical startup artwork and release announcements in the viewer.
// Reads and redaction remain unchanged, and the original files are untouched.
// Each candidate is limited to six artwork rows and five release bullets, as
// printed by the old startup routine; a diagnostic line always ends the block.
func filterLegacyStartupLog(text string) string {
	lines := strings.SplitAfter(text, "\n")
	kept := make([]string, 0, len(lines))
	for i := 0; i < len(lines); {
		end := legacyStartupBlockEnd(lines, i)
		if end == i {
			kept = append(kept, lines[i])
			i++
			continue
		}
		for len(kept) > 0 && strings.TrimSpace(kept[len(kept)-1]) == "" {
			kept = kept[:len(kept)-1]
		}
		for end < len(lines) && strings.TrimSpace(lines[end]) == "" {
			end++
		}
		i = end
	}
	return strings.Join(kept, "")
}

func legacyStartupBlockEnd(lines []string, start int) int {
	i := start
	for rows := 0; i < len(lines) && rows < 6 && isLegacyStartupArtwork(lines[i]); rows++ {
		i++
	}
	if i+2 >= len(lines) {
		return start
	}
	title := logLegacyTitle.FindStringSubmatch(strings.TrimSpace(lines[i]))
	if len(title) != 2 || !logLegacyProject.MatchString(strings.TrimSpace(lines[i+1])) ||
		strings.TrimSpace(lines[i+2]) != "v"+title[1]+" 更新要点：" {
		return start
	}
	i += 3
	for bullets := 0; i < len(lines) && bullets < 5 && strings.HasPrefix(strings.TrimSpace(lines[i]), "• "); bullets++ {
		i++
	}
	return i
}

func isLegacyStartupArtwork(line string) bool {
	line = strings.TrimSpace(line)
	if len([]rune(line)) < 60 {
		return false
	}
	for _, char := range line {
		if !strings.ContainsRune(" █╗║╚╔╝═", char) {
			return false
		}
	}
	return true
}

func (d *desktop) handleLogs(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("source") == "diagnostics" {
		writeJSON(w, http.StatusOK, d.diagnosticReport())
		return
	}
	source, path, err := d.logPath(r.URL.Query().Get("source"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	result, err := readDesktopLogTail(path)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "无法读取日志，请检查日志文件的访问权限。")
		return
	}
	result.Source = source
	result.Text = filterLegacyStartupLog(redactDesktopLog(result.Text, d.token, d.backendToken))
	writeJSON(w, http.StatusOK, result)
}

func (d *desktop) handleOpenLogs(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Source string `json:"source"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1024)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil && err != io.EOF {
		writeError(w, http.StatusBadRequest, "日志来源格式无效。")
		return
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		writeError(w, http.StatusBadRequest, "日志来源格式无效。")
		return
	}
	source, path, err := d.logPath(input.Source)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		writeError(w, http.StatusInternalServerError, "无法打开日志文件夹，请检查访问权限。")
		return
	}
	if err := openLocalTarget(dir); err != nil {
		writeError(w, http.StatusInternalServerError, "无法打开日志文件夹，请稍后重试。")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "source": source, "path": dir})
}
