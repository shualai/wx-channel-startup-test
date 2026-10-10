package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
)

func TestBackendTokenPersistsWhileDesktopSessionRotates(t *testing.T) {
	d := testDesktop(t, 2025)
	restarted, err := newDesktop(d.backendPath, d.webRoot, d.dataDir, d.port, d.origin)
	if err != nil {
		t.Fatal(err)
	}
	if restarted.backendToken != d.backendToken || restarted.token == d.token || restarted.token == restarted.backendToken {
		t.Fatal("backend token must persist while the separate desktop session token rotates")
	}
	for _, path := range []string{"/desktop/session", "/desktop/status"} {
		if strings.Contains(request(restarted, "GET", path, "", "").Body.String(), d.backendToken) {
			t.Fatalf("backend token exposed through %s", path)
		}
	}
	info, err := os.Stat(filepath.Join(d.dataDir, backendTokenFile))
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
		t.Fatalf("token file permissions: %o", info.Mode().Perm())
	}
}

func TestBackendTokenConcurrentCreation(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "data")
	const callers = 24
	tokens := make([]string, callers)
	errs := make([]error, callers)
	var wg sync.WaitGroup
	for i := range callers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			tokens[i], errs[i] = loadBackendToken(dataDir)
		}()
	}
	wg.Wait()
	for i := range callers {
		if errs[i] != nil {
			t.Fatalf("caller %d: %v", i, errs[i])
		}
		if len(tokens[i]) != 64 || tokens[i] != tokens[0] {
			t.Fatalf("caller %d did not receive the same complete key", i)
		}
	}
	files, err := os.ReadDir(dataDir)
	if err != nil || len(files) != 1 || files[0].Name() != backendTokenFile {
		t.Fatalf("temporary key files left behind: %v, %v", files, err)
	}
}

func TestCorruptBackendTokenIsNeverReplaced(t *testing.T) {
	for _, content := range []string{"", "partial", strings.Repeat("g", 64), strings.Repeat("a", 62), strings.Repeat("a", 300)} {
		t.Run("length_"+strconv.Itoa(len(content)), func(t *testing.T) {
			dataDir := t.TempDir()
			path := filepath.Join(dataDir, backendTokenFile)
			if err := os.WriteFile(path, []byte(content), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := loadBackendToken(dataDir); err == nil || !strings.Contains(err.Error(), "不会自动覆盖") {
				t.Fatalf("expected a clear corruption error, got %v", err)
			}
			after, err := os.ReadFile(path)
			if err != nil || string(after) != content {
				t.Fatal("existing token file was modified")
			}
		})
	}
}

func TestExistingMigratedBackendTokenIsReused(t *testing.T) {
	dataDir := t.TempDir()
	token := strings.Repeat("ab", 32)
	if err := os.WriteFile(filepath.Join(dataDir, backendTokenFile), []byte(token+"\r\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := loadBackendToken(dataDir); err != nil || got != token {
		t.Fatalf("existing migrated key was not reused: %v", err)
	}
}
