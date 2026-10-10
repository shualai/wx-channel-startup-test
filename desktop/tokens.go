package main

import (
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const backendTokenFile = "backend-token"

func readBackendToken(path string) (string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() > 256 {
		return "", fmt.Errorf("后台连接令牌文件无效：%s；请检查文件，程序不会自动覆盖", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	token := strings.TrimSpace(string(data))
	decoded, err := hex.DecodeString(token)
	if err != nil || len(decoded) != 32 {
		return "", fmt.Errorf("后台连接令牌文件损坏：%s；请检查文件，程序不会自动覆盖", path)
	}
	return token, nil
}

// Keep this key stable so already-open WeChat pages can authenticate after a
// desktop restart. The short-lived UI session key remains separate.
func loadBackendToken(dataDir string) (string, error) {
	path := filepath.Join(dataDir, backendTokenFile)
	if token, err := readBackendToken(path); err == nil {
		return token, nil
	} else if !os.IsNotExist(err) {
		return "", err
	}
	if err := os.MkdirAll(dataDir, 0700); err != nil {
		return "", err
	}
	token, err := randomToken()
	if err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(dataDir, ".backend-token-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.WriteString(token + "\n"); err != nil {
		tmp.Close()
		return "", err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	// Linking a completed private file publishes it atomically without replacing
	// another launcher's key. Readers can never observe a partially written key.
	if err := os.Link(tmp.Name(), path); err != nil && !os.IsExist(err) {
		return "", fmt.Errorf("无法保存后台连接令牌：%w", err)
	}
	return readBackendToken(path)
}
