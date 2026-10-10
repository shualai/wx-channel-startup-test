package main

import (
	"os"
	"path/filepath"
)

// Packaged launchers use their adjacent web directory. Source checkouts use
// frontend/dist and never silently fall back to the old project's web console.
func defaultDesktopWebRoot(executableDir, workingDir string) string {
	packaged := filepath.Join(executableDir, "web")
	localFrontend := filepath.Join(executableDir, "frontend")
	if hasDesktopFile(filepath.Join(localFrontend, "package.json")) {
		return filepath.Join(localFrontend, "dist")
	}
	if hasDesktopFile(filepath.Join(packaged, "studio.html")) {
		return packaged
	}
	for _, parent := range []string{executableDir, filepath.Dir(executableDir), workingDir, filepath.Dir(workingDir)} {
		frontend := filepath.Join(parent, "frontend")
		if hasDesktopFile(filepath.Join(frontend, "package.json")) {
			return filepath.Join(frontend, "dist")
		}
	}
	return packaged
}

func hasDesktopFile(name string) bool {
	info, err := os.Stat(name)
	return err == nil && !info.IsDir()
}
