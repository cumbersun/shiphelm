package logic

import (
	"context"
	"fmt"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/svc"
	"net/http"
	"strings"
)

type larkAbeeImageUploader struct{ svcCtx *svc.ServiceContext }

// NewLarkAbeeImageUploader bridges verified Lark image bytes to platform storage.
func NewLarkAbeeImageUploader(s *svc.ServiceContext) larkabee.ImageUploader {
	return &larkAbeeImageUploader{svcCtx: s}
}
func (u *larkAbeeImageUploader) UploadImage(ctx context.Context, userID string, file larkabee.UploadFile) (string, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return "", fmt.Errorf("mapped Codrive user is required")
	}
	contentType := http.DetectContentType(file.Data)
	if !strings.HasPrefix(contentType, "image/") {
		return "", fmt.Errorf("only image bytes are accepted")
	}
	// Reuse material validation, configured storage and metadata persistence. Raw
	// bytes bypass the base64 MCP transport limit, not the material size limit.
	header, err := agentMultipartFileHeader(file.Name, contentType, file.Data)
	if err != nil {
		return "", err
	}
	ctx = context.WithValue(ctx, ctxkey.UserIDKey, userID)
	uploaded, err := NewLifecycleAPILogic(ctx, u.svcCtx).UploadProjectMaterialStandalone("abee-bug-evidence", header)
	if err != nil {
		return "", err
	}
	return uploaded.URL, nil
}
