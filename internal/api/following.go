package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"wx_channel/internal/response"
	"wx_channel/internal/websocket"
)

// FollowingListRequest only accepts a cursor. The authenticated account is
// resolved inside the connected WeChat page, never from a caller-supplied ID.
type FollowingListRequest struct {
	NextMarker string `json:"next_marker"`
}

// GetFollowingList returns the actual following contacts, not authors sampled
// from the following feed. Preserve WeChat's lastBuffer/continueFlag/followCount.
func (s *SearchService) GetFollowingList(w http.ResponseWriter, r *http.Request) {
	var req FollowingListRequest
	switch r.Method {
	case http.MethodGet:
		req.NextMarker = r.URL.Query().Get("next_marker")
	case http.MethodPost:
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 128*1024)).Decode(&req); err != nil {
			response.ErrorWithStatus(w, http.StatusBadRequest, 400, "关注列表请求格式不正确")
			return
		}
	default:
		w.Header().Set("Allow", "GET, POST")
		response.ErrorWithStatus(w, http.StatusMethodNotAllowed, 405, "关注列表仅支持 GET 或 POST")
		return
	}
	if len(req.NextMarker) > 64*1024 {
		response.ErrorWithStatus(w, http.StatusBadRequest, 400, "关注列表分页标记过长")
		return
	}

	if s.hub != nil {
		status, message := followingAvailability(s.hub.ClientStatuses())
		if status != http.StatusOK {
			response.ErrorWithStatus(w, status, status, message)
			return
		}
	}
	// next_marker follows the existing browser-API contract: transport unchanged,
	// decode once in the injected JavaScript before passing it as lastBuffer.
	data, err := s.callAPIWithContext(r.Context(), "key:channels:follow_list", req, 20*time.Second)
	if err != nil {
		status := http.StatusBadGateway
		switch {
		case isClientUnavailableError(err), strings.Contains(err.Error(), "code=503"):
			status = http.StatusServiceUnavailable
		case strings.Contains(err.Error(), "code=501"):
			status = http.StatusNotImplemented
		case errors.Is(err, websocket.ErrRequestTimeout):
			status = http.StatusGatewayTimeout
		}
		response.ErrorWithStatus(w, status, status, "读取微信关注列表失败："+err.Error())
		return
	}

	var envelope struct {
		ErrCode *int                       `json:"errCode"`
		ErrMsg  string                     `json:"errMsg"`
		Data    map[string]json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(data, &envelope); err != nil || envelope.ErrCode == nil {
		response.ErrorWithStatus(w, http.StatusBadGateway, 502, "微信未返回有效的关注列表响应")
		return
	}
	if *envelope.ErrCode != 0 {
		status := http.StatusBadGateway
		if *envelope.ErrCode == 501 || *envelope.ErrCode == 503 {
			status = *envelope.ErrCode
		}
		response.ErrorWithStatus(w, status, status, "读取微信关注列表失败："+envelope.ErrMsg)
		return
	}
	var base struct {
		Ret int `json:"Ret"`
	}
	if raw, ok := envelope.Data["BaseResponse"]; ok {
		if err := json.Unmarshal(raw, &base); err != nil || base.Ret != 0 {
			response.ErrorWithStatus(w, http.StatusBadGateway, 502, "微信拒绝了关注列表请求，请确认微信登录状态")
			return
		}
	}
	contacts, present := envelope.Data["contactList"]
	var list []json.RawMessage
	if present && strings.TrimSpace(string(contacts)) != "null" {
		if json.Unmarshal(contacts, &list) != nil {
			response.ErrorWithStatus(w, http.StatusBadGateway, 502, "微信关注作者列表格式不正确")
			return
		}
	} else {
		// Some protobuf clients omit empty repeated fields. An explicit count of
		// zero is sufficient evidence for an empty list; a missing list alone is not.
		var count *int
		if err := json.Unmarshal(envelope.Data["followCount"], &count); err != nil || count == nil || *count != 0 {
			response.ErrorWithStatus(w, http.StatusBadGateway, 502, "微信响应缺少关注作者列表，未将它当作空列表")
			return
		}
	}
	response.Success(w, json.RawMessage(data))
}

func followingAvailability(clients []websocket.ClientStatus) (int, string) {
	readyPage := false
	for _, client := range clients {
		if !client.Fresh || !client.APIReady {
			continue
		}
		readyPage = true
		if client.Methods["finderGetFollowList"] {
			return http.StatusOK, ""
		}
	}
	if readyPage {
		return http.StatusNotImplemented, "当前视频号页面未提供关注列表能力，请使用支持该功能的电脑版微信页面"
	}
	return http.StatusServiceUnavailable, "微信视频号页面尚未连接就绪，暂时无法读取关注作者"
}
