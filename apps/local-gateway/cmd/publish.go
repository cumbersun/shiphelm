package cmd

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"

	"gateai_aicp/apps/local-gateway/internal/pkg/s3"

	"github.com/joho/godotenv"
	"github.com/spf13/cobra"
)

// 与 install.sh 一致的多平台后缀
var publishPlatforms = []string{"linux-amd64", "linux-arm64", "darwin-amd64", "darwin-arm64"}

const (
	envPublishBucket         = "GATE_CODRIVER_PUBLISH_S3_Bucket"
	envPublishRegion         = "GATE_CODRIVER_PUBLISH_S3_Region"
	envPublishProvider       = "GATE_CODRIVER_PUBLISH_S3_Provider"
	envPublishEndpoint       = "GATE_CODRIVER_PUBLISH_S3_Endpoint"
	envPublishAccessKey      = "GATE_CODRIVER_PUBLISH_S3_AccessKey"
	envPublishSecretKey      = "GATE_CODRIVER_PUBLISH_S3_SecretKey"
	envPublishBaseURL        = "GATE_CODRIVER_PUBLISH_S3_BaseURL"
	envPublishBasePath       = "GATE_CODRIVER_PUBLISH_S3_BasePath"
	envPublishFolder         = "GATE_CODRIVER_PUBLISH_S3_Folder"
	envS3InstallSh           = "GATE_CODRIVER_S3_INSTALL_SH_PATH"
	envS3UninstallSh         = "GATE_CODRIVER_S3_UNINSTALL_SH_PATH"
	envS3BinPath             = "GATE_CODRIVER_S3_BIN_PATH"
	envS3LocalProxySkill     = "GATE_CODRIVER_S3_LOCAL_PROXY_SKILL_PATH"
	envSourceInstallSh       = "GATE_CODRIVER_SOURCE_INSTALL_SH"
	envSourceUninstall       = "GATE_CODRIVER_SOURCE_UNINSTALL_SH"
	envSourceBin             = "GATE_CODRIVER_SOURCE_BIN"
	envSourceLocalProxySkill = "GATE_CODRIVER_SOURCE_LOCAL_PROXY_SKILL"

	defaultS3InstallSh           = "/shiphelm-gateway/install/install.sh"
	defaultS3UninstallSh         = "/shiphelm-gateway/install/uninstall.sh"
	defaultS3Bin                 = "/shiphelm-gateway/install/shiphelm-gateway"
	defaultS3LocalProxySkill     = "/shiphelm-gateway/install/skills/shiphelm-gateway-cli/SKILL.md"
	defaultSourceInstall         = "scripts/install.sh"
	defaultSourceUninstall       = "scripts/uninstall.sh"
	defaultSourceBin             = "bin/shiphelm-gateway"
	defaultSourceLocalProxySkill = "skills/shiphelm-gateway-cli/SKILL.md"
)

var publishCmd = &cobra.Command{
	Use:   "publish",
	Short: "发布网关到 S3",
	Long: `将本地编译的多平台二进制文件和安装/卸载脚本上传到 S3，
供用户通过 curl 一行命令安装。会自动加载 .env 配置文件。`,
	Run: func(cmd *cobra.Command, args []string) {
		runPublish(args)
	},
}

func init() {
	rootCmd.AddCommand(publishCmd)
}

func runPublish(_ []string) {
	loadEnvForPublish()
	cfg, missing := loadPublishConfig()
	if len(missing) > 0 {
		notice(os.Stderr, "失败", "发布配置不完整，缺少以下环境变量")
		for _, v := range missing {
			fmt.Fprintf(os.Stderr, "  - %s\n", v)
		}
		os.Exit(1)
	}

	notice(os.Stdout, "进行中", "正在发布 Gateway 资源…")

	ctx := context.Background()
	client, err := s3.NewClient(ctx, s3.Config{
		Provider:        cfg.provider,
		BucketName:      cfg.bucket,
		Region:          cfg.region,
		Endpoint:        cfg.endpoint,
		AccessKeyID:     cfg.accessKey,
		SecretAccessKey: cfg.secretKey,
		BasePath:        cfg.basePath,
		BaseURL:         cfg.baseURL,
	})
	if err != nil {
		notice(os.Stderr, "失败", "创建 S3 客户端失败：%v", err)
		os.Exit(1)
	}

	// 上传 install.sh（注入 BaseURL）
	installShBody, err := os.ReadFile(cfg.sourceInstallSh)
	if err != nil {
		notice(os.Stderr, "失败", "读取 install.sh 失败：%v", err)
		os.Exit(1)
	}
	if cfg.baseURL != "" {
		rootDir := path.Dir(path.Dir(cfg.s3InstallShKey))
		base := strings.TrimSuffix(cfg.baseURL, "/")
		installRoot := base
		if rootDir != "" {
			installRoot = base + "/" + rootDir
		}
		oldEmpty := []byte(`GATE_CODRIVER_ROOT=""`)
		newLine := []byte(`GATE_CODRIVER_ROOT="` + installRoot + `"`)
		installShBody = bytes.Replace(installShBody, oldEmpty, newLine, 1)
		if bytes.Contains(installShBody, oldEmpty) {
			fmt.Fprintln(os.Stderr, "[提示] 未在 install.sh 中找到 GATE_CODRIVER_ROOT=\"\"，安装根未注入")
		}
	}
	result, err := client.UploadFile(cfg.s3InstallShKey, bytes.NewReader(installShBody), "text/x-shellscript")
	if err != nil {
		notice(os.Stderr, "失败", "上传 install.sh 失败：%v", err)
		os.Exit(1)
	}
	fmt.Printf("[完成] 已上传：%s → %s\n", cfg.sourceInstallSh, result.URL)

	// 并发上传其余文件（uninstall.sh + 通用二进制 + 多平台二进制）
	var tasks []uploadTask

	if _, err := os.Stat(cfg.sourceUninstall); err == nil {
		tasks = append(tasks, uploadTask{
			source: cfg.sourceUninstall,
			key:    cfg.s3UninstallShKey,
			ct:     "text/x-shellscript",
		})
	}

	if _, err := os.Stat(cfg.sourceBin); err == nil {
		tasks = append(tasks, uploadTask{
			source: cfg.sourceBin,
			key:    cfg.s3BinKey,
			ct:     "application/octet-stream",
		})
	}

	if _, err := os.Stat(cfg.sourceLocalProxySkill); err == nil {
		tasks = append(tasks, uploadTask{
			source: cfg.sourceLocalProxySkill,
			key:    cfg.s3LocalProxySkillKey,
			ct:     "text/markdown; charset=utf-8",
		})
	} else {
		notice(os.Stderr, "失败", "读取 shiphelm-gateway-cli Skill 失败：%v", err)
		os.Exit(1)
	}

	sourceDir := filepath.Dir(cfg.sourceBin)
	sourceBase := strings.TrimSuffix(filepath.Base(cfg.sourceBin), filepath.Ext(filepath.Base(cfg.sourceBin)))
	if sourceBase == "" {
		sourceBase = filepath.Base(cfg.sourceBin)
	}
	s3KeyDir := path.Dir(cfg.s3BinKey)
	s3Base := strings.TrimSuffix(path.Base(cfg.s3BinKey), path.Ext(path.Base(cfg.s3BinKey)))
	if s3Base == "" {
		s3Base = path.Base(cfg.s3BinKey)
	}

	for _, plat := range publishPlatforms {
		localPath := filepath.Join(sourceDir, sourceBase+"-"+plat)
		if _, err := os.Stat(localPath); err != nil {
			continue
		}
		var s3Key string
		if s3KeyDir == "" || s3KeyDir == "." {
			s3Key = s3Base + "-" + plat
		} else {
			s3Key = s3KeyDir + "/" + s3Base + "-" + plat
		}
		tasks = append(tasks, uploadTask{
			source: localPath,
			key:    s3Key,
			ct:     "application/octet-stream",
		})

		// 同时上传平台特定的 ZIP 安装包
		zipPath := filepath.Join(sourceDir, sourceBase+"-"+plat+".zip")
		if _, err := os.Stat(zipPath); err == nil {
			var zipS3Key string
			if s3KeyDir == "" || s3KeyDir == "." {
				zipS3Key = s3Base + "-" + plat + ".zip"
			} else {
				zipS3Key = s3KeyDir + "/" + s3Base + "-" + plat + ".zip"
			}
			tasks = append(tasks, uploadTask{
				source: zipPath,
				key:    zipS3Key,
				ct:     "application/zip",
			})
		}
	}

	if len(tasks) > 0 {
		var wg sync.WaitGroup
		var mu sync.Mutex
		var firstErr error

		for _, t := range tasks {
			wg.Add(1)
			go func(t uploadTask) {
				defer wg.Done()
				result, err := uploadFile(ctx, client, t.source, t.key, t.ct)
				if err != nil {
					mu.Lock()
					if firstErr == nil {
						firstErr = fmt.Errorf("上传 %s 失败: %v", t.source, err)
					}
					mu.Unlock()
					return
				}
				fmt.Printf("[完成] 已上传：%s → %s\n", t.source, result.URL)
			}(t)
		}
		wg.Wait()

		if firstErr != nil {
			notice(os.Stderr, "失败", "发布未完成：%v", firstErr)
			os.Exit(1)
		}
	}

	notice(os.Stdout, "完成", "Gateway 资源已发布")
}

type uploadTask struct {
	source string
	key    string
	ct     string
}

type publishConfig struct {
	bucket, region, provider, endpoint, accessKey, secretKey, baseURL, basePath, publishFolder string
	s3InstallShKey, s3UninstallShKey, s3BinKey, s3LocalProxySkillKey                           string
	sourceInstallSh, sourceUninstall, sourceBin, sourceLocalProxySkill                         string
}

func loadPublishConfig() (cfg publishConfig, missing []string) {
	cfg.bucket = strings.TrimSpace(os.Getenv(envPublishBucket))
	cfg.region = strings.TrimSpace(os.Getenv(envPublishRegion))
	cfg.provider = strings.TrimSpace(os.Getenv(envPublishProvider))
	cfg.endpoint = strings.TrimSpace(os.Getenv(envPublishEndpoint))
	cfg.accessKey = strings.TrimSpace(os.Getenv(envPublishAccessKey))
	cfg.secretKey = strings.TrimSpace(os.Getenv(envPublishSecretKey))
	cfg.baseURL = strings.TrimSpace(os.Getenv(envPublishBaseURL))
	cfg.basePath = strings.TrimSpace(os.Getenv(envPublishBasePath))
	cfg.publishFolder = cleanPublishFolder(os.Getenv(envPublishFolder))

	if cfg.bucket == "" {
		missing = append(missing, envPublishBucket)
	}
	if cfg.region == "" {
		missing = append(missing, envPublishRegion)
	}

	s3Sh := strings.TrimSpace(os.Getenv(envS3InstallSh))
	if s3Sh == "" {
		s3Sh = defaultS3InstallSh
	}
	cfg.s3InstallShKey = withPublishFolder(cfg.publishFolder, s3Sh)

	s3Uninstall := strings.TrimSpace(os.Getenv(envS3UninstallSh))
	if s3Uninstall == "" {
		s3Uninstall = defaultS3UninstallSh
	}
	cfg.s3UninstallShKey = withPublishFolder(cfg.publishFolder, s3Uninstall)

	s3Bin := strings.TrimSpace(os.Getenv(envS3BinPath))
	if s3Bin == "" {
		s3Bin = defaultS3Bin
	}
	cfg.s3BinKey = withPublishFolder(cfg.publishFolder, s3Bin)

	s3LocalProxySkill := strings.TrimSpace(os.Getenv(envS3LocalProxySkill))
	if s3LocalProxySkill == "" {
		installRoot := path.Dir(path.Dir(cfg.s3InstallShKey))
		if installRoot == "" || installRoot == "." {
			s3LocalProxySkill = defaultS3LocalProxySkill
		} else {
			s3LocalProxySkill = installRoot + "/install/skills/shiphelm-gateway-cli/SKILL.md"
		}
	}
	cfg.s3LocalProxySkillKey = withPublishFolder(cfg.publishFolder, s3LocalProxySkill)

	execDir := executableDir()

	srcSh := strings.TrimSpace(os.Getenv(envSourceInstallSh))
	if srcSh == "" {
		srcSh = defaultSourceInstall
	}
	cfg.sourceInstallSh = resolveSourcePath(execDir, srcSh)

	srcUninstall := strings.TrimSpace(os.Getenv(envSourceUninstall))
	if srcUninstall == "" {
		srcUninstall = defaultSourceUninstall
	}
	cfg.sourceUninstall = resolveSourcePath(execDir, srcUninstall)

	srcBin := strings.TrimSpace(os.Getenv(envSourceBin))
	if srcBin == "" {
		srcBin = defaultSourceBin
	}
	cfg.sourceBin = resolveSourcePath(execDir, srcBin)

	srcLocalProxySkill := strings.TrimSpace(os.Getenv(envSourceLocalProxySkill))
	if srcLocalProxySkill == "" {
		srcLocalProxySkill = defaultSourceLocalProxySkill
	}
	cfg.sourceLocalProxySkill = resolveSourcePath(execDir, srcLocalProxySkill)

	return cfg, missing
}

func executableDir() string {
	exe, err := os.Executable()
	if err != nil {
		return "."
	}
	return filepath.Dir(exe)
}

func resolveSourcePath(execDir, p string) string {
	if p == "" {
		return mustAbs(p)
	}
	if filepath.IsAbs(p) {
		return p
	}
	// 1. 优先从可执行文件所在目录查找
	candidate := filepath.Join(execDir, p)
	if _, err := os.Stat(candidate); err == nil {
		return candidate
	}
	// 2. 从可执行文件的父目录查找（Docker 容器中二进制在 bin/，脚本在 scripts/）
	parent := filepath.Dir(execDir)
	candidate = filepath.Join(parent, p)
	if _, err := os.Stat(candidate); err == nil {
		return candidate
	}
	// 3. 回退到 cwd 相对路径
	return mustAbs(p)
}

func cleanPublishFolder(value string) string {
	value = strings.TrimSpace(value)
	value = strings.ReplaceAll(value, "\\", "/")
	value = path.Clean("/" + value)
	value = strings.Trim(value, "/")
	if value == "." {
		return ""
	}
	return value
}

func withPublishFolder(folder, key string) string {
	key = strings.TrimSpace(key)
	key = strings.TrimPrefix(strings.ReplaceAll(key, "\\", "/"), "/")
	folder = cleanPublishFolder(folder)
	if folder == "" {
		return key
	}
	if key == "" {
		return folder
	}
	if key == folder || strings.HasPrefix(key, folder+"/") {
		return key
	}
	return folder + "/" + key
}

func mustAbs(p string) string {
	if abs, err := filepath.Abs(p); err == nil {
		return abs
	}
	return p
}

func uploadFile(ctx context.Context, client s3.Client, localPath, objectKey, contentType string) (*s3.UploadResult, error) {
	f, err := os.Open(localPath)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return client.UploadFile(objectKey, f, contentType)
}

func loadEnvForPublish() {
	_ = godotenv.Load(".env")
	if exe, err := os.Executable(); err == nil {
		_ = godotenv.Load(filepath.Join(filepath.Dir(exe), ".env"))
	}
}
