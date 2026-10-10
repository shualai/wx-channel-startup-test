package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"strconv"
	"sync/atomic"
	"time"
)

type desktopHostOptions struct {
	Backend, WebRoot, DataDir string
	BackendPort               int
	Addresses                 []string
	NoBrowser, ManualConnect  bool
}

type desktopHost struct {
	app       *desktop
	server    *http.Server
	listener  net.Listener
	serverErr chan error
	origin    string
}

func (h *desktopHost) close() {
	if h.app.windows != nil {
		h.app.windows.stop()
	}
	h.app.close()
	_ = h.server.Close()
	_ = h.listener.Close()
}

// Keep the normal OS-assigned port, with low loopback-only alternatives for
// environments where that port cannot be reached. Explicit ports never move.
func desktopListenAddresses(address string, explicit bool, backendPort int) []string {
	addresses := []string{address}
	if address != "127.0.0.1:0" || explicit {
		return addresses
	}
	for port := 17625; len(addresses) < 3; port++ {
		if port != backendPort && port != backendPort+1 {
			addresses = append(addresses, "127.0.0.1:"+strconv.Itoa(port))
		}
	}
	return addresses
}

func startDesktopHost(ctx context.Context, options desktopHostOptions) (*desktopHost, error) {
	return startDesktopHostWithCheck(ctx, options, checkDesktopUI)
}

func startDesktopHostWithCheck(ctx context.Context, options desktopHostOptions, check func(context.Context, string) error) (*desktopHost, error) {
	var last error
	for attempt, address := range options.Addresses {
		if ctx.Err() != nil {
			break
		}
		host, _, err := net.SplitHostPort(address)
		if err != nil || host != "127.0.0.1" {
			return nil, fmt.Errorf("桌面服务仅允许监听 127.0.0.1")
		}
		listener, err := net.Listen("tcp4", address)
		if err != nil {
			last = fmt.Errorf("无法监听本机地址 %s：%w", address, err)
			log.Printf("Desktop UI listener failed: %v", last)
			continue
		}
		origin := "http://" + listener.Addr().String()
		app, err := newDesktop(options.Backend, options.WebRoot, options.DataDir, options.BackendPort, origin)
		if err != nil {
			_ = listener.Close()
			return nil, err
		}
		app.configureAutoConnect(options.NoBrowser, options.ManualConnect)
		if !options.NoBrowser {
			app.windows = newWindowLifetime(desktopWindowTimeouts, app.windowDownloadsBusy)
		}
		var startupFinished atomic.Bool
		server := &http.Server{
			Handler: logUIRequests(app, log.Default()), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second,
			ErrorLog: log.New(log.Writer(), "Desktop HTTP server: ", log.LstdFlags),
			ConnState: func(conn net.Conn, state http.ConnState) {
				if state == http.StateNew && !startupFinished.Load() {
					log.Printf("Desktop UI accepted loopback connection; local=%s remote=%s", conn.LocalAddr(), conn.RemoteAddr())
				}
			},
		}
		result := &desktopHost{app: app, server: server, listener: listener, serverErr: make(chan error, 1), origin: origin}
		go func() { result.serverErr <- server.Serve(listener) }()
		log.Printf("Desktop UI listening at %s; automatic service startup=%t (after window connects)", origin, app.autoConnect.status().AutoConnectEnabled)
		log.Printf("Desktop UI startup attempt=%d webRoot=%q", attempt+1, app.webRoot)
		checkCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		checked := make(chan error, 1)
		go func() { checked <- check(checkCtx, origin) }()
		serverStopped := false
		checkFinished := false
		select {
		case err = <-checked:
			checkFinished = true
		case serveErr := <-result.serverErr:
			serverStopped = true
			err = fmt.Errorf("本机页面服务已退出：%w", serveErr)
		case <-checkCtx.Done():
			err = &startupNetworkError{Address: listener.Addr().String(), Resource: "/studio", Attempts: 1, Err: checkCtx.Err()}
		}
		cancel()
		if !checkFinished {
			// The checker observes this context for both dial/read and retry waits.
			// Join it before closing or replacing the host so no health request
			// can outlive its listener and obscure the final diagnostic.
			checkErr := <-checked
			if !serverStopped && checkErr != nil {
				err = checkErr
			}
		}
		startupFinished.Store(true)
		if err == nil {
			log.Printf("Desktop UI startup check passed")
			return result, nil
		}
		last = err
		log.Printf("Desktop UI startup check failed: %v", err)
		result.close()
		var transportError *startupNetworkError
		if !serverStopped && !errors.As(err, &transportError) {
			return nil, err
		}
		if attempt+1 < len(options.Addresses) && ctx.Err() == nil {
			log.Printf("Desktop UI retrying on alternate loopback port: %s", options.Addresses[attempt+1])
		}
	}
	if last == nil {
		last = ctx.Err()
	}
	if last == nil {
		last = errors.New("未配置本机监听地址")
	}
	return nil, fmt.Errorf("本机页面服务未能启动（已检查本机端口）。%w", last)
}
