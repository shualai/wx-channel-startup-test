package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"time"
)

var launcherBuild = "development"

func main() {
	if len(os.Args) > 1 && os.Args[1] == "--desktop-worker" {
		if err := runBackendWorker(os.Args[2:]); err != nil {
			log.Print(err)
			os.Exit(1)
		}
		return
	}
	if err := run(); err != nil {
		showError(err.Error())
		os.Exit(1)
	}
}

func run() (runErr error) {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	base := filepath.Dir(exe)
	workingDir, err := os.Getwd()
	if err != nil {
		return err
	}
	defaultData, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	if local := os.Getenv("LOCALAPPDATA"); local != "" {
		defaultData = local
	}
	listen := flag.String("listen", "127.0.0.1:0", "loopback address for the desktop window")
	uiPort := flag.Int("port", 0, "fixed loopback UI port (0 chooses a free port)")
	backend := flag.String("backend", filepath.Join(base, "wx_channel.exe"), "backend executable")
	webRoot := flag.String("web-root", defaultDesktopWebRoot(base, workingDir), "Vue build directory containing studio.html (packaged web or frontend/dist)")
	dataDir := flag.String("data-dir", filepath.Join(defaultData, "WxChannelStudio"), "isolated desktop data directory")
	backendPort := flag.Int("backend-port", 2025, "backend proxy port (API uses port + 1)")
	noBrowser := flag.Bool("no-browser", false, "serve UI only; never starts the backend automatically")
	manualConnect := flag.Bool("manual-connect", false, "open the UI without automatically starting the backend")
	flag.Parse()
	logFile, err := openStartupLog(*dataDir)
	if err != nil {
		return err
	}
	previousWriter := log.Writer()
	log.SetOutput(logFile)
	stage := "初始化"
	var remoteLogs *remoteLogUploader
	defer func() {
		if caught := recover(); caught != nil {
			log.Printf("[LAUNCH_PANIC] stage=%s panic=%v\n%s", stage, caught, debug.Stack())
			runErr = fmt.Errorf("程序发生异常：%v", caught)
		}
		if runErr != nil {
			log.Printf("[LAUNCH_FAILED] stage=%s error=%s", stage, redactDesktopLog(runErr.Error()))
			runErr = fmt.Errorf("%w\n诊断日志：%s", runErr, logFile.Name())
		} else {
			log.Print("[LAUNCH_EXIT] 工作台已正常退出")
		}
		remoteLogs.close()
		_ = debug.SetCrashOutput(nil, debug.CrashOptions{})
		log.SetOutput(previousWriter)
		_ = logFile.Close()
	}()
	if err := debug.SetCrashOutput(logFile, debug.CrashOptions{}); err != nil {
		log.Printf("[CRASH_CAPTURE_FAILED] error=%v", err)
	}
	log.Printf("[LAUNCH_START] build=%s platform=%s/%s go=%s pid=%d executable=%q", launcherBuild, runtime.GOOS, runtime.GOARCH, runtime.Version(), os.Getpid(), exe)
	remoteLogs = startRemoteLogs(*dataDir, logFile.Name(), !*noBrowser)
	stage = "解包和校验内置组件"
	if payload := bundledPayload(); len(payload) > 0 {
		backendExplicit, webExplicit := false, false
		flag.Visit(func(f *flag.Flag) {
			backendExplicit = backendExplicit || f.Name == "backend"
			webExplicit = webExplicit || f.Name == "web-root"
		})
		if !backendExplicit || !webExplicit {
			assets, err := prepareBundledAssets(*dataDir, payload)
			if err != nil {
				return err
			}
			if !backendExplicit {
				*backend = assets.Backend
			}
			if !webExplicit {
				*webRoot = assets.WebRoot
			}
		}
	}
	if *uiPort < 0 || *uiPort > 65535 {
		return fmt.Errorf("界面端口必须在 0–65535 之间")
	}
	if *uiPort != 0 {
		*listen = fmt.Sprintf("127.0.0.1:%d", *uiPort)
	}
	if *backendPort < 1024 || *backendPort > 65534 {
		return fmt.Errorf("后端端口必须在 1024–65534 之间")
	}
	if _, err := os.Stat(filepath.Join(*webRoot, "studio.html")); err != nil {
		return fmt.Errorf("找不到界面文件，请完整解压应用；源码开发请先在 frontend 目录执行 npm ci 和 npm run build：%w", err)
	}
	if !*noBrowser {
		stage = "启动内嵌工作台窗口"
		return runNativeWindow(nativeWindowOptions{Backend: *backend, WebRoot: *webRoot, DataDir: *dataDir, BackendPort: *backendPort, ManualConnect: *manualConnect, RemoteLogs: remoteLogs})
	}
	stage = "启动本地页面服务"
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	explicitUIAddress := *uiPort != 0
	flag.Visit(func(f *flag.Flag) { explicitUIAddress = explicitUIAddress || f.Name == "listen" })
	startCtx, startCancel := context.WithTimeout(ctx, 18*time.Second)
	running, startErr := startDesktopHost(startCtx, desktopHostOptions{
		Backend: *backend, WebRoot: *webRoot, DataDir: *dataDir, BackendPort: *backendPort,
		Addresses: desktopListenAddresses(*listen, explicitUIAddress, *backendPort),
		NoBrowser: *noBrowser, ManualConnect: *manualConnect,
	})
	startCancel()
	if startErr != nil {
		return fmt.Errorf("工作台本地页面启动失败。\n%w", startErr)
	}
	defer running.close()
	app, origin := running.app, running.origin
	app.mu.Lock()
	app.remoteLogs = remoteLogs
	app.mu.Unlock()
	fmt.Println(origin)
	log.Printf("Desktop executable=%q webRoot=%q", exe, app.webRoot)
	stage = "运行"
	if err := waitForDesktopExit(ctx, running.serverErr, nil, nil); err != nil {
		return err
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = running.server.Shutdown(shutdownCtx)
	return nil
}
