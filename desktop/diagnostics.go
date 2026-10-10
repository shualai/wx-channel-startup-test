package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

func (d *desktop) handleClientError(w http.ResponseWriter, r *http.Request) {
	var report struct {
		Source  string `json:"source"`
		Message string `json:"message"`
		Stack   string `json:"stack"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&report); err != nil {
		writeError(w, http.StatusBadRequest, "页面诊断格式无效")
		return
	}
	d.mu.Lock()
	if time.Since(d.clientErrorWindow) > time.Minute {
		d.clientErrorWindow = time.Now()
		d.clientErrorCount = 0
	}
	d.clientErrorCount++
	limited := d.clientErrorCount > 10
	d.mu.Unlock()
	if limited {
		writeError(w, http.StatusTooManyRequests, "页面错误过于频繁，已暂停重复记录")
		return
	}
	log.Printf("[UI_ERROR] source=%q message=%q stack=%q", redactDesktopLog(report.Source, d.token, d.backendToken), redactDesktopLog(report.Message, d.token, d.backendToken), redactDesktopLog(report.Stack, d.token, d.backendToken))
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func lifecycleFailureHint(detail string) (string, string) {
	switch {
	case strings.Contains(detail, "process probe failed"):
		return "WECHAT_DETECTION_FAILED", "无法检查微信进程，并非确认微信未运行。请在日志中查看诊断报告；若安全软件有拦截提示，请核对其记录。"
	case strings.Contains(detail, "find WeChat window"):
		return "WECHAT_WINDOW_NOT_FOUND", "已检测到微信进程，但找不到微信窗口。请打开微信主窗口，再手动进入视频号。"
	case strings.Contains(detail, "foreground"), strings.Contains(detail, "activation"):
		return "WECHAT_ACTIVATION_FAILED", "无法将微信切到前台。请手动打开微信中的视频号，再查看连接状态。"
	default:
		return "CHANNEL_OPEN_FAILED", "视频号连接操作失败。请手动打开微信中的视频号，具体原因可在日志的诊断报告中查看。"
	}
}

func (d *desktop) statusProbeFailed(s *desktopStatus, code, detail string) {
	s.DiagnosticCode, s.DiagnosticDetail = code, detail
	d.mu.Lock()
	if d.statusFailureSince.IsZero() {
		d.statusFailureSince = time.Now()
	}
	expired := time.Since(d.statusFailureSince) >= 15*time.Second
	d.mu.Unlock()
	if expired {
		s.State = "error"
		s.Hint = "下载服务正在运行，但状态接口持续不可用。请查看诊断报告，停止服务后重试。"
	}
	s.Backend.Hint = s.Hint
}

// A strict subset of runtime data: never include page URLs, account identities,
// signed media addresses or request payloads in the status timeline.
type diagnosticRuntime struct {
	Lifecycle struct {
		State         string `json:"state"`
		WeChatRunning bool   `json:"wechat_running"`
		LastAction    string `json:"last_action"`
		Attempts      int    `json:"attempts"`
		LastError     string `json:"last_error"`
	} `json:"lifecycle"`
	Injection struct {
		Checked   bool   `json:"checked"`
		Started   bool   `json:"started"`
		LastError string `json:"last_error"`
	} `json:"injection"`
	Certificate struct {
		Checked   bool   `json:"checked"`
		Installed bool   `json:"installed"`
		Error     string `json:"error"`
	} `json:"certificate"`
}

func (d *desktop) recordStatusDiagnostic(s *desktopStatus) {
	s.DiagnosticDetail = redactDesktopLog(s.DiagnosticDetail, d.token, d.backendToken)
	if s.DiagnosticCode == "" {
		switch s.State {
		case "waiting_wechat":
			s.DiagnosticCode = "WECHAT_NOT_DETECTED"
		case "needs_attention":
			s.DiagnosticCode = "CHANNEL_NOT_CONNECTED"
		case "backend_missing":
			s.DiagnosticCode = "BACKEND_MISSING"
		case "error":
			s.DiagnosticCode = "SERVICE_ERROR"
		}
	}
	var rt diagnosticRuntime
	_ = json.Unmarshal(s.Runtime, &rt)
	entry := struct {
		State    string
		Code     string
		Detail   string
		Backend  backendStatus
		Channels channelsStatus
		Runtime  diagnosticRuntime
	}{s.State, s.DiagnosticCode, s.DiagnosticDetail, s.Backend, s.Channels, rt}
	data, _ := json.Marshal(entry)
	line := redactDesktopLog(string(data), d.token, d.backendToken)
	d.mu.Lock()
	changed := line != d.lastDiagnostic
	if changed {
		d.lastDiagnostic = line
	}
	d.mu.Unlock()
	if changed {
		log.Printf("[CONNECTION_STATUS] %s", line)
	}
}

func (d *desktop) diagnosticReport() desktopLog {
	s := d.status()
	var rt diagnosticRuntime
	_ = json.Unmarshal(s.Runtime, &rt)
	var out strings.Builder
	fmt.Fprintf(&out, "视频号下载工作台 · 诊断报告\n生成时间：%s\n软件构建：%s\n运行平台：%s/%s；%s\n当前状态：%s\n错误代码：%s\n处理建议：%s\n具体原因：%s\n", time.Now().Format(time.RFC3339), launcherBuild, runtime.GOOS, runtime.GOARCH, runtime.Version(), s.State, s.DiagnosticCode, s.Hint, s.DiagnosticDetail)
	fmt.Fprintf(&out, "本地服务：running=%t api_ready=%t；微信进程=%t；已连接页面=%d 可用视频号页面=%d\n", s.Backend.Running, s.Backend.APIReady, s.Channels.WeChatRunning, s.Channels.Clients, s.Channels.ReadyClients)
	data, _ := json.MarshalIndent(rt, "", "  ")
	fmt.Fprintf(&out, "连接诊断：\n%s\n", data)
	for _, item := range []struct{ name, path string }{
		{"工作台", filepath.Join(d.dataDir, "desktop.log")},
		{"下载引擎输出", filepath.Join(d.workDir, "desktop-backend.log")},
		{"下载引擎运行日志", filepath.Join(d.workDir, "logs", "wx_channel.log")},
	} {
		fmt.Fprintf(&out, "\n—— %s（最近记录）——\n", item.name)
		tail, err := readDesktopLogTail(item.path)
		switch {
		case err != nil:
			fmt.Fprintf(&out, "读取失败：%v\n", err)
		case !tail.Exists:
			out.WriteString("尚未生成日志\n")
		default:
			if tail.Truncated {
				out.WriteString("日志较长，以下为最近 500 行 / 64 KB 范围内的记录。\n")
			}
			out.WriteString(tail.Text)
		}
	}
	text := filterLegacyStartupLog(redactDesktopLog(out.String(), d.token, d.backendToken))
	// Remove the common local profile prefix from a report intended for support.
	if profile, err := os.UserHomeDir(); err == nil && len(profile) > 3 {
		text = strings.ReplaceAll(text, profile, "[用户目录]")
		text = strings.ReplaceAll(text, strings.ReplaceAll(profile, `\`, `\\`), "[用户目录]")
	}
	return desktopLog{Source: "diagnostics", FileName: "诊断报告.txt", Text: text, Exists: true, UpdatedAt: time.Now().UTC().Format(time.RFC3339Nano)}
}
