//go:build windows

package lifecycle

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
	"wx_channel/internal/utils"
)

const (
	swRestore         = 9
	mouseEventDown    = 0x0002
	mouseEventUp      = 0x0004
	activationTimeout = 2 * time.Second
	activationPoll    = 25 * time.Millisecond
)

var user32 = syscall.NewLazyDLL("user32.dll")
var kernel32 = syscall.NewLazyDLL("kernel32.dll")

var (
	procEnumWindows         = user32.NewProc("EnumWindows")
	procIsWindowVisible     = user32.NewProc("IsWindowVisible")
	procShowWindowAsync     = user32.NewProc("ShowWindowAsync")
	procSetForegroundWindow = user32.NewProc("SetForegroundWindow")
	procGetForegroundWindow = user32.NewProc("GetForegroundWindow")
	procGetWindowThreadID   = user32.NewProc("GetWindowThreadProcessId")
	procAttachThreadInput   = user32.NewProc("AttachThreadInput")
	procBringWindowToTop    = user32.NewProc("BringWindowToTop")
	procSetActiveWindow     = user32.NewProc("SetActiveWindow")
	procGetClientRect       = user32.NewProc("GetClientRect")
	procClientToScreen      = user32.NewProc("ClientToScreen")
	procScreenToClient      = user32.NewProc("ScreenToClient")
	procGetDPIForWindow     = user32.NewProc("GetDpiForWindow")
	procWindowFromPoint     = user32.NewProc("WindowFromPoint")
	procGetAncestor         = user32.NewProc("GetAncestor")
	procGetCursorPos        = user32.NewProc("GetCursorPos")
	procSetCursorPos        = user32.NewProc("SetCursorPos")
	procMouseEvent          = user32.NewProc("mouse_event")
	procGetCurrentThreadID  = kernel32.NewProc("GetCurrentThreadId")
)

type windowsPoint struct {
	X int32
	Y int32
}

type windowsRect struct {
	Left   int32
	Top    int32
	Right  int32
	Bottom int32
}

type sidebarPageOpener struct{}

func newPageOpener() PageOpener {
	return sidebarPageOpener{}
}

// Open activates the existing WeChat window and performs the same sidebar
// action a user uses to enter Channels. URI handlers vary across WeChat
// desktop builds and only spawned a helper process on the observed build.
func (sidebarPageOpener) Open(ctx context.Context) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if navDPIContext.Find() == nil {
		previous, _, _ := navDPIContext.Call(^uintptr(3))
		if previous != 0 {
			defer navDPIContext.Call(previous)
		}
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	hwnd, err := findWeChatWindow()
	if err != nil {
		return err
	}

	requestForeground(hwnd)
	if err := waitForActivation(ctx, hwnd); err != nil {
		return err
	}

	return navigateChannelEntry(ctx, func(kind string) error { return openNavigationEntry(ctx, hwnd, kind) })
}

func navigateChannelEntry(ctx context.Context, open func(string) error) error {
	if err := open("channels"); err == nil {
		utils.Info("[视频号打开] 已操作视频号入口，等待页面连接确认")
		return nil
	}
	if err := open("discover"); err != nil {
		return fmt.Errorf("无法识别视频号或发现入口：%w", err)
	}
	utils.Info("[视频号打开] 已进入发现，正在查找视频号入口")
	var last error
	for attempt := 0; attempt < 3; attempt++ {
		timer := time.NewTimer(350 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
		last = open("channels")
		if last == nil {
			utils.Info("[视频号打开] 已操作发现中的视频号入口，等待页面连接确认")
			return nil
		}
	}
	return fmt.Errorf("已打开发现，但未能打开视频号：%w", last)
}

func openNavigationEntry(ctx context.Context, hwnd syscall.Handle, kind string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	entry, err := locateNavigationEntry(ctx, hwnd, kind)
	if err == nil && entry.Invoked {
		return nil
	}
	var point windowsPoint
	if err == nil {
		point = windowsPoint{X: entry.X, Y: entry.Y}
		if ok, _, _ := procScreenToClient.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&point))); ok == 0 {
			return fmt.Errorf("convert navigation point")
		}
	} else {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		img, captureErr := captureNavigation(hwnd, kind)
		if captureErr != nil {
			return captureErr
		}
		match, matchErr := matchNavigationGlyph(img, kind, img.Bounds())
		if matchErr != nil {
			return fmt.Errorf("%s 入口识别失败：控件不可用；%w", kind, matchErr)
		}
		utils.Info("[视频号打开] entry=%s method=icon confidence=%.2f", kind, match.Score)
		point = windowsPoint{X: int32(match.Point.X), Y: int32(match.Point.Y)}
	}
	client, err := clientRect(hwnd)
	if err != nil {
		return err
	}
	if point.X <= client.Left || point.X >= client.Right || point.Y <= client.Top || point.Y >= client.Bottom {
		return fmt.Errorf("navigation entry outside WeChat window")
	}
	return clickScreenPoint(ctx, hwnd, point)
}

func findWeChatWindow() (syscall.Handle, error) {
	var best syscall.Handle
	bestScore := 0
	names := map[uint32]string{}
	foreground := procGetForegroundWindowHandle()
	callback := syscall.NewCallback(func(raw, _ uintptr) uintptr {
		hwnd := syscall.Handle(raw)
		var pid uint32
		procGetWindowThreadID.Call(raw, uintptr(unsafe.Pointer(&pid)))
		name, seen := names[pid]
		if !seen {
			handle, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
			if err == nil {
				buf := make([]uint16, 32768)
				size := uint32(len(buf))
				if windows.QueryFullProcessImageName(handle, 0, &buf[0], &size) == nil {
					name = filepath.Base(windows.UTF16ToString(buf[:size]))
				}
				windows.CloseHandle(handle)
			}
			names[pid] = name
		}
		visible, _, _ := procIsWindowVisible.Call(raw)
		rect, err := clientRect(hwnd)
		if err != nil {
			return 1
		}
		score := wechatWindowScore(name, rect.Right-rect.Left, rect.Bottom-rect.Top, visible != 0, hwnd == foreground)
		if score > bestScore {
			best, bestScore = hwnd, score
		}
		return 1
	})
	result, _, err := procEnumWindows.Call(callback, 0)
	if result == 0 {
		return 0, fmt.Errorf("enumerate WeChat windows: %w", err)
	}
	if best != 0 {
		return best, nil
	}
	return 0, fmt.Errorf("find WeChat window: no main window in Weixin.exe/WeChat.exe")
}

func wechatWindowScore(name string, width, height int32, visible, foreground bool) int {
	if width < 300 || height < 400 {
		return 0
	}
	score := 0
	switch strings.ToLower(name) {
	case "weixin.exe", "wechat.exe":
		score = 100
	case "wechatappex.exe":
		score = 10
	default:
		return 0
	}
	if visible {
		score += 20
	}
	if foreground {
		score += 40
	}
	return score
}

func waitForActivation(ctx context.Context, want syscall.Handle) error {
	timeout := time.NewTimer(activationTimeout)
	poll := time.NewTicker(activationPoll)
	defer timeout.Stop()
	defer poll.Stop()

	for {
		if foreground := procGetForegroundWindowHandle(); foreground == want {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timeout.C:
			return fmt.Errorf("activate WeChat window: foreground=%v want=%v", procGetForegroundWindowHandle(), want)
		case <-poll.C:
			requestForeground(want)
		}
	}
}

// requestForeground handles the Windows foreground-lock rule. A background
// process may call SetForegroundWindow successfully yet still lose the race
// to the current foreground thread; temporarily sharing that input queue
// makes the same activation path work when wx_channel is started elevated or
// from a launcher window.
func requestForeground(hwnd syscall.Handle) {
	procShowWindowAsync.Call(uintptr(hwnd), swRestore)
	foreground := procGetForegroundWindowHandle()
	currentThreadValue, _, _ := procGetCurrentThreadID.Call()
	currentThread := uint32(currentThreadValue)
	foregroundThread := windowThreadID(foreground)
	attached := false
	if currentThread != 0 && foregroundThread != 0 && currentThread != foregroundThread {
		attachedValue, _, _ := procAttachThreadInput.Call(uintptr(currentThread), uintptr(foregroundThread), 1)
		attached = attachedValue != 0
	}
	if attached {
		defer procAttachThreadInput.Call(uintptr(currentThread), uintptr(foregroundThread), 0)
	}

	procBringWindowToTop.Call(uintptr(hwnd))
	procSetActiveWindow.Call(uintptr(hwnd))
	procSetForegroundWindow.Call(uintptr(hwnd))
}

func windowThreadID(hwnd syscall.Handle) uint32 {
	if hwnd == 0 {
		return 0
	}
	threadID, _, _ := procGetWindowThreadID.Call(uintptr(hwnd), 0)
	return uint32(threadID)
}

func procGetForegroundWindowHandle() syscall.Handle {
	hwnd, _, _ := procGetForegroundWindow.Call()
	return syscall.Handle(hwnd)
}

func clientRect(hwnd syscall.Handle) (windowsRect, error) {
	var rect windowsRect
	if result, _, _ := procGetClientRect.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&rect))); result == 0 {
		return windowsRect{}, fmt.Errorf("read WeChat client rectangle")
	}
	return rect, nil
}

func clickScreenPoint(ctx context.Context, hwnd syscall.Handle, point windowsPoint) error {
	var original windowsPoint
	if result, _, _ := procGetCursorPos.Call(uintptr(unsafe.Pointer(&original))); result == 0 {
		return fmt.Errorf("read cursor position")
	}

	screenPoint := point
	if result, _, _ := procClientToScreen.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&screenPoint))); result == 0 {
		return fmt.Errorf("convert WeChat client point to screen")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if procGetForegroundWindowHandle() != hwnd {
		return fmt.Errorf("WeChat foreground changed before opening Channels")
	}
	packed := uintptr(uint64(uint32(screenPoint.X)) | uint64(uint32(screenPoint.Y))<<32)
	under, _, _ := procWindowFromPoint.Call(packed)
	root, _, _ := procGetAncestor.Call(under, 2)
	if root != uintptr(hwnd) {
		return fmt.Errorf("video channel entry is covered by another window")
	}
	if result, _, _ := procSetCursorPos.Call(uintptr(screenPoint.X), uintptr(screenPoint.Y)); result == 0 {
		return fmt.Errorf("move cursor to video channel entry")
	}
	defer procSetCursorPos.Call(uintptr(original.X), uintptr(original.Y))

	procMouseEvent.Call(mouseEventDown, 0, 0, 0, 0)
	procMouseEvent.Call(mouseEventUp, 0, 0, 0, 0)
	return nil
}

type channelEntry struct {
	Invoked bool   `json:"invoked"`
	X       int32  `json:"x"`
	Y       int32  `json:"y"`
	Error   string `json:"error"`
}

// Identify the actual accessible sidebar item; never guess a pixel position.
// Only enumerate the chosen WeChat window, never other apps or chat contents.
const channelEntryScript = `
$ErrorActionPreference='Stop'
[Console]::OutputEncoding=[System.Text.UTF8Encoding]::new($false)
try {
 Add-Type -AssemblyName UIAutomationClient
 Add-Type -AssemblyName UIAutomationTypes
 Add-Type -AssemblyName WindowsBase
 $root=[System.Windows.Automation.AutomationElement]::FromHandle([IntPtr]__WINDOW_HANDLE__)
 $bounds=$root.Current.BoundingRectangle
 $conditions=@(__ENTRY_NAMES__) | ForEach-Object { [System.Windows.Automation.PropertyCondition]::new([System.Windows.Automation.AutomationElement]::NameProperty,$_) }
 $condition=[System.Windows.Automation.OrCondition]::new([System.Windows.Automation.Condition[]]$conditions)
 $items=$root.FindAll([System.Windows.Automation.TreeScope]::Descendants,$condition)
 foreach($item in $items) {
  $b=$item.Current.BoundingRectangle
  if(-not $item.Current.IsEnabled -or $item.Current.IsOffscreen -or $b.IsEmpty -or $b.Left -lt $bounds.Left -or $b.Left -gt $bounds.Left+[Math]::Min(520,$bounds.Width*0.45)) {continue}
  $kind=$item.Current.ControlType
  if($kind -notin @([System.Windows.Automation.ControlType]::Button,[System.Windows.Automation.ControlType]::TabItem,[System.Windows.Automation.ControlType]::ListItem,[System.Windows.Automation.ControlType]::MenuItem,[System.Windows.Automation.ControlType]::Hyperlink)) {continue}
  $pattern=$null
  if($item.TryGetCurrentPattern([System.Windows.Automation.InvokePattern]::Pattern,[ref]$pattern)) { $pattern.Invoke(); '{"invoked":true}'; exit 0 }
  if($item.TryGetCurrentPattern([System.Windows.Automation.SelectionItemPattern]::Pattern,[ref]$pattern)) { $pattern.Select(); '{"invoked":true}'; exit 0 }
  $point=[System.Windows.Point]::new()
  if($item.TryGetClickablePoint([ref]$point)) { @{invoked=$false;x=[int]$point.X;y=[int]$point.Y}|ConvertTo-Json -Compress; exit 0 }
 }
 @{error='未找到可操作的视频号入口，请确认微信已登录并打开主窗口。'}|ConvertTo-Json -Compress
} catch { @{error=('视频号入口识别失败：'+$_.Exception.Message)}|ConvertTo-Json -Compress }
`

func locateNavigationEntry(ctx context.Context, hwnd syscall.Handle, kind string) (channelEntry, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	script := strings.ReplaceAll(channelEntryScript, "__WINDOW_HANDLE__", fmt.Sprint(uintptr(hwnd)))
	names := "'视频号','視頻號','Channels'"
	if kind == "discover" {
		names = "'发现','發現','Discover'"
	}
	script = strings.ReplaceAll(script, "__ENTRY_NAMES__", names)
	words := utf16.Encode([]rune(script))
	raw := make([]byte, len(words)*2)
	for i, word := range words {
		binary.LittleEndian.PutUint16(raw[i*2:], word)
	}
	cmd := exec.CommandContext(ctx, "powershell.exe", "-NoLogo", "-NoProfile", "-NonInteractive", "-EncodedCommand", base64.StdEncoding.EncodeToString(raw))
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	output, err := cmd.Output()
	if err != nil {
		return channelEntry{}, fmt.Errorf("identify video channel entry: %w", err)
	}
	var entry channelEntry
	if err := json.Unmarshal([]byte(strings.TrimPrefix(string(output), "\ufeff")), &entry); err != nil {
		return entry, fmt.Errorf("decode video channel entry: %w", err)
	}
	if entry.Error != "" {
		return entry, fmt.Errorf("%s", entry.Error)
	}
	return entry, nil
}
