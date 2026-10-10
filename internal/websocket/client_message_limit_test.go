package websocket

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	ws "github.com/coder/websocket"
	json "github.com/json-iterator/go"
)

// Exercise the real WebSocket reader and response dispatcher without starting
// the application, its proxy, or an injected WeChat page.
func newMessageLimitTestConnection(t *testing.T) (*ws.Conn, *Hub) {
	t.Helper()
	hub := NewHub()
	hub.unregister = make(chan *Client, 1)
	readDone := make(chan struct{})
	writeDone := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := ws.Accept(w, r, nil)
		if err != nil {
			t.Errorf("accept WebSocket: %v", err)
			return
		}
		client := NewClientWithAddr(conn, hub, r.RemoteAddr)
		go func() {
			defer close(writeDone)
			client.WritePump()
		}()
		go func() {
			defer close(readDone)
			client.ReadPump()
		}()
	}))
	t.Cleanup(server.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	peer, _, err := ws.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil {
		t.Fatalf("dial WebSocket: %v", err)
	}
	t.Cleanup(func() {
		_ = peer.CloseNow()
		for _, done := range []<-chan struct{}{readDone, writeDone} {
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Error("WebSocket pump did not stop")
			}
		}
	})
	return peer, hub
}

func TestReadPumpAcceptsLargeAPIResponseAndKeepsHeartbeatAlive(t *testing.T) {
	peer, hub := newMessageLimitTestConnection(t)
	response := make(chan APICallResponse, 1)
	hub.requestsMu.Lock()
	hub.requests["large-search"] = response
	hub.requestsMu.Unlock()
	data := json.RawMessage(`{"items":"` + strings.Repeat("x", 2*1024*1024) + `"}`)
	body, err := json.Marshal(APICallResponse{ID: "large-search", Data: data})
	if err != nil {
		t.Fatal(err)
	}
	message, err := json.Marshal(WSMessage{Type: WSMessageTypeAPIResponse, Data: body})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := peer.Write(ctx, ws.MessageText, message); err != nil {
		t.Fatalf("write response larger than 1 MiB: %v", err)
	}
	select {
	case got := <-response:
		if string(got.Data) != string(data) || got.ID != "large-search" {
			t.Fatal("large response was not delivered intact")
		}
	case <-ctx.Done():
		t.Fatal("large response was not dispatched")
	}
	if err := peer.Write(ctx, ws.MessageText, []byte(`{"type":"ping"}`)); err != nil {
		t.Fatalf("heartbeat after large response: %v", err)
	}
	_, reply, err := peer.Read(ctx)
	if err != nil {
		t.Fatalf("read heartbeat reply: %v", err)
	}
	var pong WSMessage
	if err := json.Unmarshal(reply, &pong); err != nil || pong.Type != WSMessageTypePong {
		t.Fatalf("heartbeat reply = %q, error = %v", reply, err)
	}
}

func TestReadPumpStillRejectsMessagesAboveBoundedLimit(t *testing.T) {
	peer, _ := newMessageLimitTestConnection(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	message := []byte(`{"type":"api_response","data":{"id":"too-large","data":"` +
		strings.Repeat("x", maxIncomingMessageBytes) + `"}}`)
	// The close frame may arrive while the oversized write is still completing.
	_ = peer.Write(ctx, ws.MessageText, message)
	_, _, err := peer.Read(ctx)
	if ws.CloseStatus(err) != ws.StatusMessageTooBig {
		t.Fatalf("oversized message error = %v, want close code %d", err, ws.StatusMessageTooBig)
	}
}

func TestFollowingCapabilityRequiresExposedMethod(t *testing.T) {
	client, cancel := newTestAPIClient("following")
	defer cancel()
	if client.SupportsKey("key:channels:follow_list") || client.Status().SupportsFollowing {
		t.Fatal("following support must be false without the API method")
	}
	client.methods["finderGetFollowList"] = true
	if !client.SupportsKey("key:channels:follow_list") || !client.Status().SupportsFollowing {
		t.Fatal("following support must be true when the API is ready and exposed")
	}
	if !isRetryableAPICallKey("key:channels:follow_list") {
		t.Fatal("read-only following queries should allow disconnect failover")
	}
}
