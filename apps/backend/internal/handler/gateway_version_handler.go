package handler

import (
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/rest/httpx"
)

// GetGatewayVersionLatestHandler 获取网关最新版本信息（GET /api/gateway/version/latest）。
// 免鉴权，供本地网关远程调用。
func GetGatewayVersionLatestHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cliConf := svcCtx.Conf().Gateway.CliInfoConf

		httpx.OkJsonCtx(r.Context(), w, types.GatewayVersionLatestResp{
			Code:    http.StatusOK,
			Message: "success",
			Data: types.GatewayVersionData{
				LatestVersion:  cliConf.LatestVersion,
				DownloadDir:    gatewayReleaseDirectory(svcCtx.Conf().Gateway.S3Root),
				WarnVersion:    cliConf.WarnVersion,
				FatalVersion:   cliConf.FatalVersion,
				WarnMessageZH:  cliConf.WarnMessageZH,
				FatalMessageZH: cliConf.FatalMessageZH,
			},
		})
	}
}

func gatewayReleaseDirectory(root string) string {
	if strings.TrimSpace(root) == "" {
		return ""
	}
	return strings.TrimRight(root, "/") + "/install"
}
