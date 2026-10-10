package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const desktopSettingsFile = "settings.json"

type desktopSettings struct {
	DownloadsDir        string `json:"downloadsDir"`
	DefaultDownloadsDir string `json:"defaultDownloadsDir,omitempty"`
	ReconnectRequired   bool   `json:"reconnectRequired,omitempty"`
	RemoteLogEnabled    bool   `json:"remoteLogEnabled"`
	RemoteLogAvailable  bool   `json:"remoteLogAvailable"`
}

func normalizeDownloadsDir(path string) (string, error) {
	if strings.TrimSpace(path) == "" || strings.ContainsAny(path, "\x00\r\n") || !filepath.IsAbs(path) {
		return "", fmt.Errorf("请输入完整的绝对文件夹路径，例如 D:\\视频下载")
	}
	if strings.HasPrefix(path, `\\.\`) || strings.HasPrefix(path, `\\?\`) {
		return "", fmt.Errorf("请选择普通文件夹，不能使用设备路径")
	}
	return filepath.Clean(path), nil
}

func loadDesktopSettings(dataDir string) (desktopSettings, error) {
	settings := desktopSettings{DownloadsDir: filepath.Join(dataDir, "Downloads")}
	path := filepath.Join(dataDir, desktopSettingsFile)
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return settings, nil
	}
	if err != nil {
		return settings, fmt.Errorf("无法读取下载设置：%w", err)
	}
	if !info.Mode().IsRegular() || info.Size() > 64<<10 {
		return settings, fmt.Errorf("下载设置文件无效：%s；程序不会自动覆盖", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return settings, fmt.Errorf("无法读取下载设置：%w", err)
	}
	var saved struct {
		DownloadsDir string `json:"downloadsDir"`
	}
	if err := json.Unmarshal(data, &saved); err != nil {
		return settings, fmt.Errorf("下载设置文件损坏：%s；程序不会自动覆盖：%w", path, err)
	}
	dir, err := normalizeDownloadsDir(saved.DownloadsDir)
	if err != nil {
		return settings, fmt.Errorf("下载设置文件中的保存位置无效：%s；程序不会自动覆盖：%w", path, err)
	}
	settings.DownloadsDir = dir
	return settings, nil
}

func (d *desktop) settings() desktopSettings {
	d.mu.Lock()
	defer d.mu.Unlock()
	return desktopSettings{DownloadsDir: d.downloadsDir, DefaultDownloadsDir: filepath.Join(d.dataDir, "Downloads"), RemoteLogAvailable: d.remoteLogs != nil, RemoteLogEnabled: d.remoteLogs != nil && d.remoteLogs.enabled.Load()}
}

func writableDownloadDirectory(path string) error {
	if err := os.MkdirAll(path, 0700); err != nil {
		return fmt.Errorf("无法创建下载文件夹，请检查路径和访问权限：%w", err)
	}
	probe, err := os.CreateTemp(path, ".wx-channel-write-check-*")
	if err != nil {
		return fmt.Errorf("该文件夹无法写入，请选择有写入权限的保存位置：%w", err)
	}
	defer os.Remove(probe.Name())
	if _, err := probe.WriteString("download destination check\n"); err != nil {
		probe.Close()
		return fmt.Errorf("该文件夹无法写入：%w", err)
	}
	if err := probe.Close(); err != nil {
		return fmt.Errorf("无法完成文件夹写入检查：%w", err)
	}
	return nil
}

// Build the replacement next to the original, flush it, then atomically publish
// it. A rejected write never destroys an existing (including damaged) settings file.
func writeDesktopSettings(dataDir, downloadsDir string) error {
	if _, err := loadDesktopSettings(dataDir); err != nil {
		return err
	}
	data, err := json.MarshalIndent(struct {
		DownloadsDir string `json:"downloadsDir"`
	}{downloadsDir}, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dataDir, 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dataDir, ".settings-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return replaceSettingsFile(tmp.Name(), filepath.Join(dataDir, desktopSettingsFile))
}

func (d *desktop) handleSaveSettings(w http.ResponseWriter, r *http.Request) {
	var input struct {
		DownloadsDir string `json:"downloadsDir"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		writeError(w, 400, "下载设置格式无效。")
		return
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		writeError(w, 400, "下载设置格式无效。")
		return
	}
	dir, err := normalizeDownloadsDir(input.DownloadsDir)
	if err != nil {
		writeError(w, 400, err.Error())
		return
	}
	d.operations.Lock()
	defer d.operations.Unlock()
	d.mu.Lock()
	current := d.downloadsDir
	starting := d.starting
	running := d.child != nil && d.child.running()
	d.mu.Unlock()
	if dir == current {
		writeJSON(w, 200, d.settings())
		return
	}
	if starting {
		writeError(w, 409, "服务正在启动，请等待启动完成后再修改保存位置。")
		return
	}
	if running {
		if err := d.requireIdleDownloads(); err != nil {
			writeError(w, 409, err.Error())
			return
		}
	}
	// Check persisted data before creating the requested directory or stopping
	// the service. Do not silently replace a damaged file edited outside the app.
	if _, err := loadDesktopSettings(d.dataDir); err != nil {
		writeError(w, 500, err.Error())
		return
	}
	if err := writableDownloadDirectory(dir); err != nil {
		writeError(w, 400, err.Error())
		return
	}
	if running {
		if err := d.disconnectOwned(); err != nil {
			writeError(w, 409, err.Error())
			return
		}
	}
	if err := writeDesktopSettings(d.dataDir, dir); err != nil {
		writeError(w, 500, "保存下载设置失败，原位置未改变："+err.Error())
		return
	}
	d.mu.Lock()
	d.downloadsDir = dir
	d.mu.Unlock()
	settings := d.settings()
	settings.ReconnectRequired = running
	writeJSON(w, 200, settings)
}

// The backend must positively report a complete snapshot. In particular, a
// paused batch has no running transfers but still owns pending partial files.
func (d *desktop) requireIdleDownloads() error {
	req, err := http.NewRequest(http.MethodGet, "http://127.0.0.1:"+strconv.Itoa(d.port)+"/__wx_channels_api/batch_progress", nil)
	if err != nil {
		return err
	}
	req.Header.Set("X-Local-Auth", d.backendToken)
	resp, err := d.client.Do(req)
	if err != nil {
		return fmt.Errorf("无法确认下载任务状态，保存位置未改变；请稍后重试")
	}
	defer resp.Body.Close()
	var envelope struct {
		Code *int `json:"code"`
		Data *struct {
			Total     *int  `json:"total"`
			Running   *int  `json:"running"`
			IsRunning *bool `json:"isRunning"`
			Tasks     []struct {
				Status string `json:"status"`
			} `json:"tasks"`
		} `json:"data"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&envelope) != nil || envelope.Code == nil || *envelope.Code != 0 || envelope.Data == nil || envelope.Data.Total == nil || envelope.Data.Running == nil || envelope.Data.IsRunning == nil {
		return fmt.Errorf("无法确认下载任务状态，保存位置未改变；请稍后重试")
	}
	state := envelope.Data
	if *state.Total < 0 || len(state.Tasks) != *state.Total {
		return fmt.Errorf("下载任务状态不完整，保存位置未改变；请稍后重试")
	}
	if *state.IsRunning || *state.Running != 0 {
		return fmt.Errorf("还有下载任务正在运行，请等待完成后再修改保存位置")
	}
	for _, task := range state.Tasks {
		if task.Status != "done" && task.Status != "failed" {
			return fmt.Errorf("还有未完成或已暂停的下载任务，请完成或清空当前批次后再修改保存位置")
		}
	}
	return nil
}
