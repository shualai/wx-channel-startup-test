//go:build !windows

package main

import "fmt"

func startBackend(executable, configPath, workDir string) (*managedProcess, error) {
	return nil, fmt.Errorf("微信后台服务仅支持 Windows 桌面版")
}
func openLocalTarget(target string) error { return fmt.Errorf("此操作仅支持 Windows") }
func showError(message string)            { fmt.Println(message) }

func runBackendWorker(args []string) error { return fmt.Errorf("后台工作进程仅支持 Windows") }
