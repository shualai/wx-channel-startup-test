//go:build !windows

package main

import (
	"fmt"
	"os"
)

func chooseDownloadFolder(initial string) (string, bool, error) {
	return "", false, fmt.Errorf("文件夹选择窗口仅支持 Windows，请直接输入保存路径")
}

func replaceSettingsFile(source, destination string) error {
	return os.Rename(source, destination)
}
