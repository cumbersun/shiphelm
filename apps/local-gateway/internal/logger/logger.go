package logger

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// Level 日志级别
type Level int

const (
	DEBUG Level = iota
	INFO
	WARN
	ERROR
)

func (l Level) String() string {
	switch l {
	case DEBUG:
		return "DEBUG"
	case INFO:
		return "INFO"
	case WARN:
		return "WARN"
	case ERROR:
		return "ERROR"
	default:
		return "UNKNOWN"
	}
}

// contextKey 用于在 context 中存储 trace_id
type contextKey struct{}

// Logger 日志记录器
type Logger struct {
	mu          sync.Mutex
	file        *os.File
	currentDate string
	logDir      string
	level       Level
}

var (
	defaultLogger *Logger
	once          sync.Once
)

// Init 初始化日志系统
func Init(logDir string, level Level) error {
	var initErr error
	once.Do(func() {
		if err := os.MkdirAll(logDir, 0755); err != nil {
			initErr = fmt.Errorf("创建日志目录失败：%w", err)
			return
		}

		defaultLogger = &Logger{
			logDir: logDir,
			level:  level,
		}

		// 预创建日志文件（失败也不影响启动）
		if err := defaultLogger.rotateFile(); err != nil {
			initErr = fmt.Errorf("创建日志文件失败：%w", err)
		}
	})
	return initErr
}

// GetLogger 获取默认日志记录器
func GetLogger() *Logger {
	if defaultLogger == nil {
		// 如果未初始化，返回一个空 logger（不写文件，只打印到 stderr）
		return &Logger{level: INFO}
	}
	return defaultLogger
}

// rotateFile 按天切分日志文件
func (l *Logger) rotateFile() error {
	l.mu.Lock()
	defer l.mu.Unlock()

	today := time.Now().Format("2006-01-02")
	if l.currentDate == today && l.file != nil {
		return nil // 已经是今天的文件
	}

	// 关闭旧文件
	if l.file != nil {
		l.file.Close()
		l.file = nil
	}

	// 删除 7 天前的日志
	l.cleanupOldLogs(7)

	// 创建新文件
	logPath := filepath.Join(l.logDir, fmt.Sprintf("gateway-%s.log", today))
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		// 文件创建失败时降级到 stderr
		fmt.Fprintf(os.Stderr, "[WARN] 无法创建日志文件 %s: %v\n", logPath, err)
		return err
	}

	l.file = f
	l.currentDate = today
	return nil
}

// cleanupOldLogs 清理 N 天前的日志
func (l *Logger) cleanupOldLogs(days int) {
	if l.logDir == "" {
		return
	}

	cutoff := time.Now().AddDate(0, 0, -days)

	entries, err := os.ReadDir(l.logDir)
	if err != nil {
		return // 读取失败不处理
	}

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}

		name := entry.Name()
		if !strings.HasPrefix(name, "gateway-") || !strings.HasSuffix(name, ".log") {
			continue
		}

		// 解析日期
		dateStr := strings.TrimSuffix(strings.TrimPrefix(name, "gateway-"), ".log")
		fileDate, err := time.Parse("2006-01-02", dateStr)
		if err != nil {
			continue // 日期格式不对的跳过
		}

		if fileDate.Before(cutoff) {
			os.Remove(filepath.Join(l.logDir, name))
		}
	}
}

// getTraceID 从 context 中获取 trace_id
func getTraceID(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if v := ctx.Value(contextKey{}); v != nil {
		if traceID, ok := v.(string); ok {
			return traceID
		}
	}
	return ""
}

// write 写入日志
func (l *Logger) write(ctx context.Context, level Level, format string, args ...interface{}) {
	if l == nil || level < l.level {
		return
	}

	// 安全处理：即使日志系统失败也不影响主流程
	defer func() {
		if r := recover(); r != nil {
			// 日志写入失败时降级到 stderr
			fmt.Fprintf(os.Stderr, "[LOG ERROR] %v\n", r)
		}
	}()

	// 按天切分（检查是否需要 rotate）
	if l.logDir != "" {
		if err := l.rotateFile(); err != nil {
			// rotate 失败时降级到 stderr
			l.writeStderr(ctx, level, format, args...)
			return
		}
	}

	// 从 context 获取 trace_id
	traceID := getTraceID(ctx)

	// 构建日志行
	timestamp := time.Now().Format("2006-01-02 15:04:05.000")
	message := fmt.Sprintf(format, args...)

	// 添加 trace_id（如果有）
	if traceID != "" {
		message = fmt.Sprintf("trace_id=%s %s", traceID, message)
	}

	// 获取调用位置（跳过 3 层：write -> logXXX -> 业务代码）
	_, file, line, ok := runtime.Caller(3)
	if ok {
		// 只保留文件名，不保留完整路径
		_, filename := filepath.Split(file)
		message = fmt.Sprintf("%s:%d %s", filename, line, message)
	}

	logLine := fmt.Sprintf("%s [%s] %s\n", timestamp, level, message)

	// 写入文件
	if l.file != nil {
		if _, err := l.file.WriteString(logLine); err != nil {
			// 写入失败时降级到 stderr
			l.writeStderr(ctx, level, format, args...)
		}
	} else {
		// 没有文件时写 stderr
		l.writeStderr(ctx, level, format, args...)
	}
}

// writeStderr 写入到标准错误输出
func (l *Logger) writeStderr(ctx context.Context, level Level, format string, args ...interface{}) {
	traceID := getTraceID(ctx)
	timestamp := time.Now().Format("2006-01-02 15:04:05.000")
	message := fmt.Sprintf(format, args...)
	if traceID != "" {
		message = fmt.Sprintf("trace_id=%s %s", traceID, message)
	}
	fmt.Fprintf(os.Stderr, "%s [%s] %s\n", timestamp, level, message)
}

// Debug 打印 DEBUG 日志
func (l *Logger) Debug(ctx context.Context, format string, args ...interface{}) {
	l.write(ctx, DEBUG, format, args...)
}

// Info 打印 INFO 日志
func (l *Logger) Info(ctx context.Context, format string, args ...interface{}) {
	l.write(ctx, INFO, format, args...)
}

// Warn 打印 WARN 日志
func (l *Logger) Warn(ctx context.Context, format string, args ...interface{}) {
	l.write(ctx, WARN, format, args...)
}

// Error 打印 ERROR 日志
func (l *Logger) Error(ctx context.Context, format string, args ...interface{}) {
	l.write(ctx, ERROR, format, args...)
}

// SetLevel 动态设置日志级别
func (l *Logger) SetLevel(level Level) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.level = level
}

// Flush 刷新缓冲区
func (l *Logger) Flush() {
	if l == nil || l.file == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file != nil {
		l.file.Sync()
	}
}

// Close 关闭日志记录器
func (l *Logger) Close() {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file != nil {
		l.file.Close()
		l.file = nil
	}
}

// 便捷函数（带 context）

// Debug 打印 DEBUG 日志
func Debug(ctx context.Context, format string, args ...interface{}) {
	GetLogger().Debug(ctx, format, args...)
}

// Info 打印 INFO 日志
func Info(ctx context.Context, format string, args ...interface{}) {
	GetLogger().Info(ctx, format, args...)
}

// Warn 打印 WARN 日志
func Warn(ctx context.Context, format string, args ...interface{}) {
	GetLogger().Warn(ctx, format, args...)
}

// Error 打印 ERROR 日志
func Error(ctx context.Context, format string, args ...interface{}) {
	GetLogger().Error(ctx, format, args...)
}

// SetLevel 动态设置日志级别
func SetLevel(level Level) {
	GetLogger().SetLevel(level)
}

// Flush 刷新缓冲区
func Flush() {
	GetLogger().Flush()
}

// Trace 相关工具函数

// NewContext 创建带 trace_id 的 context
func NewContext(ctx context.Context, traceID string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, contextKey{}, traceID)
}

// FromContext 从 context 获取 trace_id
func FromContext(ctx context.Context) string {
	return getTraceID(ctx)
}
