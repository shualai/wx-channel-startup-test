//go:build windows

package main

import (
	"fmt"
	"os"
	"strings"
	"syscall"
	"unsafe"
)

var (
	shell32        = syscall.NewLazyDLL("shell32.dll")
	shellExecuteEx = shell32.NewProc("ShellExecuteExW")
	shellExecute   = shell32.NewProc("ShellExecuteW")
	isUserAnAdmin  = shell32.NewProc("IsUserAnAdmin")
	messageBox     = syscall.NewLazyDLL("user32.dll").NewProc("MessageBoxW")
)

type shellExecuteInfo struct {
	Size       uint32
	Mask       uint32
	Window     syscall.Handle
	Verb       *uint16
	File       *uint16
	Parameters *uint16
	Directory  *uint16
	Show       int32
	Instance   syscall.Handle
	IDList     uintptr
	Class      *uint16
	ClassKey   syscall.Handle
	HotKey     uint32
	Icon       syscall.Handle
	Process    syscall.Handle
}

func wide(value string) *uint16 { p, _ := syscall.UTF16PtrFromString(value); return p }

func startBackend(executable, configPath, workDir string) (*managedProcess, error) {
	return startElevatedWorker(executable, configPath, workDir)
}

func backendEnvironment() []string {
	env := make([]string, 0, len(os.Environ()))
	for _, item := range os.Environ() {
		if !strings.HasPrefix(strings.ToUpper(item), "WX_CHANNEL_") {
			env = append(env, item)
		}
	}
	return env
}

func openLocalTarget(target string) error {
	r, _, err := shellExecute.Call(0, uintptr(unsafe.Pointer(wide("open"))), uintptr(unsafe.Pointer(wide(target))), 0, 0, 1)
	if r <= 32 {
		return fmt.Errorf("无法打开目标（系统错误 %d）：%v", r, err)
	}
	return nil
}

func showError(message string) {
	_, _, _ = messageBox.Call(0, uintptr(unsafe.Pointer(wide(message))), uintptr(unsafe.Pointer(wide("视频号工作台"))), 0x10)
}
