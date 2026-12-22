package safego

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTrimWorkDirPath(t *testing.T) {
	// 获取当前工作目录
	workDir, err := os.Getwd()
	if err != nil {
		t.Fatalf("获取工作目录失败: %v", err)
	}

	tests := []struct {
		name     string
		path     string
		expected string
	}{
		{
			name:     "完整工作目录路径",
			path:     filepath.Join(workDir, "safego/recover.go"),
			expected: "/safego/recover.go",
		},
		{
			name:     "不包含工作目录的路径",
			path:     "safego/recover.go",
			expected: "safego/recover.go",
		},
		{
			name:     "空路径",
			path:     "",
			expected: "",
		},
		{
			name:     "不相关的绝对路径",
			path:     "/usr/local/bin/go",
			expected: "/usr/local/bin/go",
		},
		{
			name:     "工作目录的父目录",
			path:     filepath.Dir(workDir),
			expected: filepath.Dir(workDir),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := trimWorkDirPath(tt.path)
			if got != tt.expected {
				t.Errorf("trimWorkDirPath() = %v, 期望 %v", got, tt.expected)
			}
		})
	}
}

// Test_getCurrentRootPackageName 测试获取根包名函数
func Test_getCurrentRootPackageName(t *testing.T) {
	rootPkg := getCurrentRootPackageName()
	expected := "gateai_aicp/packages/safego"
	if rootPkg != expected {
		t.Errorf("getCurrentRootPackageName() = %v, 期望 %v", rootPkg, expected)
	}
}
