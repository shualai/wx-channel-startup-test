//go:build windows

package main

import (
	"fmt"
	"runtime"
	"syscall"
	"unsafe"
)

var (
	settingsOle32             = syscall.NewLazyDLL("ole32.dll")
	settingsCoInitializeEx    = settingsOle32.NewProc("CoInitializeEx")
	settingsCoUninitialize    = settingsOle32.NewProc("CoUninitialize")
	settingsCoTaskMemFree     = settingsOle32.NewProc("CoTaskMemFree")
	settingsBrowseForFolder   = shell32.NewProc("SHBrowseForFolderW")
	settingsGetPathFromIDList = shell32.NewProc("SHGetPathFromIDListEx")
	settingsSendMessage       = syscall.NewLazyDLL("user32.dll").NewProc("SendMessageW")
	settingsMoveFileEx        = syscall.NewLazyDLL("kernel32.dll").NewProc("MoveFileExW")
)

type settingsBrowseInfo struct {
	Owner       uintptr
	Root        uintptr
	DisplayName *uint16
	Title       *uint16
	Flags       uint32
	Callback    uintptr
	Param       uintptr
	Image       int32
}

var folderSelectionCallback = syscall.NewCallback(func(hwnd uintptr, message uint32, lparam uintptr, initial uintptr) uintptr {
	if message == 1 && initial != 0 { // BFFM_INITIALIZED, BFFM_SETSELECTIONW
		settingsSendMessage.Call(hwnd, 0x467, 1, initial)
	}
	return 0
})

func chooseDownloadFolder(initial string) (string, bool, error) {
	// The shell folder dialog requires COM initialized on its UI thread.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	hresult, _, _ := settingsCoInitializeEx.Call(0, 2) // COINIT_APARTMENTTHREADED
	if int32(hresult) < 0 {
		return "", false, fmt.Errorf("无法打开文件夹选择窗口（0x%08x），请直接输入保存路径", uint32(hresult))
	}
	defer settingsCoUninitialize.Call()
	initialWide, err := syscall.UTF16PtrFromString(initial)
	if err != nil {
		return "", false, err
	}
	displayName := make([]uint16, 32768)
	info := settingsBrowseInfo{
		DisplayName: &displayName[0],
		Title:       wide("选择视频下载保存位置"),
		Flags:       0x1 | 0x10 | 0x40, // RETURNONLYFSDIRS | EDITBOX | NEWDIALOGSTYLE
		Callback:    folderSelectionCallback,
		Param:       uintptr(unsafe.Pointer(initialWide)),
	}
	pidl, _, _ := settingsBrowseForFolder.Call(uintptr(unsafe.Pointer(&info)))
	runtime.KeepAlive(initialWide)
	if pidl == 0 {
		return "", true, nil
	}
	defer settingsCoTaskMemFree.Call(pidl)
	path := make([]uint16, 32768)
	ok, _, _ := settingsGetPathFromIDList.Call(pidl, uintptr(unsafe.Pointer(&path[0])), uintptr(len(path)), 0)
	if ok == 0 {
		return "", false, fmt.Errorf("无法读取选中的文件夹，请直接输入完整保存路径")
	}
	return syscall.UTF16ToString(path), false, nil
}

func replaceSettingsFile(source, destination string) error {
	from, err := syscall.UTF16PtrFromString(source)
	if err != nil {
		return err
	}
	to, err := syscall.UTF16PtrFromString(destination)
	if err != nil {
		return err
	}
	ok, _, callErr := settingsMoveFileEx.Call(uintptr(unsafe.Pointer(from)), uintptr(unsafe.Pointer(to)), 0x1|0x8) // REPLACE_EXISTING | WRITE_THROUGH
	if ok == 0 {
		return fmt.Errorf("无法写入下载设置：%w", callErr)
	}
	return nil
}
