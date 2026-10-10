package services

import (
	"errors"
	"net/http"
	"testing"

	"wx_channel/internal/version"
)

type rejectUpdateTransport struct {
	calls int
}

func (transport *rejectUpdateTransport) RoundTrip(*http.Request) (*http.Response, error) {
	transport.calls++
	return nil, errors.New("network access is forbidden during local version checks")
}

func TestCheckUpdateReportsDisabledWithoutNetwork(t *testing.T) {
	transport := &rejectUpdateTransport{}
	previous := http.DefaultTransport
	http.DefaultTransport = transport
	t.Cleanup(func() { http.DefaultTransport = previous })

	result, err := NewVersionService().CheckUpdate()
	if err != nil {
		t.Fatal(err)
	}
	if transport.calls != 0 {
		t.Fatalf("local version check made %d network requests", transport.calls)
	}
	if result.CurrentVersion != version.Current {
		t.Fatalf("current version = %q, want %q", result.CurrentVersion, version.Current)
	}
	if result.UpdateEnabled || result.HasUpdate || result.UpdateDisabledReason == "" {
		t.Fatalf("update check must explicitly report disabled updates: %+v", result)
	}
	// An unchecked release must not be presented as the latest version, and
	// callers must never receive a download link for a replacement backend.
	if result.LatestVersion != "" || result.DownloadURL != "" || result.ReleaseNotes != "" || result.PublishedAt != "" {
		t.Fatalf("disabled update check returned remote release details: %+v", result)
	}
}
