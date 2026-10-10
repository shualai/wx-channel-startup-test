//go:build windows

package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

type nativeProcessProbe struct{}

func newProcessProbe() ProcessProbe {
	return nativeProcessProbe{}
}

func (nativeProcessProbe) Running(ctx context.Context) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	var session uint32
	if err := windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &session); err != nil {
		return false, fmt.Errorf("read Windows session: %w", err)
	}
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return false, fmt.Errorf("read WeChat process snapshot: %w", err)
	}
	defer windows.CloseHandle(snapshot)
	entry := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	for err = windows.Process32First(snapshot, &entry); err == nil; err = windows.Process32Next(snapshot, &entry) {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		name := windows.UTF16ToString(entry.ExeFile[:])
		if !strings.EqualFold(name, "Weixin.exe") && !strings.EqualFold(name, "WeChat.exe") {
			continue
		}
		var processSession uint32
		if windows.ProcessIdToSessionId(entry.ProcessID, &processSession) == nil && processSession == session {
			return true, nil
		}
	}
	if !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return false, fmt.Errorf("enumerate WeChat processes: %w", err)
	}
	return false, nil
}
