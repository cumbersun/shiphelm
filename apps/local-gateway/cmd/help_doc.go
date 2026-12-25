package cmd

import (
	_ "embed"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"
)

//go:embed docs/shiphelm-gateway用户手册-zh.md
var userManualZH string

var helpDocCmd = &cobra.Command{
	Use:   "help-doc",
	Short: "导出用户手册到当前目录",
	Long:  `将用户手册导出为 Markdown 文件到当前工作目录。`,
	RunE: func(cmd *cobra.Command, args []string) error {
		return runHelpDoc(cmd.OutOrStdout())
	},
}

func init() {
	rootCmd.AddCommand(helpDocCmd)
}

func runHelpDoc(out io.Writer) error {
	cwd, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("无法读取当前目录：%w", err)
	}

	outPath := filepath.Join(cwd, "shiphelm-gateway用户使用手册.md")
	if err := os.WriteFile(outPath, []byte(userManualZH), 0644); err != nil {
		return fmt.Errorf("用户手册导出失败：%w", err)
	}

	notice(out, "完成", "用户手册已导出")
	detail(out, "文件位置", outPath)
	return nil
}
