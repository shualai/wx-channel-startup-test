package main

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func hostTestOptions(t *testing.T) desktopHostOptions {
	t.Helper()
	return desktopHostOptions{Backend: filepath.Join(t.TempDir(), "missing.exe"), WebRoot: copyStartupFixture(t), DataDir: t.TempDir(), BackendPort: 2025, NoBrowser: true, Addresses: []string{"127.0.0.1:0", "127.0.0.1:0"}}
}

func TestDesktopHostRecoversOnAnotherPortBeforeOpeningAnyWindow(t *testing.T) {
	options := hostTestOptions(t)
	var origins []string
	host, err := startDesktopHostWithCheck(context.Background(), options, func(ctx context.Context, origin string) error {
		origins = append(origins, origin)
		if len(origins) == 1 {
			return &startupNetworkError{Address: strings.TrimPrefix(origin, "http://"), Resource: "/studio", Attempts: 3, Err: io.EOF}
		}
		return checkDesktopUI(ctx, origin)
	})
	if err != nil {
		t.Fatal(err)
	}
	defer host.close()
	if len(origins) != 2 || host.origin != origins[1] {
		t.Fatalf("did not recover on the next listener: %v", origins)
	}
	if host.app.origin != host.origin || host.app.host != host.listener.Addr().String() {
		t.Fatal("security origin retained the failed listener")
	}
	if host.app.child != nil || host.app.starting {
		t.Fatal("startup recovery ran a backend")
	}
	if _, err := os.Stat(host.app.workDir); !os.IsNotExist(err) {
		t.Fatal("startup recovery created backend work files")
	}
}

func TestDesktopHostDoesNotRetryBrokenWebAssets(t *testing.T) {
	options := hostTestOptions(t)
	if err := os.Remove(filepath.Join(options.WebRoot, "studio-assets", "studio-A1b2c3.js")); err != nil {
		t.Fatal(err)
	}
	attempts := 0
	host, err := startDesktopHostWithCheck(context.Background(), options, func(ctx context.Context, origin string) error { attempts++; return checkDesktopUI(ctx, origin) })
	if host != nil || err == nil || !strings.Contains(err.Error(), "HTTP 404") || attempts != 1 {
		t.Fatalf("broken assets should not be hidden by a port retry: %d %v", attempts, err)
	}
}

func TestDesktopHostSkipsOccupiedPortWithoutUsingOtherServer(t *testing.T) {
	occupied, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer occupied.Close()
	options := hostTestOptions(t)
	options.Addresses[0] = occupied.Addr().String()
	host, err := startDesktopHost(context.Background(), options)
	if err != nil {
		t.Fatal(err)
	}
	defer host.close()
	if host.listener.Addr().String() == occupied.Addr().String() {
		t.Fatal("reused another process's port")
	}
}

func TestDesktopPortRecoveryHonorsExplicitPortsAndAvoidsBackend(t *testing.T) {
	for _, tc := range []struct {
		address  string
		explicit bool
		backend  int
		want     []string
	}{
		{"127.0.0.1:0", false, 2025, []string{"127.0.0.1:0", "127.0.0.1:17625", "127.0.0.1:17626"}},
		{"127.0.0.1:0", false, 17625, []string{"127.0.0.1:0", "127.0.0.1:17627", "127.0.0.1:17628"}},
		{"127.0.0.1:0", true, 2025, []string{"127.0.0.1:0"}},
		{"127.0.0.1:17825", false, 2025, []string{"127.0.0.1:17825"}},
	} {
		if got := desktopListenAddresses(tc.address, tc.explicit, tc.backend); !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("got %v want %v", got, tc.want)
		}
	}
}

func TestDesktopHostDeadlineStopsRecovery(t *testing.T) {
	options := hostTestOptions(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	attempts := 0
	host, err := startDesktopHostWithCheck(ctx, options, func(ctx context.Context, _ string) error { attempts++; <-ctx.Done(); return ctx.Err() })
	if host != nil || !errors.Is(err, context.DeadlineExceeded) || attempts != 1 {
		t.Fatalf("deadline ignored: %d %v", attempts, err)
	}
}

func TestDesktopHostDoesNotListenOnLAN(t *testing.T) {
	options := hostTestOptions(t)
	options.Addresses = []string{"0.0.0.0:0"}
	if host, err := startDesktopHost(context.Background(), options); host != nil || err == nil {
		t.Fatal("non-loopback listener accepted")
	}
}
