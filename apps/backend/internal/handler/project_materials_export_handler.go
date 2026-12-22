package handler

import (
	"net/http"
	"strconv"
	"strings"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/pkg/tool"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/rest/httpx"
)

type projectExportPath struct {
	ID string `path:"id"`
}

// ExportProjectMaterialsHandler 把项目下所有需求的三路物料打成 zip 返回。
// 鉴权依赖 combinedMw 与 ResourceAccessValidator 的 `case "project"` 自动按空间校验。
func ExportProjectMaterialsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path projectExportPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "project id is required")
			return
		}
		filename, body, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).
			ExportProjectMaterials(path.ID)
		if err != nil {
			status := http.StatusInternalServerError
			msg := err.Error()
			switch {
			case strings.Contains(msg, "project not found"),
				strings.Contains(msg, "project id is required"):
				status = http.StatusBadRequest
			case strings.Contains(msg, "database not configured"),
				strings.Contains(msg, "object storage not configured"),
				strings.Contains(msg, "server not configured"):
				status = http.StatusInternalServerError
			}
			writeLifecycleError(r, w, status, msg)
			return
		}
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", tool.BuildAttachmentContentDisposition(filename, "materials.zip"))
		w.Header().Set("Content-Length", strconv.Itoa(len(body)))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(body)
	}
}
