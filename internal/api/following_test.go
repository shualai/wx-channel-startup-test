package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"wx_channel/internal/websocket"
)

func TestFollowingListPreservesContactsCountAndOpaqueCursor(t *testing.T) {
	const cursor = "next%2Bcursor%2F%3D%252F"
	const upstream = `{"errCode":0,"errMsg":"ok","data":{"BaseResponse":{"Ret":0},"contactList":[{"username":"own-followed-author@finder","nickname":"关注的作者"}],"lastBuffer":"new+/=%2F","continueFlag":1,"followCount":237}}`
	service := &SearchService{callAPIContext: func(ctx context.Context, key string, body interface{}, timeout time.Duration) ([]byte, error) {
		if key != "key:channels:follow_list" {
			t.Fatalf("unexpected key %q", key)
		}
		if req, ok := body.(FollowingListRequest); !ok || req.NextMarker != cursor {
			t.Fatalf("cursor changed or username forwarded: %#v", body)
		}
		return []byte(upstream), nil
	}}
	mux := http.NewServeMux()
	service.RegisterRoutes(mux)
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/channels/follow/list", strings.NewReader(`{"next_marker":"`+cursor+`","username":"not-the-current-account"}`))
	mux.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	var result struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if string(result.Data) != upstream {
		t.Fatalf("following response changed: %s", result.Data)
	}
}

func TestFollowingListDoesNotPresentFailureAsEmptyFollowing(t *testing.T) {
	for _, tc := range []struct {
		name   string
		data   string
		err    error
		status int
	}{
		{"no page", "", websocket.ErrNoReadyClient, 503},
		{"unsupported", "", errors.New("API error (code=501): unsupported"), 501},
		{"timeout", "", websocket.ErrRequestTimeout, 504},
		{"upstream rejected", `{"errCode":-1,"errMsg":"login required"}`, nil, 502},
		{"base rejected", `{"errCode":0,"data":{"BaseResponse":{"Ret":-1},"contactList":[]}}`, nil, 502},
		{"feed is not contacts", `{"errCode":0,"data":{"objectList":[]}}`, nil, 502},
		{"unknown data", `{}`, nil, 502},
		{"malformed contacts", `{"errCode":0,"data":{"contactList":{},"followCount":0}}`, nil, 502},
		{"empty following", `{"errCode":0,"data":{"contactList":[],"followCount":0,"continueFlag":0}}`, nil, 200},
		{"omitted protobuf empty array", `{"errCode":0,"data":{"followCount":0,"continueFlag":0}}`, nil, 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			service := &SearchService{callAPI: func(string, interface{}, time.Duration) ([]byte, error) { return []byte(tc.data), tc.err }}
			recorder := httptest.NewRecorder()
			service.GetFollowingList(recorder, httptest.NewRequest(http.MethodGet, "/api/channels/follow/list", nil))
			if recorder.Code != tc.status {
				t.Fatalf("status=%d want=%d body=%s", recorder.Code, tc.status, recorder.Body.String())
			}
		})
	}
}

func TestFollowingAvailabilityRequiresActualMethodOnFreshPage(t *testing.T) {
	for _, tc := range []struct {
		name    string
		clients []websocket.ClientStatus
		status  int
	}{
		{"disconnected", nil, 503},
		{"still initializing", []websocket.ClientStatus{{Fresh: true}}, 503},
		{"search only", []websocket.ClientStatus{{Fresh: true, APIReady: true, Methods: map[string]bool{"finderSearch": true}}}, 501},
		{"stale following", []websocket.ClientStatus{{APIReady: true, Methods: map[string]bool{"finderGetFollowList": true}}}, 503},
		{"real following", []websocket.ClientStatus{{Fresh: true, APIReady: true, Methods: map[string]bool{"finderGetFollowList": true}}}, 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status, _ := followingAvailability(tc.clients)
			if status != tc.status {
				t.Fatalf("status=%d want=%d", status, tc.status)
			}
		})
	}
}
