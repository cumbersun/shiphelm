package tool

import (
	"fmt"
	"net/url"
	"strings"
	"unicode"
)

// BuildAttachmentContentDisposition 构造符合 RFC 6266 / RFC 5987 的 attachment 头。
// 含非 ASCII 字符（中文等）时同时输出 filename="ASCII-fallback" 与 filename*=UTF-8”<url-encoded>，
// 避免浏览器把 UTF-8 字节按 Latin-1 解析而出现"乱码文件名"。
// fallback 是文件名为空或无法 ASCII 化时的兜底文件名。
func BuildAttachmentContentDisposition(filename, fallback string) string {
	filename = strings.TrimSpace(filename)
	if filename == "" {
		filename = fallback
	}
	asciiFallback := sanitizeASCIIFilename(filename)
	if asciiFallback == "" {
		asciiFallback = fallback
	}
	if isASCII(filename) {
		return fmt.Sprintf(`attachment; filename="%s"`, strings.ReplaceAll(asciiFallback, `"`, ""))
	}
	encoded := url.PathEscape(filename)
	return fmt.Sprintf(`attachment; filename="%s"; filename*=UTF-8''%s`,
		strings.ReplaceAll(asciiFallback, `"`, ""), encoded)
}

func isASCII(s string) bool {
	for _, r := range s {
		if r > unicode.MaxASCII {
			return false
		}
	}
	return true
}

// sanitizeASCIIFilename 把非 ASCII 字符替换为下划线，同时去掉引号、反斜杠、控制字符。
// 任何含非 ASCII 的文件名都会有 url-encoded 形式作为主值，这个只是给老旧客户端兜底。
func sanitizeASCIIFilename(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r > unicode.MaxASCII:
			b.WriteByte('_')
		case r == '"' || r == '\\' || r < 0x20 || r == 0x7F:
			b.WriteByte('_')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}
