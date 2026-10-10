package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"fmt"
	"hash/crc32"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

type bundlePaths struct {
	Backend string
	WebRoot string
}

// The distribution contains one EXE. Its immutable payload is prepared in a
// versioned private cache; persisted settings, databases and videos stay outside.
func prepareBundledAssets(dataDir string, payload []byte) (bundlePaths, error) {
	archive, err := zip.NewReader(bytes.NewReader(payload), int64(len(payload)))
	if err != nil {
		return bundlePaths{}, fmt.Errorf("软件内置文件损坏，请重新下载程序：%w", err)
	}
	files, err := validateBundle(archive)
	if err != nil {
		return bundlePaths{}, err
	}
	root, err := filepath.Abs(filepath.Join(dataDir, "runtime"))
	if err != nil {
		return bundlePaths{}, err
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		return bundlePaths{}, fmt.Errorf("无法准备软件运行目录：%w", err)
	}
	if info, err := os.Lstat(root); err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return bundlePaths{}, fmt.Errorf("软件运行目录不可用")
	}
	hash := sha256.Sum256(payload)
	version := fmt.Sprintf("%x", hash[:16])
	canonical := filepath.Join(root, version)
	candidates := []string{canonical}
	entries, err := os.ReadDir(root)
	if err != nil {
		return bundlePaths{}, err
	}
	for _, entry := range entries {
		if entry.IsDir() && strings.HasPrefix(entry.Name(), version+"-") {
			candidates = append(candidates, filepath.Join(root, entry.Name()))
		}
	}
	for _, candidate := range candidates {
		if bundleCacheValid(candidate, files) {
			return pathsForBundle(candidate), nil
		}
	}
	stage, err := os.MkdirTemp(root, version+"-")
	if err != nil {
		return bundlePaths{}, err
	}
	keep := false
	defer func() {
		if !keep {
			_ = os.RemoveAll(stage)
		}
	}()
	for _, file := range files {
		if err := extractBundleFile(stage, file); err != nil {
			return bundlePaths{}, fmt.Errorf("准备软件文件失败：%w", err)
		}
	}
	if err := os.Rename(stage, canonical); err == nil {
		return pathsForBundle(canonical), nil
	}
	// A second launch may have finished first. Use its complete cache. If the
	// previous cache is damaged or locked, retain this repaired copy instead of
	// modifying files another workbench may still be using.
	if bundleCacheValid(canonical, files) {
		return pathsForBundle(canonical), nil
	}
	keep = true
	return pathsForBundle(stage), nil
}

func pathsForBundle(root string) bundlePaths {
	return bundlePaths{Backend: filepath.Join(root, "wx_channel.exe"), WebRoot: filepath.Join(root, "web")}
}

func validateBundle(archive *zip.Reader) ([]*zip.File, error) {
	if len(archive.File) > 256 {
		return nil, fmt.Errorf("软件内置文件数量异常")
	}
	var files []*zip.File
	var total uint64
	seen := map[string]bool{}
	for _, file := range archive.File {
		name := strings.TrimSuffix(file.Name, "/")
		if !fs.ValidPath(name) || strings.ContainsAny(name, `\:<>|"?*`) {
			return nil, fmt.Errorf("软件内置文件路径无效")
		}
		for _, part := range strings.Split(name, "/") {
			if strings.HasSuffix(part, ".") || strings.HasSuffix(part, " ") {
				return nil, fmt.Errorf("软件内置文件路径无效")
			}
		}
		allowed := name == "wx_channel.exe" || name == "LICENSE" || name == "使用说明.md" || name == "web" || strings.HasPrefix(name, "web/")
		if !allowed || file.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("软件内置文件类型无效")
		}
		if file.FileInfo().IsDir() {
			continue
		}
		key := strings.ToLower(name)
		if seen[key] || !file.Mode().IsRegular() {
			return nil, fmt.Errorf("软件内置文件重复或类型无效")
		}
		seen[key] = true
		if file.UncompressedSize64 > 128<<20 || total > (128<<20)-file.UncompressedSize64 {
			return nil, fmt.Errorf("软件内置文件大小异常")
		}
		total += file.UncompressedSize64
		files = append(files, file)
	}
	if !seen["wx_channel.exe"] || !seen["web/studio.html"] {
		return nil, fmt.Errorf("软件内置文件不完整")
	}
	return files, nil
}

func bundleCacheValid(root string, files []*zip.File) bool {
	info, err := os.Lstat(root)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return false
	}
	for _, file := range files {
		target := root
		for _, part := range strings.Split(file.Name, "/") {
			target = filepath.Join(target, part)
			info, err = os.Lstat(target)
			if err != nil || info.Mode()&os.ModeSymlink != 0 {
				return false
			}
		}
		if !info.Mode().IsRegular() || uint64(info.Size()) != file.UncompressedSize64 {
			return false
		}
		reader, err := os.Open(target)
		if err != nil {
			return false
		}
		hash := crc32.NewIEEE()
		n, copyErr := io.Copy(hash, io.LimitReader(reader, int64(file.UncompressedSize64)+1))
		closeErr := reader.Close()
		if copyErr != nil || closeErr != nil || uint64(n) != file.UncompressedSize64 || hash.Sum32() != file.CRC32 {
			return false
		}
	}
	return true
}

func extractBundleFile(root string, file *zip.File) error {
	target := filepath.Join(root, filepath.FromSlash(file.Name))
	if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
		return err
	}
	reader, err := file.Open()
	if err != nil {
		return err
	}
	defer reader.Close()
	mode := os.FileMode(0600)
	if file.Name == "wx_channel.exe" {
		mode = 0700
	}
	writer, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	n, copyErr := io.Copy(writer, io.LimitReader(reader, int64(file.UncompressedSize64)+1))
	closeErr := writer.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	if uint64(n) != file.UncompressedSize64 {
		return fmt.Errorf("内置文件长度不匹配")
	}
	return nil
}
