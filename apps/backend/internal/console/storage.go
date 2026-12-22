package console

import (
	"context"
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/lifecyclehttp"
	"github.com/aws/smithy-go"
	"github.com/zeromicro/go-zero/core/logx"
)

const GatewayFileMaxBytes int64 = 512 << 20

type UploadMetadata struct {
	Version    string `json:"version,omitempty"`
	OperatorID string `json:"-"`
}
type StoredFile struct {
	UploadMetadata
	Operator *RecordAuthor `json:"operator,omitempty"`
	Key      string        `json:"key"`
	Size     int64         `json:"size"`
	Modified string        `json:"modified,omitempty"`
}
type FilePage struct {
	Items     []StoredFile `json:"items"`
	NextToken string       `json:"nextToken,omitempty"`
	Bucket    string       `json:"bucket"`
	Prefix    string       `json:"prefix"`
}
type GatewayFiles interface {
	List(context.Context, string, string) (FilePage, error)
	Put(context.Context, string, io.ReadSeeker, int64, bool, UploadMetadata) error
	Get(context.Context, string) (io.ReadCloser, int64, error)
	Delete(context.Context, string) error
}

func gatewayPrefix(env string) (string, error) {
	if env != "test" && env != "prod" {
		return "", problem(400, "INVALID_ARGUMENT", "请选择 test 或 prod 环境")
	}
	return env + "/codriver-gateway/", nil
}
func gatewayFileKey(env, name string) (string, error) {
	prefix, err := gatewayPrefix(env)
	if err != nil {
		return "", err
	}
	if name == "" || len(prefix+name) > 1024 || strings.HasPrefix(name, "/") || strings.HasSuffix(name, "/") || strings.Contains(name, "\\") || strings.ContainsFunc(name, unicode.IsControl) {
		return "", problem(400, "INVALID_PATH", "请输入目录内的相对文件路径")
	}
	for _, part := range strings.Split(name, "/") {
		if part == "" || part == "." || part == ".." {
			return "", problem(400, "INVALID_PATH", "文件路径不能包含空目录、. 或 ..")
		}
	}
	return prefix + name, nil
}

// Credentials and storage initialization happen only after console-admin authorization.
func (s *Store) StorageHandler(factory func() (GatewayFiles, string, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		actor, _ := r.Context().Value(ctxkey.UserIDKey).(string)
		if actor == "" {
			writeError(w, r, problem(401, "SESSION_REQUIRED", "请先登录"))
			return
		}
		if s.DB == nil {
			writeError(w, r, problem(503, "AUTH_UNAVAILABLE", "后台服务未配置"))
			return
		}
		if _, err := s.Authorize(r.Context(), actor, true); err != nil {
			writeOperationError(w, r, "storage", "authorize", err)
			return
		}
		files, bucket, err := factory()
		if err != nil {
			writeOperationError(w, r, "storage", "configure", err)
			return
		}
		s.serveStorage(w, r, files, bucket)
	}
}
func storageError(w http.ResponseWriter, r *http.Request, err error) {
	var api smithy.APIError
	if errors.As(err, &api) {
		switch api.ErrorCode() {
		case "PreconditionFailed", "ConditionalRequestConflict":
			err = problem(409, "FILE_EXISTS", "同名文件已存在，请核对后选择覆盖")
		case "NoSuchKey", "NotFound":
			err = problem(404, "FILE_NOT_FOUND", "文件不存在，请刷新列表")
		}
	}
	writeOperationError(w, r, "storage", "execute", err)
}
func (s *Store) serveStorage(w http.ResponseWriter, r *http.Request, files GatewayFiles, bucket string) {
	q := r.URL.Query()
	prefix, err := gatewayPrefix(q.Get("environment"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	if r.Method == http.MethodGet && !strings.HasSuffix(r.URL.Path, "/download") {
		result, err := files.List(r.Context(), prefix, q.Get("token"))
		if err != nil {
			storageError(w, r, err)
			return
		}
		authors := make([]RecordAuthors, len(result.Items))
		records := make([]*RecordAuthors, len(authors))
		for i, item := range result.Items {
			authors[i].UpdatedBy = item.OperatorID
			records[i] = &authors[i]
		}
		if err := LoadRecordAuthors(r.Context(), s.DB, records); err != nil {
			storageError(w, r, err)
			return
		}
		for i := range authors {
			result.Items[i].Operator = authors[i].UpdatedUser
		}
		result.Bucket = bucket
		result.Prefix = prefix
		lifecyclehttp.WriteSuccess(w, r, 200, result)
		return
	}
	key, err := gatewayFileKey(q.Get("environment"), q.Get("path"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	switch r.Method {
	case http.MethodPut:
		if q.Has("overwrite") && q.Get("overwrite") != "true" && q.Get("overwrite") != "false" {
			writeError(w, r, problem(400, "INVALID_ARGUMENT", "覆盖参数无效"))
			return
		}
		if r.ContentLength > GatewayFileMaxBytes {
			writeError(w, r, problem(413, "FILE_TOO_LARGE", "文件不能超过 512 MiB"))
			return
		}
		version := strings.TrimSpace(q.Get("version"))
		if version == "" || utf8.RuneCountInString(version) > 64 || strings.ContainsFunc(version, unicode.IsControl) {
			writeError(w, r, problem(400, "INVALID_VERSION", "请填写 1 至 64 个字符的版本号"))
			return
		}
		actor, _ := r.Context().Value(ctxkey.UserIDKey).(string)
		metadata := UploadMetadata{Version: version, OperatorID: actor}
		// Spool to a temporary seekable file: bounded memory and retry-safe SDK uploads.
		file, err := os.CreateTemp("", "console-gateway-*")
		if err != nil {
			storageError(w, r, err)
			return
		}
		defer os.Remove(file.Name())
		defer file.Close()
		size, err := io.Copy(file, io.LimitReader(r.Body, GatewayFileMaxBytes+1))
		if err != nil {
			writeError(w, r, problem(400, "UPLOAD_INTERRUPTED", "文件接收中断，请重试"))
			return
		}
		if size > GatewayFileMaxBytes {
			writeError(w, r, problem(413, "FILE_TOO_LARGE", "文件不能超过 512 MiB"))
			return
		}
		if size == 0 {
			writeError(w, r, problem(400, "EMPTY_FILE", "不能上传空文件"))
			return
		}
		if _, err = file.Seek(0, io.SeekStart); err == nil {
			err = files.Put(r.Context(), key, file, size, q.Get("overwrite") == "true", metadata)
		}
		if err != nil {
			storageError(w, r, err)
			return
		}
		logx.WithContext(r.Context()).Infof("[console] storage upload actor=%v bucket=%s key=%s bytes=%d overwrite=%t", r.Context().Value(ctxkey.UserIDKey), bucket, key, size, q.Get("overwrite") == "true")
		lifecyclehttp.WriteSuccess(w, r, 200, StoredFile{Key: key, Size: size, UploadMetadata: metadata})
	case http.MethodDelete:
		if err := files.Delete(r.Context(), key); err != nil {
			storageError(w, r, err)
			return
		}
		logx.WithContext(r.Context()).Infof("[console] storage delete actor=%v bucket=%s key=%s", r.Context().Value(ctxkey.UserIDKey), bucket, key)
		lifecyclehttp.WriteSuccess(w, r, 200, map[string]string{"key": key})
	case http.MethodGet:
		body, size, err := files.Get(r.Context(), key)
		if err != nil {
			storageError(w, r, err)
			return
		}
		defer body.Close()
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": path.Base(key)}))
		w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
		if _, err = io.Copy(w, body); err != nil {
			logx.WithContext(r.Context()).Errorf("[console] storage download interrupted: %v", err)
		}
	default:
		writeError(w, r, problem(405, "METHOD_NOT_ALLOWED", "不支持此操作"))
	}
}
