package platform

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/md5"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// SkillManager Skill 组件管理器
type SkillManager struct {
	baseDir    string
	httpClient *http.Client
}

func NewSkillManager(baseDir string, httpClient *http.Client) *SkillManager {
	return &SkillManager{
		baseDir:    baseDir,
		httpClient: httpClient,
	}
}

// Install installs or updates a skill from a download URL.
// If the skill is already installed with the same checksum, it skips installation.
func (m *SkillManager) Install(ctx context.Context, info *ComponentInfo) error {
	if !m.NeedInstall(info) {
		return nil
	}

	if info.DownloadURL == "" {
		return fmt.Errorf("skill %s has no download URL", info.Key)
	}

	// Download the zip
	zipData, err := m.download(ctx, info.DownloadURL)
	if err != nil {
		// Agent 绑定的 Skill 可能已经存在于本机，而远端下载地址会在
		// 资源迁移/签名过期期间短暂返回 404。保留可用的本地版本，
		// 避免因为补充 Skill 下载失败而阻断 Codex/Claude 启动。
		var statusErr *skillDownloadHTTPError
		if errors.As(err, &statusErr) && statusErr.StatusCode == http.StatusNotFound && hasValidSkillRoot(filepath.Join(m.baseDir, info.Key)) {
			return nil
		}
		return fmt.Errorf("下载 skill %s 失败: %w", info.Key, err)
	}

	// Install to target directory (overwrite if exists)
	dir := filepath.Join(m.baseDir, info.Key)
	if err := m.extractZip(zipData, dir); err != nil {
		return fmt.Errorf("解压 skill %s 失败: %w", info.Key, err)
	}

	// Write checksum file for future verification
	if info.Checksum != "" {
		checksumFile := filepath.Join(dir, ".checksum")
		if err := os.WriteFile(checksumFile, []byte(info.Checksum), 0644); err != nil {
			// Non-fatal: just log
		}
	}

	return nil
}

type skillDownloadHTTPError struct {
	StatusCode int
}

func (e *skillDownloadHTTPError) Error() string {
	return fmt.Sprintf("download failed: status %d", e.StatusCode)
}

// NeedInstall checks if a skill needs to be installed.
// A valid local skill is reusable even when it has no recorded checksum. This
// avoids downloading it on every launch; managed installations with a local
// checksum still get normal remote version validation.
func (m *SkillManager) NeedInstall(info *ComponentInfo) bool {
	dir := filepath.Join(m.baseDir, info.Key)

	// 目录存在但根部没有 SKILL.md 仍属于无效安装，需要重新安装修复。
	if !hasValidSkillRoot(dir) {
		return true
	}

	// Remote checksum is empty, skip installation
	if info.Checksum == "" {
		return false
	}

	// A local skill without a checksum is still a usable installation. It may
	// not participate in automatic updates, but it must not block startup or
	// trigger a remote download on every launch.
	checksumFile := filepath.Join(dir, ".checksum")
	localChecksum, err := os.ReadFile(checksumFile)
	if err != nil {
		return false
	}

	// Compare checksums
	return strings.TrimSpace(string(localChecksum)) != info.Checksum
}

// Uninstall removes a skill directory.
func (m *SkillManager) Uninstall(ctx context.Context, info *ComponentInfo) error {
	dir := filepath.Join(m.baseDir, info.Key)
	return os.RemoveAll(dir)
}

// IsInstalled checks whether the skill has a discoverable root SKILL.md.
func (m *SkillManager) IsInstalled(ctx context.Context, info *ComponentInfo) bool {
	dir := filepath.Join(m.baseDir, info.Key)
	return hasValidSkillRoot(dir)
}

// HealthCheck always returns true for SkillManager.
func (m *SkillManager) HealthCheck(ctx context.Context) bool {
	return true
}

// ListInstalled returns all installed skills.
func (m *SkillManager) ListInstalled(ctx context.Context) []*ComponentInfo {
	entries, err := os.ReadDir(m.baseDir)
	if err != nil {
		return nil
	}
	var skills []*ComponentInfo
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			skills = append(skills, &ComponentInfo{
				Type: "skill",
				Key:  e.Name(),
			})
		}
	}
	return skills
}

func (m *SkillManager) download(ctx context.Context, url string) ([]byte, error) {
	// 使用独立的超时 context，不受调用方 ctx 取消的影响
	reqCtx, cancel := context.WithTimeout(context.Background(), m.httpClient.Timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := m.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, &skillDownloadHTTPError{StatusCode: resp.StatusCode}
	}

	return io.ReadAll(resp.Body)
}

func (m *SkillManager) extractZip(zipData []byte, destDir string) error {
	reader, err := zip.NewReader(bytes.NewReader(zipData), int64(len(zipData)))
	if err != nil {
		return fmt.Errorf("invalid zip: %w", err)
	}

	destDir = filepath.Clean(destDir)
	stripPrefix, err := detectUniqueSkillRootPrefix(reader.File)
	if err != nil {
		return err
	}
	parentDir := filepath.Dir(destDir)
	if err := os.MkdirAll(parentDir, 0755); err != nil {
		return err
	}
	tempDir, err := os.MkdirTemp(parentDir, "."+filepath.Base(destDir)+"-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tempDir)

	for _, f := range reader.File {
		if isIgnoredZipEntry(f.Name) {
			continue
		}
		cleanName, err := cleanSkillArchivePath(f.Name)
		if err != nil {
			return err
		}
		if cleanName == "" {
			continue
		}
		relPath := cleanName
		if stripPrefix != "" {
			prefix := stripPrefix + "/"
			if cleanName == stripPrefix {
				continue
			}
			if !strings.HasPrefix(cleanName, prefix) {
				continue
			}
			relPath = strings.TrimPrefix(cleanName, prefix)
		}
		installPath := filepath.Join(tempDir, filepath.FromSlash(relPath))

		if !strings.HasPrefix(installPath, tempDir+string(os.PathSeparator)) && installPath != tempDir {
			return fmt.Errorf("illegal file path: %s", f.Name)
		}

		baseName := filepath.Base(installPath)
		if strings.HasPrefix(baseName, ".") && baseName != ".checksum" {
			continue
		}

		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(installPath, f.Mode()); err != nil {
				return err
			}
			continue
		}

		if err := os.MkdirAll(filepath.Dir(installPath), 0755); err != nil {
			return err
		}

		if err := m.extractFile(f, installPath); err != nil {
			return err
		}
	}
	if !hasValidSkillRoot(tempDir) {
		return fmt.Errorf("skill package must install exactly one root SKILL.md")
	}
	if err := os.RemoveAll(destDir); err != nil {
		return err
	}
	if err := os.Rename(tempDir, destDir); err != nil {
		return err
	}
	return nil
}

func (m *SkillManager) extractFile(f *zip.File, destPath string) error {
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()

	outFile, err := os.Create(destPath)
	if err != nil {
		return err
	}
	defer outFile.Close()

	if _, err := io.Copy(outFile, rc); err != nil {
		return err
	}
	return nil
}

func detectUniqueSkillRootPrefix(files []*zip.File) (string, error) {
	skillPath := ""
	for _, f := range files {
		if f == nil || f.FileInfo().IsDir() || isIgnoredZipEntry(f.Name) {
			continue
		}
		cleanName, err := cleanSkillArchivePath(f.Name)
		if err != nil {
			return "", err
		}
		if !strings.EqualFold(path.Base(cleanName), "SKILL.md") {
			continue
		}
		if skillPath != "" {
			return "", fmt.Errorf("skill package must contain exactly one SKILL.md")
		}
		skillPath = cleanName
	}
	if skillPath == "" {
		return "", fmt.Errorf("skill package must contain SKILL.md")
	}
	prefix := path.Dir(skillPath)
	if prefix == "." {
		return "", nil
	}
	return prefix, nil
}

func cleanSkillArchivePath(name string) (string, error) {
	normalized := strings.ReplaceAll(strings.TrimSpace(name), "\\", "/")
	if normalized == "" {
		return "", nil
	}
	if strings.HasPrefix(normalized, "/") {
		return "", fmt.Errorf("illegal file path: %s", name)
	}
	cleanName := strings.Trim(normalized, "/")
	if cleanName == "" {
		return "", nil
	}
	cleaned := path.Clean(cleanName)
	if cleaned != cleanName || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", fmt.Errorf("illegal file path: %s", name)
	}
	return cleaned, nil
}

func isIgnoredZipEntry(name string) bool {
	parts := strings.Split(strings.Trim(filepath.ToSlash(name), "/"), "/")
	for _, part := range parts {
		normalized := strings.ToLower(strings.TrimSpace(part))
		switch normalized {
		case "", "__macosx", ".ds_store":
			return true
		}
		if strings.HasPrefix(normalized, "._") {
			return true
		}
	}
	return false
}

func hasValidSkillRoot(dir string) bool {
	info, err := os.Stat(filepath.Join(dir, "SKILL.md"))
	return err == nil && !info.IsDir()
}

// CalculateChecksum computes MD5 of all files in a skill directory.
func CalculateChecksum(dir string) (string, error) {
	h := md5.New()
	err := filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return nil
		}
		relPath, _ := filepath.Rel(dir, path)
		h.Write([]byte(relPath))
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		h.Write(data)
		return nil
	})
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}
