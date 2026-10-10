//go:build windows

package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"log"
	"path/filepath"
	"sync"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/logger"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

type nativeLogger struct{ app *desktop }

func (l nativeLogger) write(level, message string) {
	log.Printf("[NATIVE_%s] %s", level, redactDesktopLog(message, l.app.token, l.app.backendToken))
}
func (l nativeLogger) Print(message string)   { l.write("INFO", message) }
func (l nativeLogger) Trace(message string)   { l.write("TRACE", message) }
func (l nativeLogger) Debug(message string)   { l.write("DEBUG", message) }
func (l nativeLogger) Info(message string)    { l.write("INFO", message) }
func (l nativeLogger) Warning(message string) { l.write("WARNING", message) }
func (l nativeLogger) Error(message string)   { l.write("ERROR", message) }
func (l nativeLogger) Fatal(message string) {
	l.write("FATAL", message)
	panic("内嵌窗口发生异常，请查看诊断日志")
}

func runNativeWindow(config nativeWindowOptions) error {
	if err := validateNativeAssets(config.WebRoot); err != nil {
		return err
	}
	app, err := newDesktop(config.Backend, config.WebRoot, config.DataDir, config.BackendPort, nativeOrigin)
	if err != nil {
		return err
	}
	defer app.close()
	app.nativeUI = true
	app.remoteLogs = config.RemoteLogs
	app.configureAutoConnect(false, config.ManualConnect)
	var ctxMu sync.RWMutex
	var nativeCtx context.Context
	identity := sha256.Sum256([]byte(app.dataDir))
	messages := windows.DefaultMessages()
	messages.InstallationRequired = "此电脑缺少内嵌界面组件 WebView2，需要安装后才能打开工作台。"
	messages.UpdateRequired = "内嵌界面组件需要更新后才能打开工作台。"
	messages.MissingRequirements = "安装运行组件"
	messages.Webview2NotInstalled = "尚未安装 WebView2 运行组件"
	messages.Error = "内嵌界面错误"
	messages.FailedToInstall = "运行组件安装未完成，请检查网络后重试。"
	messages.PressOKToInstall = "点击确定安装微软官方组件。"
	messages.ContactAdmin = "缺少 WebView2 运行组件，请安装后重试。"
	messages.WebView2ProcessCrash = "内嵌界面组件已退出，请重新打开工作台。"
	log.Printf("[NATIVE_WINDOW_START] renderer=WebView2 assets=in-process auto_connect=%t", !config.ManualConnect)
	return wails.Run(&options.App{
		Title: "视频号下载工作台", Width: 1360, Height: 940, MinWidth: 920, MinHeight: 640,
		BackgroundColour: options.NewRGB(247, 249, 247),
		AssetServer:      &assetserver.Options{Handler: nativeUIHandler(app)},
		Logger:           nativeLogger{app: app}, LogLevel: logger.INFO, LogLevelProduction: logger.INFO,
		OnStartup: func(ctx context.Context) { ctxMu.Lock(); nativeCtx = ctx; ctxMu.Unlock() },
		OnDomReady: func(ctx context.Context) {
			log.Print("[NATIVE_WINDOW_READY] 内嵌页面已就绪")
			app.autoConnect.windowConnected()
		},
		OnShutdown: func(context.Context) { log.Print("[NATIVE_WINDOW_CLOSED] 内嵌窗口已关闭") },
		SingleInstanceLock: &options.SingleInstanceLock{UniqueId: fmt.Sprintf("WxChannelStudio-%x", identity[:16]), OnSecondInstanceLaunch: func(options.SecondInstanceData) {
			ctxMu.RLock()
			ctx := nativeCtx
			ctxMu.RUnlock()
			if ctx != nil {
				wailsruntime.WindowUnminimise(ctx)
				wailsruntime.WindowShow(ctx)
			}
		}},
		Windows: &windows.Options{WebviewUserDataPath: filepath.Join(app.dataDir, "webview2"), Theme: windows.Light, Messages: messages, WindowClassName: "WxChannelStudioWindow"},
	})
}
