package config

import (
	"path/filepath"
	"testing"
)

func TestStateDirectoryFollowsDownloadsUnlessExplicitlyPinned(t *testing.T) {
	initial := t.TempDir()
	next := t.TempDir()
	cfg := &Config{DownloadsDir: initial}
	if got, err := cfg.GetResolvedStateDir(); err != nil || got != initial {
		t.Fatalf("legacy default changed: %q %v", got, err)
	}
	cfg.StateDir = initial
	cfg.DownloadsDir = next
	if got, err := cfg.GetResolvedStateDir(); err != nil || got != initial {
		t.Fatalf("records moved with media destination: %q %v", got, err)
	}
	if got, err := cfg.GetResolvedDownloadsDir(); err != nil || got != next {
		t.Fatalf("media destination not applied: %q %v", got, err)
	}
	cfg.StateDir = "relative-state"
	if got, err := cfg.GetResolvedStateDir(); err != nil || !filepath.IsAbs(got) || filepath.Base(got) != "relative-state" {
		t.Fatalf("relative state directory did not resolve: %q %v", got, err)
	}
}
