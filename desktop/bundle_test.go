package main

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func testBundle(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buffer bytes.Buffer
	w := zip.NewWriter(&buffer)
	for name, data := range files {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write([]byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func TestSingleFileColdStartReuseRepairAndVersionIsolation(t *testing.T) {
	data := t.TempDir()
	settings := filepath.Join(data, "settings.json")
	if err := os.WriteFile(settings, []byte("keep-user-settings"), 0600); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{"wx_channel.exe": "backend-one", "web/studio.html": "html", "web/studio-assets/app-hash.js": "script"}
	payload := testBundle(t, files)
	first, err := prepareBundledAssets(data, payload)
	if err != nil {
		t.Fatal(err)
	}
	again, err := prepareBundledAssets(data, payload)
	if err != nil || again != first {
		t.Fatalf("valid cache not reused: %v", err)
	}
	if err := os.WriteFile(first.Backend, []byte("backend-bad"), 0700); err != nil {
		t.Fatal(err)
	}
	repaired, err := prepareBundledAssets(data, payload)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(repaired.Backend)
	if string(got) != "backend-one" {
		t.Fatal("damaged cached backend was used")
	}
	again, err = prepareBundledAssets(data, payload)
	if err != nil || again != repaired {
		t.Fatalf("repaired cache not reused: %v", err)
	}
	files["wx_channel.exe"] = "backend-two"
	newer, err := prepareBundledAssets(data, testBundle(t, files))
	if err != nil || newer.Backend == repaired.Backend {
		t.Fatalf("versions share mutable files: %v", err)
	}
	previous, _ := os.ReadFile(repaired.Backend)
	if string(previous) != "backend-one" {
		t.Fatal("an update changed the older backend")
	}
	kept, _ := os.ReadFile(settings)
	if string(kept) != "keep-user-settings" {
		t.Fatal("user settings were modified")
	}
}

func TestSingleFileRejectsEscapingPathsAndIncompletePayload(t *testing.T) {
	for _, bad := range []string{"../escaped", "web/../../escaped", "web\\escaped", "/absolute", "web/C:stream", "web/space ", "web/FILE.js"} {
		t.Run(bad, func(t *testing.T) {
			files := map[string]string{"wx_channel.exe": "exe", "web/studio.html": "html", "web/file.js": "js", bad: "bad"}
			if _, err := prepareBundledAssets(t.TempDir(), testBundle(t, files)); err == nil {
				t.Fatal("unsafe or aliased bundle path accepted")
			}
		})
	}
	if _, err := prepareBundledAssets(t.TempDir(), testBundle(t, map[string]string{"web/studio.html": "html"})); err == nil {
		t.Fatal("missing backend accepted")
	}
	if _, err := prepareBundledAssets(t.TempDir(), []byte("damaged zip")); err == nil {
		t.Fatal("damaged archive accepted")
	}
}

func TestSingleFileConcurrentStartsOnlyUseCompleteAssets(t *testing.T) {
	data := t.TempDir()
	payload := testBundle(t, map[string]string{"wx_channel.exe": "exe", "web/studio.html": "html"})
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			assets, err := prepareBundledAssets(data, payload)
			if err != nil {
				t.Error(err)
				return
			}
			body, err := os.ReadFile(filepath.Join(assets.WebRoot, "studio.html"))
			if err != nil || string(body) != "html" {
				t.Error("incomplete assets exposed")
			}
		}()
	}
	wg.Wait()
}
