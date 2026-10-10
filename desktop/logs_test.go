package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func writeTestLog(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestDesktopLogTailBoundsAndUTF8(t *testing.T) {
	path := filepath.Join(t.TempDir(), "desktop.log")
	var lines strings.Builder
	for i := 0; i < 700; i++ {
		fmt.Fprintf(&lines, "line %03d 下载状态正常\n", i)
	}
	writeTestLog(t, path, lines.String())
	result, err := readDesktopLogTail(path)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Exists || !result.Truncated || result.UpdatedAt == "" || result.FileName != "desktop.log" {
		t.Fatalf("invalid metadata: %#v", result)
	}
	if strings.Count(result.Text, "\n") != desktopLogTailLines || !strings.HasPrefix(result.Text, "line 200 ") || !strings.HasSuffix(result.Text, "line 699 下载状态正常\n") {
		t.Fatal("tail did not retain the last 500 complete lines")
	}
	// Cut through a multibyte character and an arbitrarily long secret line.
	writeTestLog(t, path, "decodeKey="+strings.Repeat("敏感", desktopLogTailBytes)+"\nfinal diagnostics\n")
	result, err = readDesktopLogTail(path)
	if err != nil || !result.Truncated || result.Text != "final diagnostics\n" || !utf8.ValidString(result.Text) {
		t.Fatalf("partial leading line was exposed: %v %#v", err, result)
	}
	writeTestLog(t, path, strings.Repeat("a", desktopLogTailBytes+2))
	result, err = readDesktopLogTail(path)
	if err != nil || !result.Truncated || result.Text != "" {
		t.Fatal("an incomplete long line must not expose an unlabeled secret")
	}
	writeTestLog(t, path, "status\xff updated\n")
	result, err = readDesktopLogTail(path)
	if err != nil || !utf8.ValidString(result.Text) || !strings.Contains(result.Text, "updated") {
		t.Fatal("invalid UTF-8 was not safely repaired")
	}
}

func TestDesktopLogTailMissingAndInvalid(t *testing.T) {
	root := t.TempDir()
	result, err := readDesktopLogTail(filepath.Join(root, "missing.log"))
	if err != nil || result.Exists || result.Text != "" || result.UpdatedAt != "" || result.Truncated {
		t.Fatalf("missing file must be an empty state: %v %#v", err, result)
	}
	if _, err := readDesktopLogTail(root); err == nil {
		t.Fatal("directory accepted as log")
	}
	path := filepath.Join(root, "empty.log")
	writeTestLog(t, path, "")
	result, err = readDesktopLogTail(path)
	if err != nil || !result.Exists || result.Text != "" || result.Truncated {
		t.Fatalf("empty file metadata invalid: %v %#v", err, result)
	}
}

func TestDesktopLogRedactsCommonSecretsAndKeepsDiagnostics(t *testing.T) {
	raw := "\x1b[31m2026/09/18 ERROR status=403 dimensions=720x1280\x1b[0m\n" +
		`url=https://finder.video.qq.com/251/stodownload?encfilekey=signed-file&token=signed-token&sign=signed-hash&X-snsvideoflag=xWT111` + "\n" +
		`{"decodeKey":"18446744073709551615","decrypt_key":"decoded-secret","key":"short-secret","access_token":"access-secret","fileSize":123456}` + "\n" +
		`{"url":"https:\/\/finder.video.qq.com\/video?token=escaped-secret","decodeKey":12345678901234567890}` + "\n" +
		"Authorization: Bearer bearer-secret\nCookie: wx_desktop_session=cookie-secret; another=cookie-two\n" +
		"X-Local-Auth: local-secret\nX-Desktop-Token=desktop-secret\n" +
		"GET ws://127.0.0.1:2026/ws?token=websocket-secret\n" +
		"url=https://user:password-secret@example.com/video\n" +
		"opaque known-ui-secret known-backend-secret\n" +
		"\x1b]8;;https://example.com/secret\x07diagnostics\x1b]8;;\x07\n"
	clean := redactDesktopLog(raw, "known-ui-secret", "known-backend-secret")
	for _, secret := range []string{"signed-file", "signed-token", "signed-hash", "18446744073709551615", "decoded-secret", "short-secret", "access-secret", "escaped-secret", "12345678901234567890", "bearer-secret", "cookie-secret", "cookie-two", "local-secret", "desktop-secret", "websocket-secret", "password-secret", "known-ui-secret", "known-backend-secret", "\x1b"} {
		if strings.Contains(clean, secret) {
			t.Errorf("secret/control sequence leaked: %q", secret)
		}
	}
	for _, diagnostic := range []string{"2026/09/18", "ERROR status=403", "720x1280", "finder.video.qq.com/251/stodownload", "fileSize\":123456", "diagnostics", "[已隐藏]"} {
		if !strings.Contains(clean, diagnostic) {
			t.Errorf("diagnostic removed: %q; %s", diagnostic, clean)
		}
	}
}

func TestDesktopLogRedactsChineseLabelsAndActualInvalidKeyError(t *testing.T) {
	raw := "🔐 安全令牌:已设置\n" +
		"安全令牌：未设置\n" +
		"解密密钥: 18446744073709551615\n" +
		"加密密钥=encrypted-secret\n" +
		"密钥：quoted-secret\n" +
		"令牌: token-secret\n" +
		"密码='password with spaces'\n" +
		`{"解密密钥":"json-secret","尺寸":"720x1280"}` + "\n" +
		"下载失败: 解析密钥失败: invalid key format: invalid secret with spaces\n" +
		"后台连接令牌文件损坏：settings/backend-token；请检查文件\n"
	clean := redactDesktopLog(raw)
	for _, secret := range []string{"18446744073709551615", "encrypted-secret", "quoted-secret", "token-secret", "password with spaces", "json-secret", "invalid secret with spaces"} {
		if strings.Contains(clean, secret) {
			t.Errorf("Chinese-labeled or parse-error secret leaked: %q", secret)
		}
	}
	for _, diagnostic := range []string{"安全令牌:已设置", "安全令牌：未设置", "720x1280", "下载失败: 解析密钥失败: invalid key format: [已隐藏]", "后台连接令牌文件损坏", "请检查文件"} {
		if !strings.Contains(clean, diagnostic) {
			t.Errorf("diagnosis removed: %q; %s", diagnostic, clean)
		}
	}
}

func TestDesktopLogHidesLegacyStartupBlockAndPreservesDiagnostics(t *testing.T) {
	art := " ██╗    ██╗██╗  ██╗     ██████╗██╗  ██╗ █████╗ ███╗   ██╗███╗   ██╗███████╗██╗     \r\n" +
		" ██║    ██║╚██╗██╔╝    ██╔════╝██║  ██║██╔══██╗████╗  ██║████╗  ██║██╔════╝██║     \r\n" +
		" ██║ █╗ ██║ ╚███╔╝     ██║     ███████║███████║██╔██╗ ██║██╔██╗ ██║█████╗  ██║     \r\n" +
		" ██║███╗██║ ██╔██╗     ██║     ██╔══██║██╔══██║██║╚██╗██║██║╚██╗██║██╔══╝  ██║     \r\n" +
		" ╚███╔███╔╝██╔╝ ██╗    ╚██████╗██║  ██║██║  ██║██║ ╚████║██║ ╚████║███████╗███████╗\r\n" +
		"  ╚══╝╚══╝ ╚═╝  ╚═╝     ╚═════╝╚═╝  ╚═╝╚═╝  ╚═╝╚═╝  ╚═══╝╚═╝  ╚═══╝╚══════╝╚══════╝\r\n"
	announcement := "    微信视频号下载助手 v5.7.9\r\n" +
		"    项目地址：https://github.com/legacy/project\r\n" +
		"    v5.7.9 更新要点：\r\n" +
		"    • 长标题下载 - 按 Windows 路径预算动态生成文件名并保留视频元数据\r\n" +
		"    • 下载链路统一 - 批量、队列、分片和页面直连共用命名与重名规则\r\n" +
		"    • 长期运行保活 - 增加应用层健康探测、心跳确认和断线重连\r\n" +
		"    • 自动检查开关 - 标准版和 Radar 版默认关闭，Cloud 版默认开启\r\n" +
		"    • 卡顿页面恢复 - 区分应用层与协议层活跃度，自动唤醒失活的视频号页面\r\n"
	before := "2026/09/18 10:00:00 starting backend\r\n"
	after := "2026/09/18 10:00:01 ERROR status=403 dimensions=720x1280 token=hidden-secret\r\n"
	for _, prefix := range []string{art, strings.Join(strings.SplitAfter(art, "\n")[3:], ""), ""} {
		raw := before + "\r\n\x1b[36m" + prefix + "\x1b[0m" + announcement + "\r\n" + after
		clean := filterLegacyStartupLog(redactDesktopLog(raw))
		want := before + "2026/09/18 10:00:01 ERROR status=403 dimensions=720x1280 token=[已隐藏]\r\n"
		if clean != want {
			t.Fatalf("startup display filter altered diagnostics or retained promotion:\n%q", clean)
		}
	}
}

func TestDesktopLogLegacyFilterLeavesUnrelatedLines(t *testing.T) {
	raw := "2026/09/18 title=微信视频号下载助手 v5.7.9\n" +
		"下载完成：项目地址 https://github.com/example/video，版本 v5.7.9 更新要点\n" +
		"微信视频号下载助手 v5.7.9\n" +
		"2026/09/18 ERROR failed to start\n" +
		"    • retry failed\n" +
		"项目地址：https://github.com/legacy/project\n" +
		"v5.7.9 更新要点：\n" +
		"    • user video title\n" +
		strings.Repeat("█", 70) + "\n"
	if got := filterLegacyStartupLog(raw); got != raw {
		t.Fatalf("standalone text, artwork or normal diagnostic was removed: %q", got)
	}
	// Even after a recognized header, only the five legacy release bullets are
	// announcements. A following error or list entry must stay visible.
	header := "微信视频号下载助手 v5.7.9\n项目地址：https://github.com/legacy/project\nv5.7.9 更新要点：\n"
	bullets := strings.Repeat("    • announcement\n", 5)
	after := "    • diagnostic after announcement\n2026/09/18 ERROR connection lost\n"
	if got := filterLegacyStartupLog(header + bullets + after); got != after {
		t.Fatalf("filter exceeded bounded announcement: %q", got)
	}
}

func TestDesktopLogsAPIFiltersDisplayWithoutChangingFile(t *testing.T) {
	d := testDesktop(t, 2025)
	path := filepath.Join(d.workDir, "desktop-backend.log")
	raw := "微信视频号下载助手 v5.7.9\n项目地址：https://github.com/legacy/project\nv5.7.9 更新要点：\n" +
		strings.Repeat("    • announcement\n", 5) + "\n2026/09/18 ERROR connection lost\nopaque " + d.backendToken + "\n"
	writeTestLog(t, path, raw)
	w := request(d, "GET", "/desktop/logs?source=backend", "", d.token)
	var result desktopLog
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil {
		t.Fatalf("log read failed: %d %s", w.Code, w.Body.String())
	}
	if result.Text != "2026/09/18 ERROR connection lost\nopaque [已隐藏]\n" {
		t.Fatalf("viewer did not filter promotion and redact credentials: %q", result.Text)
	}
	stored, err := os.ReadFile(path)
	if err != nil || string(stored) != raw {
		t.Fatalf("viewing logs changed the file: %v", err)
	}
}

func TestDesktopLogsAPIAuthenticationSourcesAndMissing(t *testing.T) {
	d := testDesktop(t, 2025)
	writeTestLog(t, filepath.Join(d.dataDir, "desktop.log"), "desktop ready\nopaque "+d.token+"\n")
	writeTestLog(t, filepath.Join(d.workDir, "desktop-backend.log"), "backend ready\nopaque "+d.backendToken+"\n")
	for _, source := range []string{"desktop", "backend"} {
		path := "/desktop/logs?source=" + source
		if got := request(d, "GET", path, "", "").Code; got != http.StatusForbidden {
			t.Fatalf("unauthenticated read: %d", got)
		}
		if got := request(d, "GET", path, "https://evil.example", d.token).Code; got != http.StatusForbidden {
			t.Fatalf("cross-origin read: %d", got)
		}
		for _, cookie := range []bool{false, true} {
			r := httptest.NewRequest(http.MethodGet, d.origin+path, nil)
			if cookie {
				r.AddCookie(&http.Cookie{Name: d.sessionCookieName(), Value: d.token})
			} else {
				r.Header.Set("X-Desktop-Token", d.token)
			}
			w := httptest.NewRecorder()
			d.ServeHTTP(w, r)
			var result desktopLog
			if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil {
				t.Fatalf("authorized log read failed: %d %s", w.Code, w.Body.String())
			}
			if result.Source != source || !result.Exists || !strings.Contains(result.Text, source+" ready") || strings.Contains(result.Text, d.token) || strings.Contains(result.Text, d.backendToken) {
				t.Fatalf("incorrect log or sensitive session data: %#v", result)
			}
			if w.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("log must not be cached")
			}
		}
	}
	for _, source := range []string{"../backend-token", "desktop.log", "C:/private.txt", "invalid"} {
		if got := request(d, "GET", "/desktop/logs?source="+source, "", d.token).Code; got != 400 {
			t.Fatalf("arbitrary source %q accepted: %d", source, got)
		}
	}
	empty := testDesktop(t, 2025)
	w := request(empty, "GET", "/desktop/logs", "", empty.token)
	var result desktopLog
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Source != "desktop" || result.Exists || result.Text != "" {
		t.Fatalf("missing API log is not an empty state: %d %s", w.Code, w.Body.String())
	}
}

func TestOpenLogsRequiresMutationAuthAndRejectsPaths(t *testing.T) {
	d := testDesktop(t, 2025)
	for _, body := range []string{`{"source":"../backend-token"}`, `{"path":"C:/private.txt"}`, `{"source":7}`, `{"source":"desktop"} {}`, strings.Repeat("x", 1025)} {
		r := httptest.NewRequest(http.MethodPost, d.origin+"/desktop/open-logs", strings.NewReader(body))
		r.Header.Set("X-Desktop-Token", d.token)
		w := httptest.NewRecorder()
		d.ServeHTTP(w, r)
		if w.Code != 400 {
			t.Fatalf("invalid open-logs body accepted: %d %s", w.Code, w.Body.String())
		}
	}
	for _, token := range []string{"", "wrong"} {
		r := httptest.NewRequest(http.MethodPost, d.origin+"/desktop/open-logs", strings.NewReader(`{"source":"desktop"}`))
		r.AddCookie(&http.Cookie{Name: d.sessionCookieName(), Value: d.token})
		r.Header.Set("X-Desktop-Token", token)
		w := httptest.NewRecorder()
		d.ServeHTTP(w, r)
		if w.Code != 403 {
			t.Fatal("opening a directory accepted cookie-only or invalid-token authorization")
		}
	}
	if got := request(d, "GET", "/desktop/open-logs", "", d.token).Code; got != 405 {
		t.Fatalf("directory mutation allowed GET: %d", got)
	}
}
