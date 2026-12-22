// Package skillcache installs immutable, explicitly selected Skill Hub packages.
// It never executes package scripts or registers cached skills globally.
package skillcache

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"gateai_aicp/packages/local-conversation-contract/protocol"
	"gopkg.in/yaml.v2"
)

const maxExpanded = 100 << 20
const maxEntries = 2000

type Installed struct{ Name, Path string }
type Cache struct {
	root     string
	client   *http.Client
	maxBytes int64
}
type manifest struct {
	Name  string
	Files map[string]string
}

func New(root string, client *http.Client) *Cache {
	if client == nil {
		client = &http.Client{Timeout: 90 * time.Second}
	}
	copy := *client
	copy.CheckRedirect = func(r *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("too many redirects")
		}
		return checkURL(r.URL)
	}
	return &Cache{root: root, client: &copy, maxBytes: 500 << 20}
}

func checkURL(u *url.URL) error {
	if u.Scheme != "https" || u.Host == "" || u.User != nil {
		return errors.New("Skill 下载地址必须为 HTTPS")
	}
	return nil
}

func privateDir(p string) error {
	if err := os.MkdirAll(p, 0700); err != nil {
		return err
	}
	info, err := os.Lstat(p)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("unsafe skill cache directory")
	}
	return os.Chmod(p, 0700)
}

func (c *Cache) Install(ctx context.Context, ref protocol.SkillRef, downloadURL string) (Installed, error) {
	if err := ctx.Err(); err != nil {
		return Installed{}, err
	}
	if err := ref.ValidatePackage(); err != nil {
		return Installed{}, err
	}
	if err := privateDir(c.root); err != nil {
		return Installed{}, err
	}
	// A process-shared lock also makes capacity checks and cache publication atomic.
	fd, err := syscall.Open(filepath.Join(c.root, ".lock"), syscall.O_CREAT|syscall.O_RDWR|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return Installed{}, err
	}
	defer syscall.Close(fd)
	for {
		err = syscall.Flock(fd, syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			break
		}
		if err != syscall.EWOULDBLOCK && err != syscall.EAGAIN {
			return Installed{}, err
		}
		select {
		case <-ctx.Done():
			return Installed{}, ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
	defer syscall.Flock(fd, syscall.LOCK_UN)
	key := fmt.Sprintf("%x", sha256.Sum256([]byte(ref.SkillID+"\x00"+ref.Version+"\x00"+ref.Digest)))
	target := filepath.Join(c.root, key)
	if _, err := os.Lstat(target); err == nil {
		return readInstalled(target)
	} else if !os.IsNotExist(err) {
		return Installed{}, err
	}
	used, err := directorySize(c.root)
	if err != nil {
		return Installed{}, err
	}
	if used >= c.maxBytes {
		return Installed{}, errors.New("Skill 缓存已满，请在停止相关执行后清理不用的缓存再重试")
	}
	u, err := url.Parse(downloadURL)
	if err != nil {
		return Installed{}, errors.New("invalid skill download URL")
	}
	if err = checkURL(u); err != nil {
		return Installed{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, downloadURL, nil)
	if err != nil {
		return Installed{}, errors.New("invalid skill download request")
	}
	response, err := c.client.Do(req)
	if err != nil {
		return Installed{}, errors.New("Skill 包下载失败，请检查网络后重试")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return Installed{}, fmt.Errorf("Skill 包下载失败（HTTP %d），请重试", response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, protocol.MaxSkillPackageBytes+1))
	if err != nil {
		return Installed{}, errors.New("Skill 包下载中断")
	}
	if len(body) > protocol.MaxSkillPackageBytes {
		return Installed{}, errors.New("Skill 包超过 20 MiB 限制")
	}
	if fmt.Sprintf("%x", sha256.Sum256(body)) != ref.Digest {
		return Installed{}, errors.New("Skill 包摘要不匹配，请重新选择 Skill")
	}
	temp, err := os.MkdirTemp(c.root, ".install-")
	if err != nil {
		return Installed{}, err
	}
	defer func() {
		// Only this unpublished temporary tree is made writable for cleanup.
		_ = filepath.WalkDir(temp, func(p string, d fs.DirEntry, err error) error {
			if err == nil && d.IsDir() {
				return os.Chmod(p, 0700)
			}
			return err
		})
		_ = os.RemoveAll(temp)
	}()
	if err = extract(ctx, body, temp); err != nil {
		return Installed{}, err
	}
	size, err := directorySize(temp)
	if err != nil {
		return Installed{}, err
	}
	if used+size > c.maxBytes {
		return Installed{}, errors.New("Skill 缓存已满，请在停止相关执行后清理不用的缓存再重试")
	}
	if err = ctx.Err(); err != nil {
		return Installed{}, err
	}
	installed, err := readInstalled(temp)
	if err != nil {
		return Installed{}, err
	}
	// Packages are shared resources, not a script's working/output directory.
	// In particular, Python must not add __pycache__ beside cached source files.
	if err = filepath.WalkDir(temp, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		// Darwin requires write access to a directory while renaming it.
		if p == temp {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		mode := os.FileMode(0400)
		if d.IsDir() || info.Mode()&0111 != 0 {
			mode = 0500
		}
		return os.Chmod(p, mode)
	}); err != nil {
		return Installed{}, err
	}
	if err = os.Rename(temp, target); err != nil {
		return Installed{}, err
	}
	if err = os.Chmod(target, 0500); err != nil {
		_ = os.Rename(target, temp)
		return Installed{}, err
	}
	installed.Path = filepath.Join(target, "SKILL.md")
	return installed, nil
}

func directorySize(root string) (int64, error) {
	var size int64
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type()&os.ModeSymlink != 0 {
			return errors.New("symlink in skill cache")
		}
		if !d.IsDir() {
			i, e := d.Info()
			if e != nil {
				return e
			}
			if !i.Mode().IsRegular() {
				return errors.New("non-regular file in skill cache")
			}
			size += i.Size()
		}
		return nil
	})
	return size, err
}

func extract(ctx context.Context, body []byte, root string) error {
	z, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		return errors.New("Skill 包不是有效 ZIP")
	}
	if len(z.File) > maxEntries {
		return errors.New("Skill 包文件数量超过限制")
	}
	seen := map[string]bool{}
	skillPath := ""
	var declared uint64
	for _, f := range z.File {
		name := strings.TrimSuffix(f.Name, "/")
		if name == "" || path.IsAbs(name) || strings.ContainsAny(name, "\\:\x00") || path.Clean(name) != name || name == ".." || strings.HasPrefix(name, "../") || f.Mode()&os.ModeSymlink != 0 || (!f.FileInfo().IsDir() && !f.Mode().IsRegular()) {
			return errors.New("Skill ZIP 含不安全路径或链接")
		}
		key := strings.ToLower(name)
		if seen[key] {
			return errors.New("Skill ZIP 含重复路径")
		}
		seen[key] = true
		if !f.FileInfo().IsDir() {
			if f.UncompressedSize64 > maxExpanded || declared > maxExpanded-f.UncompressedSize64 {
				return errors.New("Skill 解压大小超过限制")
			}
			declared += f.UncompressedSize64
		}
		if path.Base(name) == "SKILL.md" && !f.FileInfo().IsDir() {
			if skillPath != "" {
				return errors.New("Skill 包必须只包含一个 SKILL.md")
			}
			skillPath = name
		}
	}
	if skillPath == "" {
		return errors.New("Skill 包缺少 SKILL.md")
	}
	prefix := path.Dir(skillPath)
	if prefix == "." {
		prefix = ""
	} else {
		prefix += "/"
	}
	m := manifest{Files: map[string]string{}}
	var expanded int64
	for _, f := range z.File {
		if err := ctx.Err(); err != nil {
			return err
		}
		if f.FileInfo().IsDir() {
			continue
		}
		if !strings.HasPrefix(f.Name, prefix) {
			return errors.New("Skill 包含根目录以外的文件")
		}
		name := strings.TrimPrefix(f.Name, prefix)
		if strings.EqualFold(name, ".package-manifest.json") {
			return errors.New("reserved skill package path")
		}
		r, err := f.Open()
		if err != nil {
			return err
		}
		data, err := io.ReadAll(io.LimitReader(r, maxExpanded-expanded+1))
		r.Close()
		if err != nil {
			return err
		}
		expanded += int64(len(data))
		if expanded > maxExpanded {
			return errors.New("Skill 解压大小超过限制")
		}
		target := filepath.Join(root, filepath.FromSlash(name))
		if err = os.MkdirAll(filepath.Dir(target), 0700); err != nil {
			return err
		}
		mode := os.FileMode(0600)
		if f.Mode()&0111 != 0 {
			mode = 0700
		}
		if err = os.WriteFile(target, data, mode); err != nil {
			return err
		}
		m.Files[name] = fmt.Sprintf("%x", sha256.Sum256(data))
		if name == "SKILL.md" {
			if len(data) > 128<<10 {
				return errors.New("SKILL.md 超过 128 KiB 限制")
			}
			text := strings.ReplaceAll(string(data), "\r\n", "\n")
			parts := strings.SplitN(text, "\n---", 3)
			if !strings.HasPrefix(text, "---\n") || len(parts) < 2 {
				return errors.New("SKILL.md 缺少 YAML 元数据")
			}
			var meta struct {
				Name        string `yaml:"name"`
				Description string `yaml:"description"`
			}
			if yaml.Unmarshal([]byte(strings.TrimPrefix(parts[0], "---\n")), &meta) != nil || !regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$`).MatchString(meta.Name) || strings.TrimSpace(meta.Description) == "" {
				return errors.New("SKILL.md 的 name 或 description 无效")
			}
			m.Name = meta.Name
		}
	}
	data, _ := json.Marshal(m)
	return os.WriteFile(filepath.Join(root, ".package-manifest.json"), data, 0600)
}

func readInstalled(root string) (Installed, error) {
	fail := func() (Installed, error) {
		return Installed{}, errors.New("Skill 缓存损坏，请停止相关执行并清理该缓存后重试")
	}
	if size, err := directorySize(root); err != nil || size > maxExpanded+(4<<20) {
		return fail()
	}
	raw, err := os.ReadFile(filepath.Join(root, ".package-manifest.json"))
	if err != nil {
		return fail()
	}
	var m manifest
	if json.Unmarshal(raw, &m) != nil || m.Name == "" || m.Files["SKILL.md"] == "" {
		return fail()
	}
	if err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		relative, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		name := filepath.ToSlash(relative)
		if name != ".package-manifest.json" && m.Files[name] == "" {
			return errors.New("unexpected cached file")
		}
		return nil
	}); err != nil {
		return fail()
	}
	for name, digest := range m.Files {
		if path.IsAbs(name) || name == ".." || path.Clean(name) != name || strings.HasPrefix(name, "../") || strings.Contains(name, "\\") {
			return fail()
		}
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
		if err != nil || fmt.Sprintf("%x", sha256.Sum256(data)) != digest {
			return fail()
		}
	}
	return Installed{Name: m.Name, Path: filepath.Join(root, "SKILL.md")}, nil
}
