package main

import (
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

const nativeOrigin = "http://wails.localhost"

type nativeWindowOptions struct {
	Backend, WebRoot, DataDir string
	BackendPort               int
	ManualConnect             bool
	RemoteLogs                *remoteLogUploader
}

// Validate the extracted payload without making a TCP connection to ourselves.
func validateNativeAssets(root string) error {
	entry, err := os.ReadFile(filepath.Join(root, "studio.html"))
	if err != nil {
		return fmt.Errorf("无法读取内嵌界面：%w", err)
	}
	resources, err := desktopUIResources(entry)
	if err != nil {
		return err
	}
	for _, resource := range resources {
		u, err := url.Parse(resource.uri)
		if err != nil {
			return err
		}
		info, err := os.Stat(filepath.Join(root, filepath.FromSlash(strings.TrimPrefix(u.Path, "/"))))
		if err != nil {
			return fmt.Errorf("缺少内嵌界面资源 %s：%w", resource.path, err)
		}
		if !info.Mode().IsRegular() || info.Size() == 0 {
			return fmt.Errorf("内嵌界面资源无效：%s", resource.path)
		}
	}
	return nil
}

// Wails intercepts these requests inside WebView2 and calls this handler in
// process. The virtual origin is not an HTTP listener or a DNS dependency.
func nativeUIHandler(app *desktop) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" || r.URL.Path == "/index.html" {
			copy := r.Clone(r.Context())
			u := *r.URL
			u.Path = "/studio"
			copy.URL = &u
			copy.RequestURI = "/studio"
			app.ServeHTTP(w, copy)
			return
		}
		app.ServeHTTP(w, r)
	})
}
