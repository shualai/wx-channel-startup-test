//go:build windows

package lifecycle

import (
	"fmt"
	"image"
	"syscall"
	"unsafe"
)

var navGDI = syscall.NewLazyDLL("gdi32.dll")
var navGetDC = user32.NewProc("GetDC")
var navReleaseDC = user32.NewProc("ReleaseDC")
var navCreateDC = navGDI.NewProc("CreateCompatibleDC")
var navCreateDIB = navGDI.NewProc("CreateDIBSection")
var navSelectObject = navGDI.NewProc("SelectObject")
var navDeleteObject = navGDI.NewProc("DeleteObject")
var navDeleteDC = navGDI.NewProc("DeleteDC")
var navBitBlt = navGDI.NewProc("BitBlt")
var navDPIContext = user32.NewProc("SetThreadDpiAwarenessContext")

type navBitmapInfo struct {
	Size                         uint32
	Width, Height                int32
	Planes, BitCount             uint16
	Compression, SizeImage       uint32
	XPelsPerMeter, YPelsPerMeter int32
	ClrUsed, ClrImportant        uint32
	Colours                      uint32
}

// This buffer is restricted to the navigation area and is never stored or uploaded.
func captureNavigation(hwnd syscall.Handle, kind string) (*image.RGBA, error) {
	if procGetForegroundWindowHandle() != hwnd {
		return nil, fmt.Errorf("WeChat window is not foreground")
	}
	rect, err := clientRect(hwnd)
	if err != nil {
		return nil, err
	}
	dpi := 96
	if value, _, _ := procGetDPIForWindow.Call(uintptr(hwnd)); value > 0 {
		dpi = int(value)
	}
	width := min(int(rect.Right)/2, 260*dpi/96)
	if kind == "discover" {
		width = min(width, 80*dpi/96)
	}
	top := 75 * dpi / 96
	height := min(int(rect.Bottom), 650*dpi/96) - top
	if width <= 0 || height <= 0 || width*height > 8_000_000 {
		return nil, fmt.Errorf("invalid navigation capture size")
	}
	origin := windowsPoint{Y: int32(top)}
	if ok, _, _ := procClientToScreen.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&origin))); ok == 0 {
		return nil, fmt.Errorf("cannot locate WeChat navigation on screen")
	}
	// Read the composed on-screen pixels: custom-rendered WeChat panes may
	// not draw their controls into their own window DC.
	source, _, _ := navGetDC.Call(0)
	if source == 0 {
		return nil, fmt.Errorf("cannot read WeChat navigation surface")
	}
	defer navReleaseDC.Call(0, source)
	dc, _, _ := navCreateDC.Call(source)
	if dc == 0 {
		return nil, fmt.Errorf("cannot create navigation buffer")
	}
	defer navDeleteDC.Call(dc)
	info := navBitmapInfo{Size: 40, Width: int32(width), Height: -int32(height), Planes: 1, BitCount: 32}
	var bits uintptr
	bitmap, _, _ := navCreateDIB.Call(source, uintptr(unsafe.Pointer(&info)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bitmap == 0 || bits == 0 {
		return nil, fmt.Errorf("cannot allocate navigation image")
	}
	defer navDeleteObject.Call(bitmap)
	previous, _, _ := navSelectObject.Call(dc, bitmap)
	defer navSelectObject.Call(dc, previous)
	if ok, _, _ := navBitBlt.Call(dc, 0, 0, uintptr(width), uintptr(height), source, uintptr(origin.X), uintptr(origin.Y), 0x00CC0020); ok == 0 {
		return nil, fmt.Errorf("cannot capture WeChat navigation")
	}
	raw := unsafe.Slice((*byte)(unsafe.Pointer(bits)), width*height*4)
	img := image.NewRGBA(image.Rect(0, top, width, top+height))
	for i := 0; i < len(raw); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = raw[i+2], raw[i+1], raw[i], 255
	}
	return img, nil
}
