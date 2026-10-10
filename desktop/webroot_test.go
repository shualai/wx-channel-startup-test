package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultDesktopWebRootUsesPackageOrVueSourceOnly(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source")
	frontend := filepath.Join(source, "frontend")
	packaged := filepath.Join(root, "package")
	for _, name := range []string{filepath.Join(frontend, "package.json"), filepath.Join(source, "web", "studio.html"), filepath.Join(packaged, "web", "studio.html")} {
		if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, test := range []struct{ name, exe, cwd, want string }{
		{"packaged launcher independent of source working directory", packaged, source, filepath.Join(packaged, "web")},
		{"source root ignores old web directory", source, source, filepath.Join(frontend, "dist")},
		{"go run from desktop", filepath.Join(root, "go-build"), filepath.Join(source, "desktop"), filepath.Join(frontend, "dist")},
		{"go run from source root", filepath.Join(root, "go-build"), source, filepath.Join(frontend, "dist")},
		{"missing package reports expected location", filepath.Join(root, "missing"), root, filepath.Join(root, "missing", "web")},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := defaultDesktopWebRoot(test.exe, test.cwd); got != test.want {
				t.Fatalf("got %q, want %q", got, test.want)
			}
		})
	}
}
