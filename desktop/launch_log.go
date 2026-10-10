package main

import (
	"fmt"
	"os"
	"path/filepath"
)

// Open diagnostics before extracting the bundle or validating its resources.
// Keep one previous startup log rather than silently growing without a limit.
func openStartupLog(dataDir string) (*os.File, error) {
	path := filepath.Join(dataDir, "desktop.log")
	err := os.MkdirAll(dataDir, 0700)
	if err == nil {
		if info, statErr := os.Stat(path); statErr == nil && info.Size() >= 10<<20 {
			_ = os.Remove(path + ".previous")
			_ = os.Rename(path, path+".previous")
		}
		var f *os.File
		f, err = os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
		if err == nil {
			return f, nil
		}
	}
	// Even a denied data directory must leave evidence outside that directory.
	fallback, fallbackErr := os.CreateTemp("", "WxChannelStudio-startup-*.log")
	if fallbackErr != nil {
		return nil, fmt.Errorf("无法写入诊断日志：%w；临时目录也不可写：%v", err, fallbackErr)
	}
	fmt.Fprintf(fallback, "[LOG_DIRECTORY_FAILED] path=%q error=%v\n", path, err)
	return fallback, nil
}
