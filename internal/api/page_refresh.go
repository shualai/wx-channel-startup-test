package api

import (
	"net/http"
	"net/url"
	"strings"

	"wx_channel/internal/response"
	"wx_channel/internal/websocket"
)

// RefreshChannelPage queues a user-requested reload for one connected WeChat
// page. A queued command does not prove the page refreshed or reconnected.
func (s *SearchService) RefreshChannelPage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		response.ErrorWithStatus(w, http.StatusMethodNotAllowed, 405, "刷新微信连接仅支持 POST")
		return
	}
	if s.hub == nil {
		response.ErrorWithStatus(w, http.StatusServiceUnavailable, 503, "没有可接收刷新指令的微信视频号页面")
		return
	}
	if err := requestChannelPageRefresh(s.hub.SendCommandToMatchingClient); err != nil {
		response.ErrorWithStatus(w, http.StatusServiceUnavailable, 503, "微信视频号页面未连接，暂时无法发送刷新指令")
		return
	}
	response.SuccessWithStatus(w, http.StatusAccepted, map[string]interface{}{
		"accepted": true,
		"message":  "刷新请求已发送，正在等待微信页面重新连接",
	})
}

func requestChannelPageRefresh(send func(func(websocket.ClientStatus) bool, string, interface{}) error) error {
	return send(isRefreshableChannelPage, "channel_reload", map[string]string{"reason": "desktop_request"})
}

func isRefreshableChannelPage(client websocket.ClientStatus) bool {
	// An inactive page is precisely what this recovery action is for. The hub
	// checks the socket is open; do not require freshness or API readiness here.
	parsed, err := url.Parse(client.Href)
	if err != nil || parsed.Scheme != "https" || parsed.User != nil || !strings.EqualFold(parsed.Hostname(), "channels.weixin.qq.com") {
		return false
	}
	if parsed.Port() != "" && parsed.Port() != "443" {
		return false
	}
	if parsed.Path != client.PagePath {
		return false
	}
	switch parsed.Path {
	case "/web/pages/home", "/web/pages/feed", "/web/pages/profile", "/web/pages/account/like":
		return true
	default:
		return false
	}
}
