package handler

import (
	"encoding/json"
	"net/http"

	"gateai_aicp/apps/local-gateway/pkg/types"
	"gateai_aicp/apps/local-gateway/pkg/version"
)

func Health(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(types.APIResp{
		Code:    http.StatusOK,
		Message: "success",
		Data: types.HealthData{
			Status:  "ok",
			Version: version.LocalVersion(),
		},
	})
}
