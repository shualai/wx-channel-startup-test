package services

import "wx_channel/internal/version"

// CheckUpdateResult 包含版本检查结果
type CheckUpdateResult struct {
	CurrentVersion       string `json:"currentVersion"`
	LatestVersion        string `json:"latestVersion"`
	HasUpdate            bool   `json:"hasUpdate"`
	ReleaseNotes         string `json:"releaseNotes"`
	DownloadURL          string `json:"downloadURL"`
	PublishedAt          string `json:"publishedAt"`
	UpdateEnabled        bool   `json:"updateEnabled"`
	UpdateDisabledReason string `json:"updateDisabledReason"`
}

// VersionService reports local version information without network access.
type VersionService struct{}

// NewVersionService 创建一个新的 VersionService
func NewVersionService() *VersionService {
	return &VersionService{}
}

// CheckUpdate never contacts a release server or advertises a backend-only
// update, which could replace this distribution with an incompatible binary.
func (s *VersionService) CheckUpdate() (*CheckUpdateResult, error) {
	return &CheckUpdateResult{
		CurrentVersion:       version.Current,
		UpdateEnabled:        false,
		UpdateDisabledReason: version.UpdateDisabledReason,
	}, nil
}
