package cmd

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"gateai_aicp/apps/local-gateway/internal/client"

	"github.com/spf13/cobra"
)

var artifactCmd = &cobra.Command{
	Use:   "artifact",
	Short: "上传和读取任务物料",
	RunE: func(cmd *cobra.Command, args []string) error {
		return cmd.Help()
	},
}

var artifactUploadCmd = &cobra.Command{
	Use:   "upload",
	Short: "上传任务物料",
	RunE: func(cmd *cobra.Command, args []string) error {
		taskID, _ := cmd.Flags().GetString("task-id")
		filePath, _ := cmd.Flags().GetString("file")
		format, _ := cmd.Flags().GetString("format")
		title, _ := cmd.Flags().GetString("title")
		artifactID, _ := cmd.Flags().GetString("artifact-id")
		workDir, _ := cmd.Flags().GetString("workdir")
		inputMaterials, _ := cmd.Flags().GetString("input-materials")
		jsonOut, _ := cmd.Flags().GetBool("json")
		if strings.TrimSpace(taskID) == "" {
			return fmt.Errorf("--task-id is required")
		}
		if strings.TrimSpace(filePath) == "" {
			return fmt.Errorf("--file is required")
		}
		if strings.TrimSpace(format) == "" {
			format = inferArtifactFormat(filePath)
		}
		if strings.TrimSpace(format) == "" {
			return fmt.Errorf("--format is required when file extension is unsupported")
		}
		// Auto-scan local refs when --workdir is set and --input-materials not provided.
		if strings.TrimSpace(workDir) != "" && strings.TrimSpace(inputMaterials) == "" {
			content, readErr := os.ReadFile(filePath)
			if readErr != nil {
				return fmt.Errorf("read artifact file for ref scanning: %w", readErr)
			}
			scanned, scanErr := scanLocalRefs(content, format, workDir)
			if scanErr != nil {
				return fmt.Errorf("scan local refs: %w", scanErr)
			}
			inputMaterials = scanned
		}
		resp, err := newCLIBackendClient().UploadTaskArtifact(context.Background(), taskID, filePath, format, title, workDir, inputMaterials, artifactID)
		if err != nil {
			return err
		}
		if jsonOut {
			return printJSON(resp)
		}
		fmt.Printf("artifact_id: %s\n", resp.ArtifactID)
		fmt.Printf("file_name: %s\n", resp.FileName)
		fmt.Printf("format: %s\n", resp.Format)
		fmt.Printf("mime_type: %s\n", resp.MimeType)
		fmt.Printf("size_bytes: %d\n", resp.SizeBytes)
		fmt.Printf("object_key: %s\n", resp.ObjectKey)
		return nil
	},
}

var artifactGetCmd = &cobra.Command{
	Use:   "get",
	Short: "获取物料内容",
	RunE: func(cmd *cobra.Command, args []string) error {
		taskID, artifactID, err := artifactIdentity(cmd)
		if err != nil {
			return err
		}
		output, _ := cmd.Flags().GetString("output")
		backend := newCLIBackendClient()
		var body []byte
		if strings.TrimSpace(taskID) == "" {
			body, _, err = backend.GetArtifactContent(context.Background(), artifactID)
		} else {
			body, _, err = backend.GetTaskArtifactContent(context.Background(), taskID, artifactID)
		}
		if err != nil {
			return err
		}
		if strings.TrimSpace(output) != "" {
			return os.WriteFile(output, body, 0o644)
		}
		_, err = os.Stdout.Write(body)
		return err
	},
}

var taskCmd = &cobra.Command{
	Use:   "task",
	Short: "任务相关操作",
	RunE: func(cmd *cobra.Command, args []string) error {
		return cmd.Help()
	},
}

var taskGetCmd = &cobra.Command{
	Use:   "get",
	Short: "根据任务 ID 获取任务详情",
	RunE: func(cmd *cobra.Command, args []string) error {
		taskID, _ := cmd.Flags().GetString("task-id")
		jsonOut, _ := cmd.Flags().GetBool("json")
		if strings.TrimSpace(taskID) == "" {
			return fmt.Errorf("--task-id is required")
		}
		resp, err := newCLIBackendClient().GetTask(context.Background(), taskID)
		if err != nil {
			return err
		}
		if jsonOut {
			return printJSON(resp)
		}
		fmt.Printf("id: %s\n", resp.ID)
		fmt.Printf("requirement_id: %s\n", resp.RequirementID)
		fmt.Printf("requirement_node_id: %s\n", resp.RequirementNodeID)
		fmt.Printf("card_id: %s\n", resp.CardID)
		fmt.Printf("requirement_title: %s\n", resp.RequirementTitle)
		fmt.Printf("status: %s\n", resp.Status)
		fmt.Printf("workspace_hint: %s\n", resp.WorkspaceHint)
		fmt.Printf("prompt_template: %s\n", resp.PromptTemplate)
		fmt.Printf("context_text: %s\n", resp.ContextText)
		if resp.NexusKnowledge != nil && resp.NexusKnowledge.Enabled {
			fmt.Printf("nexus_wiki_id: %s\n", resp.NexusKnowledge.WikiID)
			fmt.Printf("nexus_wiki_name: %s\n", resp.NexusKnowledge.WikiName)
		}
		return nil
	},
}

var taskResultCmd = &cobra.Command{
	Use:   "result",
	Short: "任务结果操作",
	RunE: func(cmd *cobra.Command, args []string) error {
		return cmd.Help()
	},
}

var taskStatusCmd = &cobra.Command{
	Use:   "status",
	Short: "任务状态操作",
	RunE: func(cmd *cobra.Command, args []string) error {
		return cmd.Help()
	},
}

var taskStatusUpdateCmd = &cobra.Command{
	Use:   "update",
	Short: "上报任务状态",
	RunE: func(cmd *cobra.Command, args []string) error {
		taskID, _ := cmd.Flags().GetString("task-id")
		status, _ := cmd.Flags().GetString("status")
		note, _ := cmd.Flags().GetString("note")
		jsonOut, _ := cmd.Flags().GetBool("json")
		if strings.TrimSpace(taskID) == "" {
			return fmt.Errorf("--task-id is required")
		}
		switch strings.TrimSpace(status) {
		case "opened", "running", "failed":
		default:
			return fmt.Errorf("--status must be one of: opened, running, failed")
		}
		resp, err := newCLIBackendClient().UpdateTaskStatus(context.Background(), taskID, client.UpdateTaskStatusRequest{
			Status: status,
			Note:   note,
		})
		if err != nil {
			return err
		}
		if jsonOut {
			return printJSON(resp)
		}
		fmt.Printf("task_id: %s\n", resp.TaskID)
		fmt.Printf("status: %s\n", resp.Status)
		return nil
	},
}

var taskResultSubmitCmd = &cobra.Command{
	Use:   "submit",
	Short: "提交任务结果",
	RunE: func(cmd *cobra.Command, args []string) error {
		taskID, _ := cmd.Flags().GetString("task-id")
		summary, _ := cmd.Flags().GetString("summary")
		resultText, _ := cmd.Flags().GetString("result-text")
		resultTextFile, _ := cmd.Flags().GetString("result-text-file")
		artifactIDs, _ := cmd.Flags().GetStringArray("artifact-id")
		metadataJSON, _ := cmd.Flags().GetString("metadata-json")
		jsonOut, _ := cmd.Flags().GetBool("json")
		if strings.TrimSpace(taskID) == "" {
			return fmt.Errorf("--task-id is required")
		}
		if strings.TrimSpace(resultTextFile) != "" {
			body, err := os.ReadFile(resultTextFile)
			if err != nil {
				return fmt.Errorf("read result text file: %w", err)
			}
			resultText = string(body)
		}
		var metadata map[string]any
		if strings.TrimSpace(metadataJSON) != "" {
			if err := json.Unmarshal([]byte(metadataJSON), &metadata); err != nil {
				return fmt.Errorf("parse --metadata-json: %w", err)
			}
		}
		resp, err := newCLIBackendClient().SubmitTaskResult(context.Background(), taskID, client.SubmitTaskResultRequest{
			ResultText:  resultText,
			Summary:     summary,
			ArtifactIDs: artifactIDs,
			Metadata:    metadata,
		})
		if err != nil {
			return err
		}
		if jsonOut {
			return printJSON(resp)
		}
		fmt.Printf("task_id: %s\n", resp.TaskID)
		fmt.Printf("status: %s\n", resp.Status)
		fmt.Printf("artifact_count: %d\n", resp.ArtifactCount)
		return nil
	},
}

func init() {
	artifactUploadCmd.Flags().String("task-id", "", "任务 ID")
	artifactUploadCmd.Flags().String("file", "", "本地文件路径")
	artifactUploadCmd.Flags().String("format", "", "物料格式: markdown / html / json / text / pdf，留空按扩展名推断")
	artifactUploadCmd.Flags().String("title", "", "物料展示标题")
	artifactUploadCmd.Flags().String("artifact-id", "", "已有物料 ID；传入时覆盖该物料内容")
	artifactUploadCmd.Flags().String("workdir", "", "本地工作目录；传入时触发 ref-replace pipeline，自动扫描产物中的本地引用")
	artifactUploadCmd.Flags().String("input-materials", "", "本地引用文件 JSON（base64）；留空时若 --workdir 已设置则自动扫描")
	artifactUploadCmd.Flags().Bool("json", false, "以 JSON 输出")

	artifactGetCmd.Flags().String("task-id", "", "任务 ID（兼容旧命令，可选）")
	artifactGetCmd.Flags().String("artifact-id", "", "物料 ID")
	artifactGetCmd.Flags().StringP("output", "o", "", "保存到本地文件；留空则输出到 stdout")

	artifactCmd.AddCommand(artifactUploadCmd, artifactGetCmd)
	rootCmd.AddCommand(artifactCmd)

	taskGetCmd.Flags().String("task-id", "", "任务 ID")
	taskGetCmd.Flags().Bool("json", false, "以 JSON 输出")

	taskStatusUpdateCmd.Flags().String("task-id", "", "任务 ID")
	taskStatusUpdateCmd.Flags().String("status", "", "任务状态: opened / running / failed")
	taskStatusUpdateCmd.Flags().String("note", "", "状态说明")
	taskStatusUpdateCmd.Flags().Bool("json", false, "以 JSON 输出")
	taskStatusCmd.AddCommand(taskStatusUpdateCmd)

	taskResultSubmitCmd.Flags().String("task-id", "", "任务 ID")
	taskResultSubmitCmd.Flags().String("summary", "", "结果摘要")
	taskResultSubmitCmd.Flags().String("result-text", "", "纯文本结果；产物已上传时直接传简短摘要")
	taskResultSubmitCmd.Flags().String("result-text-file", "", "从文件读取 resultText；仅在上传失败需回传完整正文或正文过长时使用")
	taskResultSubmitCmd.Flags().StringArray("artifact-id", nil, "已上传物料 ID，可重复")
	taskResultSubmitCmd.Flags().String("metadata-json", "", "metadata JSON 对象")
	taskResultSubmitCmd.Flags().Bool("json", false, "以 JSON 输出")
	taskResultCmd.AddCommand(taskResultSubmitCmd)
	taskCmd.AddCommand(taskGetCmd, taskStatusCmd, taskResultCmd)
	rootCmd.AddCommand(taskCmd)
}

func newCLIBackendClient() *client.BackendClient {
	cfg := loadConfigForCLI()
	timeout := time.Duration(cfg.MCP.BackendTimeoutMS) * time.Millisecond
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	return client.NewBackendClient(cfg.BackendURL, timeout)
}

func inferArtifactFormat(filePath string) string {
	switch strings.ToLower(filepath.Ext(filePath)) {
	case ".md", ".markdown":
		return "markdown"
	case ".html", ".htm":
		return "html"
	case ".json":
		return "json"
	case ".txt", ".text":
		return "text"
	case ".pdf":
		return "pdf"
	default:
		return ""
	}
}

// isRemoteRef reports whether a ref is an absolute remote URI or fragment.
func isRemoteRef(ref string) bool {
	for _, prefix := range []string{"http://", "https://", "data:", "mailto:", "#"} {
		if strings.HasPrefix(ref, prefix) {
			return true
		}
	}
	return false
}

// scanLocalRefs extracts local file references from content, reads each file
// from workdir, base64-encodes, and returns the input_materials JSON string.
// Mirrors the regex patterns used by the backend ArtifactRefResolver.
func scanLocalRefs(content []byte, format, workDir string) (string, error) {
	text := string(content)
	format = strings.ToLower(strings.TrimSpace(format))

	// Go regexp uses RE2 (no lookahead). Match the full ref and filter remote
	// schemes in code below via isRemoteRef().
	patterns := []*regexp.Regexp{
		regexp.MustCompile(`!\[[^\]]*\]\(([^)\s]+)\)`),
		regexp.MustCompile(`\[[^\[\]]+\]\(([^)\s]+)\)`),
		regexp.MustCompile(`<img\b[^>]*?\bsrc=["']([^"']+)["']`),
		regexp.MustCompile(`<a\b[^>]*?\bhref=["']([^"']+)["']`),
		regexp.MustCompile(`url\(\s*["']?([^"')]+)["']?\s*\)`),
	}
	if format == "text" || format == "" {
		patterns = append(patterns, regexp.MustCompile(`(?m)^\s*([./][\w./\-]+\.\w+)\s*$`))
	}

	seen := make(map[string]struct{})
	type material struct {
		Path string `json:"path"`
		Body string `json:"body"`
	}
	var materials []material

	for _, re := range patterns {
		for _, m := range re.FindAllStringSubmatch(text, -1) {
			if len(m) < 2 {
				continue
			}
			ref := strings.TrimSpace(m[len(m)-1])
			if ref == "" || isRemoteRef(ref) {
				continue
			}
			if _, ok := seen[ref]; ok {
				continue
			}
			seen[ref] = struct{}{}

			absPath := ref
			if strings.HasPrefix(ref, "~/") {
				home, _ := os.UserHomeDir()
				absPath = filepath.Join(home, ref[2:])
			} else if !filepath.IsAbs(ref) {
				absPath = filepath.Join(workDir, ref)
			}
			absPath = filepath.Clean(absPath)

			// Skip refs that escape workdir (tilde-expanded paths are always allowed).
			if !strings.HasPrefix(ref, "~/") && !strings.HasPrefix(absPath, filepath.Clean(workDir)) {
				continue
			}

			fileBytes, err := os.ReadFile(absPath)
			if err != nil {
				// Missing ref: skip silently (backend will preserve original path).
				continue
			}
			materials = append(materials, material{
				Path: ref,
				Body: base64.StdEncoding.EncodeToString(fileBytes),
			})
		}
	}

	if len(materials) == 0 {
		return "", nil
	}
	b, err := json.Marshal(materials)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func artifactIdentity(cmd *cobra.Command) (string, string, error) {
	taskID, _ := cmd.Flags().GetString("task-id")
	artifactID, _ := cmd.Flags().GetString("artifact-id")
	if strings.TrimSpace(artifactID) == "" {
		return "", "", fmt.Errorf("--artifact-id is required")
	}
	return strings.TrimSpace(taskID), strings.TrimSpace(artifactID), nil
}

func printJSON(value any) error {
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	return encoder.Encode(value)
}
