//go:build windows

package main

import (
	"bufio"
	"context"
	"crypto/subtle"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strings"
	"syscall"
	"time"
	"unsafe"

	winio "github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"
)

const workerPipePrefix = `\\.\pipe\WxChannelStudio-worker-`

func newWorkerListener() (net.Listener, error) {
	name, err := randomToken()
	if err != nil {
		return nil, err
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, err
	}
	// Permit this Windows user and elevated administrators, never remote clients.
	return winio.ListenPipe(workerPipePrefix+name, &winio.PipeConfig{
		SecurityDescriptor: "D:P(A;;GA;;;SY)(A;;GA;;;BA)(A;;GA;;;" + user.User.Sid.String() + ")",
		InputBufferSize:    8192, OutputBufferSize: 8192,
	})
}

func validWorkerPipe(address string) bool {
	if !strings.HasPrefix(address, workerPipePrefix) {
		return false
	}
	name := strings.TrimPrefix(address, workerPipePrefix)
	if len(name) != 64 {
		return false
	}
	for _, c := range name {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

func acceptWorker(ctx context.Context, listener net.Listener, handle syscall.Handle) (net.Conn, error) {
	type result struct {
		conn net.Conn
		err  error
	}
	done := make(chan struct{})
	defer close(done)
	accepted := make(chan result)
	go func() {
		conn, err := listener.Accept()
		select {
		case accepted <- result{conn, err}:
		case <-done:
			if conn != nil {
				conn.Close()
			}
		}
	}()
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case r := <-accepted:
			return r.conn, r.err
		case <-ctx.Done():
			listener.Close()
			return nil, fmt.Errorf("等待后台工作进程连接超时：%w", ctx.Err())
		case <-ticker.C:
			if handle == 0 {
				continue
			}
			state, err := syscall.WaitForSingleObject(handle, 0)
			if err != nil {
				listener.Close()
				return nil, err
			}
			if state == syscall.WAIT_OBJECT_0 {
				var code uint32
				_ = syscall.GetExitCodeProcess(handle, &code)
				listener.Close()
				return nil, fmt.Errorf("后台工作进程已提前退出（退出码 %d），请查看下载引擎日志", code)
			}
		}
	}
}

// The elevated worker owns only its exact child handle. It stops that child
// when the authenticated UI control connection ends, even if the UI crashes.
// A non-admin UI never needs permission to terminate an elevated process.
func startElevatedWorker(backend, configPath, workDir string) (*managedProcess, error) {
	// Fail before elevation if the destination for early worker diagnostics is unusable.
	probe, err := os.OpenFile(filepath.Join(workDir, "desktop-backend.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return nil, fmt.Errorf("无法写入后台启动日志：%w", err)
	}
	log.New(probe, "", log.LstdFlags).Printf("[WORKER_LAUNCH_REQUEST] build=%s parent_pid=%d transport=named-pipe", launcherBuild, os.Getpid())
	probe.Close()
	listener, err := newWorkerListener()
	if err != nil {
		return nil, err
	}
	defer listener.Close()
	token, err := randomToken()
	if err != nil {
		return nil, err
	}
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	args := []string{"--desktop-worker", "--backend", backend, "--config", configPath, "--work-dir", workDir, "--control", listener.Addr().String(), "--control-token", token}
	for i := range args {
		args[i] = syscall.EscapeArg(args[i])
	}
	verb := "runas"
	if admin, _, _ := isUserAnAdmin.Call(); admin != 0 {
		verb = "open"
	}
	info := shellExecuteInfo{Mask: 0x40 | 0x100, Verb: wide(verb), File: wide(self), Parameters: wide(strings.Join(args, " ")), Directory: wide(workDir), Show: 0}
	info.Size = uint32(unsafe.Sizeof(info))
	log.Printf("[WORKER_LAUNCH] transport=named-pipe verb=%s", verb)
	ok, _, err := shellExecuteEx.Call(uintptr(unsafe.Pointer(&info)))
	if ok == 0 {
		log.Printf("[WORKER_LAUNCH_FAILED] error=%v", err)
		if err == syscall.Errno(1223) {
			return nil, fmt.Errorf("已取消管理员权限确认，可再次点击连接")
		}
		return nil, err
	}
	if info.Process == 0 {
		return nil, fmt.Errorf("无法取得后台工作进程句柄")
	}
	handle := info.Process
	pid, _ := windows.GetProcessId(windows.Handle(handle))
	log.Printf("[WORKER_LAUNCHED] pid=%d transport=named-pipe", pid)
	keepHandle := false
	defer func() {
		if !keepHandle {
			_ = syscall.CloseHandle(handle)
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var control net.Conn
	for {
		conn, err := acceptWorker(ctx, listener, handle)
		if err != nil {
			log.Printf("[WORKER_CONNECT_FAILED] error=%v", err)
			return nil, fmt.Errorf("后台工作进程未连接：%w", err)
		}
		_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
		reader := bufio.NewReader(io.LimitReader(conn, 8192))
		line, err := reader.ReadString('\n')
		if err != nil || subtle.ConstantTimeCompare([]byte(strings.TrimSpace(line)), []byte(token)) != 1 {
			log.Print("[WORKER_AUTH_REJECTED] 拒绝未通过认证的工作进程连接")
			conn.Close()
			continue
		}
		if _, err = io.WriteString(conn, "authenticated\n"); err != nil {
			conn.Close()
			return nil, err
		}
		line, err = reader.ReadString('\n')
		if err != nil {
			conn.Close()
			return nil, fmt.Errorf("后台工作进程启动失败：%w", err)
		}
		var result struct {
			Ready bool   `json:"ready"`
			Error string `json:"error"`
		}
		if err = json.Unmarshal([]byte(line), &result); err != nil {
			conn.Close()
			return nil, fmt.Errorf("后台启动响应无效：%w", err)
		}
		if !result.Ready {
			conn.Close()
			return nil, fmt.Errorf("后台启动失败：%s", result.Error)
		}
		_ = conn.SetDeadline(time.Time{})
		control = conn
		log.Print("[WORKER_READY] 工作进程已通过认证并启动下载引擎")
		break
	}
	keepHandle = true
	return newManagedProcess(func() error { _ = control.Close(); return nil }, func() {
		_, _ = syscall.WaitForSingleObject(handle, syscall.INFINITE)
		var code uint32
		_ = syscall.GetExitCodeProcess(handle, &code)
		log.Printf("[WORKER_PROCESS_EXIT] pid=%d exit_code=%d", pid, code)
	}, func() { _ = control.Close(); _ = syscall.CloseHandle(handle) }), nil
}

func workerArgument(args []string, name string) string {
	for i, arg := range args {
		if arg == name && i+1 < len(args) {
			return args[i+1]
		}
		if strings.HasPrefix(arg, name+"=") {
			return strings.TrimPrefix(arg, name+"=")
		}
	}
	return ""
}

func runBackendWorker(args []string) (runErr error) {
	// Set up diagnostics before parsing flags, validating arguments or connecting.
	dir := workerArgument(args, "--work-dir")
	if !filepath.IsAbs(dir) {
		return fmt.Errorf("invalid worker log directory")
	}
	logFile, err := os.OpenFile(filepath.Join(dir, "desktop-backend.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return fmt.Errorf("无法写入下载服务日志：%w", err)
	}
	defer logFile.Close()
	workerLog := log.New(logFile, "", log.LstdFlags)
	workerLog.Printf("[WORKER_START] build=%s pid=%d transport=named-pipe", launcherBuild, os.Getpid())
	defer func() {
		if caught := recover(); caught != nil {
			workerLog.Printf("[WORKER_PANIC] %s", redactDesktopLog(fmt.Sprintf("%v\n%s", caught, debug.Stack()), workerArgument(args, "--control-token")))
			runErr = fmt.Errorf("后台工作进程发生异常，请查看诊断日志")
		}
		if runErr != nil {
			workerLog.Printf("[WORKER_FAILED] error=%s", redactDesktopLog(runErr.Error(), workerArgument(args, "--control-token")))
		} else {
			workerLog.Print("[WORKER_EXIT] 工作进程正常退出")
		}
	}()
	fs := flag.NewFlagSet("desktop-worker", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	backend := fs.String("backend", "", "")
	config := fs.String("config", "", "")
	workDir := fs.String("work-dir", "", "")
	address := fs.String("control", "", "")
	token := fs.String("control-token", "", "")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if !validWorkerPipe(*address) || len(*token) != 64 || !filepath.IsAbs(*backend) || !filepath.IsAbs(*config) || !filepath.IsAbs(*workDir) {
		return fmt.Errorf("invalid worker arguments")
	}
	workerLog.Print("[WORKER_CONNECTING] 正在连接工作台进程通道")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	control, err := winio.DialPipeContext(ctx, *address)
	if err != nil {
		return fmt.Errorf("连接工作台进程通道失败：%w", err)
	}
	defer control.Close()
	_ = control.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err = io.WriteString(control, *token+"\n"); err != nil {
		return err
	}
	reader := bufio.NewReader(control)
	line, err := reader.ReadString('\n')
	if err != nil || line != "authenticated\n" {
		return fmt.Errorf("worker authentication failed")
	}
	workerLog.Print("[WORKER_AUTHENTICATED] 工作台握手成功")
	cmd := exec.Command(*backend, "--config", *config)
	cmd.Dir = *workDir
	cmd.Env = backendEnvironment()
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	if err = cmd.Start(); err != nil {
		workerLog.Printf("[BACKEND_START_FAILED] error=%v", err)
		_ = json.NewEncoder(control).Encode(map[string]any{"ready": false, "error": err.Error()})
		return err
	}
	childDone := make(chan struct{})
	workerLog.Printf("[BACKEND_START] pid=%d executable=%q", cmd.Process.Pid, *backend)
	go func() {
		err := cmd.Wait()
		workerLog.Printf("[BACKEND_EXIT] pid=%d exit_code=%d error=%v", cmd.Process.Pid, cmd.ProcessState.ExitCode(), err)
		close(childDone)
	}()
	defer func() {
		select {
		case <-childDone:
		default:
			_ = cmd.Process.Kill()
			<-childDone
		}
	}()
	if err = json.NewEncoder(control).Encode(map[string]any{"ready": true}); err != nil {
		return err
	}
	_ = control.SetDeadline(time.Time{})
	controlDone := make(chan struct{})
	go func() { _, _ = io.Copy(io.Discard, reader); close(controlDone) }()
	select {
	case <-controlDone:
	case <-childDone:
	}
	return nil
}
