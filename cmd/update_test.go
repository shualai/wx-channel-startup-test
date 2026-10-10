package cmd

import (
	"bytes"
	"errors"
	"net/http"
	"strings"
	"testing"

	"wx_channel/internal/version"
)

type rejectUpdateTransport struct {
	calls int
}

func (transport *rejectUpdateTransport) RoundTrip(*http.Request) (*http.Response, error) {
	transport.calls++
	return nil, errors.New("network access is forbidden during local update commands")
}

func TestUpdateCommandDoesNotContactReleaseServer(t *testing.T) {
	transport := &rejectUpdateTransport{}
	previousTransport := http.DefaultTransport
	http.DefaultTransport = transport
	t.Cleanup(func() { http.DefaultTransport = previousTransport })

	var output bytes.Buffer
	previousOutput := updateCmd.OutOrStdout()
	updateCmd.SetOut(&output)
	t.Cleanup(func() { updateCmd.SetOut(previousOutput) })
	updateCmd.Run(updateCmd, nil)

	if transport.calls != 0 {
		t.Fatalf("update command made %d network requests", transport.calls)
	}
	if !strings.Contains(output.String(), version.UpdateDisabledReason) {
		t.Fatalf("update command did not explain how to update the workbench: %q", output.String())
	}
}

func TestVersionCommandIdentifiesWorkbenchMaintainer(t *testing.T) {
	var output bytes.Buffer
	previousOutput := versionCmd.OutOrStdout()
	versionCmd.SetOut(&output)
	t.Cleanup(func() { versionCmd.SetOut(previousOutput) })
	versionCmd.Run(versionCmd, nil)

	if !strings.Contains(output.String(), version.Current) || !strings.Contains(output.String(), version.Author) {
		t.Fatalf("version command did not identify this distribution: %q", output.String())
	}
}
