package api

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"wx_channel/internal/websocket"
)

func TestRefreshableChannelPageRejectsUnrelatedClients(t *testing.T) {
	for _, tc := range []struct {
		name, href, path string
		want             bool
	}{
		{"stale home", "https://channels.weixin.qq.com/web/pages/home", "/web/pages/home", true},
		{"feed with query", "https://channels.weixin.qq.com/web/pages/feed?id=123", "/web/pages/feed", true},
		{"profile", "https://channels.weixin.qq.com/web/pages/profile", "/web/pages/profile", true},
		{"likes", "https://channels.weixin.qq.com/web/pages/account/like", "/web/pages/account/like", true},
		{"unknown path", "https://channels.weixin.qq.com/web/pages/unknown", "/web/pages/unknown", false},
		{"other host", "https://example.com/web/pages/home", "/web/pages/home", false},
		{"deceptive suffix", "https://channels.weixin.qq.com.example.com/web/pages/home", "/web/pages/home", false},
		{"http", "http://channels.weixin.qq.com/web/pages/home", "/web/pages/home", false},
		{"unrelated port", "https://channels.weixin.qq.com:2025/web/pages/home", "/web/pages/home", false},
		{"userinfo", "https://someone@channels.weixin.qq.com/web/pages/home", "/web/pages/home", false},
		{"mismatched path", "https://channels.weixin.qq.com/web/pages/home", "/web/pages/feed", false},
		{"missing url", "", "/web/pages/home", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Both flags remain false: recovery must also reach stale pages.
			client := websocket.ClientStatus{Href: tc.href, PagePath: tc.path}
			if got := isRefreshableChannelPage(client); got != tc.want {
				t.Fatalf("allowed=%v want=%v", got, tc.want)
			}
		})
	}
}

func TestChannelPageRefreshQueuesOnlyReloadWithDesktopReason(t *testing.T) {
	wantErr := errors.New("socket unavailable")
	err := requestChannelPageRefresh(func(predicate func(websocket.ClientStatus) bool, action string, payload interface{}) error {
		if action != "channel_reload" {
			t.Fatalf("action=%q", action)
		}
		body, ok := payload.(map[string]string)
		if !ok || body["reason"] != "desktop_request" || len(body) != 1 {
			t.Fatalf("payload=%#v", payload)
		}
		if !predicate(websocket.ClientStatus{Href: "https://channels.weixin.qq.com/web/pages/home", PagePath: "/web/pages/home"}) {
			t.Fatal("inactive connected home page must be eligible")
		}
		if predicate(websocket.ClientStatus{Href: "https://example.com/web/pages/home", PagePath: "/web/pages/home"}) {
			t.Fatal("unrelated page must not receive reload")
		}
		return wantErr
	})
	if !errors.Is(err, wantErr) {
		t.Fatalf("send error not preserved: %v", err)
	}
}

func TestRefreshChannelPageRequiresPostAndConnectedPage(t *testing.T) {
	for _, tc := range []struct {
		method string
		hub    *websocket.Hub
		status int
	}{
		{http.MethodGet, nil, http.StatusMethodNotAllowed},
		{http.MethodPost, nil, http.StatusServiceUnavailable},
		{http.MethodPost, websocket.NewHub(), http.StatusServiceUnavailable},
	} {
		service := &SearchService{hub: tc.hub}
		mux := http.NewServeMux()
		service.RegisterRoutes(mux)
		recorder := httptest.NewRecorder()
		mux.ServeHTTP(recorder, httptest.NewRequest(tc.method, "/api/channels/page/refresh", nil))
		if recorder.Code != tc.status {
			t.Fatalf("method=%s status=%d want=%d body=%s", tc.method, recorder.Code, tc.status, recorder.Body.String())
		}
	}
}
