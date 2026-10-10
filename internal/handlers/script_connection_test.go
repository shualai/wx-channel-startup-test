package handlers

import (
	"encoding/json"
	"strings"
	"testing"

	"wx_channel/internal/config"
)

func TestChannelConnectionScriptCarriesAuthAndConfiguredPort(t *testing.T) {
	cfg := &config.Config{SecretToken: "session-token", Port: 2345}
	script := buildChannelConnectionScript(cfg)
	for _, required := range []string{`window.__WX_LOCAL_TOKEN__=config.token`, `window.__WX_API_PORT__=config.wsPort`, `"token":"session-token"`, `"wsPort":2346`} {
		if !strings.Contains(script, required) {
			t.Fatalf("connection bootstrap missing %q", required)
		}
	}
}

func TestChannelConnectionScriptEscapesHTMLAndSupportsLegacyDefaults(t *testing.T) {
	token := `</script><script>alert("injected")</script>`
	script := buildChannelConnectionScript(&config.Config{SecretToken: token})
	if strings.Count(script, "</script>") != 1 || strings.Contains(script, token) {
		t.Fatal("connection token can escape its script element")
	}
	encoded, _ := json.Marshal(token)
	if !strings.Contains(script, string(encoded)) || !strings.Contains(script, `"wsPort":2026`) {
		t.Fatal("token escaping changed the value or lost default port")
	}
	if defaults := buildChannelConnectionScript(nil); !strings.Contains(defaults, `"token":""`) || !strings.Contains(defaults, `"wsPort":2026`) {
		t.Fatal("legacy non-authenticated configuration is not supported")
	}
}
