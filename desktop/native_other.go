//go:build !windows

package main

import "fmt"

func runNativeWindow(nativeWindowOptions) error {
	return fmt.Errorf("内嵌工作台目前支持 Windows；可用 --no-browser 预览页面")
}
