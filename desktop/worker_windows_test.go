//go:build windows

package main

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestMain(m *testing.M) {
	if os.Getenv("WX_STUDIO_WORKER_TEST_CHILD") == "1" && len(os.Args) == 2 && os.Args[1] == "--test-worker-exit" {
		os.Exit(7)
	}
	if os.Getenv("WX_STUDIO_WORKER_TEST_CHILD") == "1" && len(os.Args) == 3 && os.Args[1] == "--config" {
		if err := os.WriteFile(os.Args[2]+".started", []byte("started"), 0600); err != nil {
			os.Exit(2)
		}
		for {
			time.Sleep(time.Hour)
		}
	}
	os.Exit(m.Run())
}

func TestWorkerRejectsNonLoopbackControl(t *testing.T) {
	root := t.TempDir()
	err := runBackendWorker([]string{"--backend", filepath.Join(root, "missing.exe"), "--config", filepath.Join(root, "config.yaml"), "--work-dir", root, "--control", "192.0.2.1:1234", "--control-token", strings.Repeat("a", 64)})
	if err == nil || err.Error() != "invalid worker arguments" {
		t.Fatalf("nonlocal control accepted: %v", err)
	}
	contents, readErr := os.ReadFile(filepath.Join(root, "desktop-backend.log"))
	if readErr != nil || !strings.Contains(string(contents), "[WORKER_START]") || !strings.Contains(string(contents), "[WORKER_FAILED]") {
		t.Fatalf("failure before connection was not recorded: %s %v", contents, readErr)
	}
}

func TestWorkerFlagParseFailureIsLogged(t *testing.T) {
	root := t.TempDir()
	err := runBackendWorker([]string{"--work-dir", root, "--unknown-worker-argument"})
	if err == nil {
		t.Fatal("invalid flag accepted")
	}
	contents, err := os.ReadFile(filepath.Join(root, "desktop-backend.log"))
	if err != nil || !strings.Contains(string(contents), "[WORKER_FAILED]") {
		t.Fatalf("parse failure not logged: %s %v", contents, err)
	}
}

func TestWorkerRequiresAuthenticatedControlBeforeLaunch(t *testing.T) {
	ln, err := newWorkerListener()
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	root := t.TempDir()
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = bufio.NewReader(conn).ReadString('\n')
		_, _ = conn.Write([]byte("denied\n"))
	}()
	err = runBackendWorker([]string{"--backend", filepath.Join(root, "missing.exe"), "--config", filepath.Join(root, "config.yaml"), "--work-dir", root, "--control", ln.Addr().String(), "--control-token", strings.Repeat("b", 64)})
	if err == nil || err.Error() != "worker authentication failed" {
		t.Fatalf("unexpected authentication result: %v", err)
	}
	contents, err := os.ReadFile(filepath.Join(root, "desktop-backend.log"))
	if err != nil || !strings.Contains(string(contents), "[WORKER_FAILED]") || strings.Contains(string(contents), "[BACKEND_START]") {
		t.Fatalf("authentication failure not diagnosed, or backend started: %s / %v", contents, err)
	}
}

func TestWorkerPipeRejectsRemoteAndTraversal(t *testing.T) {
	for _, address := range []string{`\\host\pipe\WxChannelStudio-worker-` + strings.Repeat("a", 64), workerPipePrefix + "../bad", "127.0.0.1:1234", workerPipePrefix + strings.Repeat("z", 64)} {
		if validWorkerPipe(address) {
			t.Fatalf("invalid address accepted: %s", address)
		}
	}
}

func TestWorkerPipeAcceptTimeout(t *testing.T) {
	ln, err := newWorkerListener()
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if conn, err := acceptWorker(ctx, ln, 0); err == nil || conn != nil {
		t.Fatal("missing worker did not time out")
	}
}

func TestWorkerPipeStartsAndStopsOwnedChild(t *testing.T) {
	t.Setenv("WX_STUDIO_WORKER_TEST_CHILD", "1")
	ln, err := newWorkerListener()
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	root := filepath.Join(t.TempDir(), "工作进程 测试")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	token := strings.Repeat("c", 64)
	workerDone := make(chan error, 1)
	args := []string{"--backend", self, "--config", filepath.Join(root, "test.yaml"), "--work-dir", root, "--control", ln.Addr().String(), "--control-token", token}
	if packaged := os.Getenv("STUDIO_WORKER_EXE"); packaged != "" {
		cmd := exec.Command(packaged, append([]string{"--desktop-worker"}, args...)...)
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		defer cmd.Process.Kill()
		go func() { workerDone <- cmd.Wait() }()
	} else {
		go func() { workerDone <- runBackendWorker(args) }()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, err := acceptWorker(ctx, ln, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(5 * time.Second))
	reader := bufio.NewReader(conn)
	line, err := reader.ReadString('\n')
	if err != nil || strings.TrimSpace(line) != token {
		t.Fatalf("handshake: %v", err)
	}
	if _, err := conn.Write([]byte("authenticated\n")); err != nil {
		t.Fatal(err)
	}
	var result struct {
		Ready bool
		Error string
	}
	if err := json.NewDecoder(reader).Decode(&result); err != nil || !result.Ready {
		t.Fatalf("start: %+v %v", result, err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(filepath.Join(root, "test.yaml.started")); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("owned child did not execute")
		}
		time.Sleep(10 * time.Millisecond)
	}
	conn.Close()
	select {
	case err := <-workerDone:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("worker failed to stop its child when UI disconnected")
	}
	contents, err := os.ReadFile(filepath.Join(root, "desktop-backend.log"))
	if err != nil || !strings.Contains(string(contents), "[BACKEND_EXIT]") || strings.Contains(string(contents), token) {
		t.Fatalf("incomplete or sensitive diagnostics: %s %v", contents, err)
	}
}

func TestWorkerExitIsReportedBeforeTimeout(t *testing.T) {
	t.Setenv("WX_STUDIO_WORKER_TEST_CHILD", "1")
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(self, "--test-worker-exit")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Wait()
	handle, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(cmd.Process.Pid))
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(handle)
	ln, err := newWorkerListener()
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err = acceptWorker(ctx, ln, syscall.Handle(handle))
	if err == nil || !strings.Contains(err.Error(), "退出码 7") {
		t.Fatalf("worker exit not diagnosed: %v", err)
	}
}

func TestBackendDoesNotInheritUserWXConfiguration(t *testing.T) {
	t.Setenv("WX_CHANNEL_CLOUD_ENABLED", "true")
	t.Setenv("WX_CHANNEL_SECRET_TOKEN", "old-user-token")
	t.Setenv("WX_STUDIO_TEST_PRESERVE", "keep")
	found := false
	for _, item := range backendEnvironment() {
		if strings.HasPrefix(strings.ToUpper(item), "WX_CHANNEL_") {
			t.Fatal("backend inherited user wx_channel override")
		}
		if item == "WX_STUDIO_TEST_PRESERVE=keep" {
			found = true
		}
	}
	if !found {
		t.Fatal("unrelated environment setting removed")
	}
}
