package safego

import (
	"os"
	"runtime"
	"strings"
)

// trimWorkDirPath 移除工作目录
func trimWorkDirPath(path string) string {
	// 获取当前进程的 work directory
	workDir, err := os.Getwd()
	if err != nil {
		return path
	}
	return strings.TrimPrefix(path, workDir)
}

// getCurrentRootPackageName 返回本包的导入路径，用来从堆栈里跳过 safego 自己的帧。
func getCurrentRootPackageName() string {
	pc, _, _, _ := runtime.Caller(0)
	fullPkgPath := runtime.FuncForPC(pc).Name()
	lastDot := strings.LastIndex(fullPkgPath, ".")
	if lastDot == -1 {
		return fullPkgPath
	}
	return fullPkgPath[:lastDot]
}
