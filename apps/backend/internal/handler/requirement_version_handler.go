package handler

import (
	"net/http"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/rest/httpx"
)

// requirementVersionResponse 是需求页四类协作数据的"最后变更时刻"。
// 整个返回体不到 200 字节——它存在的意义就是便宜到可以每 30 秒问一次。
type requirementVersionResponse struct {
	Artifacts string `json:"artifacts"`
	WorkItems string `json:"work_items"`
	Activity  string `json:"activity"`
	Schedules string `json:"schedules"`
	// ProbeIntervalSeconds 由服务端下发，前端不写死。
	// 想调频率改 Nacos 就行，不必发一次前端。
	ProbeIntervalSeconds int `json:"probe_interval_seconds"`
	// SSEEnabled 告诉前端"现在该不该去建 SSE 连接"，取值就是 Nacos 的
	// Realtime.SSE.Enabled，**不另设一个开关**——两个开关必然漂移。
	//
	// 为什么走这条探针接口下发：前端用的是浏览器原生 EventSource，它的 onerror
	// **拿不到 HTTP 状态码**，"服务端关了(503)"与"网络抖了一下"是同一条回调，
	// 前端自己分辨不了，只能靠反复重试去撞——在长期关闭的环境里就是无意义的刷屏。
	// 探针本来就是"SSE 没连上时"跑的那条通道，且已经在下发 ProbeIntervalSeconds
	// 这类客户端行为参数，把这个开关挂在这里最顺，不必为它新开一个接口。
	//
	// 效果：网关放行、Nacos 改回 true 之后，前端最迟 30 秒（一个探针周期）自动恢复
	// 连接，**不需要重新发前端**。
	SSEEnabled bool `json:"sse_enabled"`
}

// GetRequirementVersionHandler GET /api/requirements/:id/version
//
// C-2 兜底探针（REQ-3774）。SSE 断线、Redis 桥断开、或者跨副本信号没到的时候，
// 前端靠它发现"这个需求下面有东西变了"，再去 invalidate 对应的 query。
//
// 为什么是四个时间戳而不是一个版本号：变更来自四张互不相干的表，
// 合成一个号要么得再维护一张版本表，要么每次都全量算——都比返回四个 max(updated_at) 贵。
// 前端拿到哪一项变了，就只刷那一块，不用整页重拉。
func GetRequirementVersionHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path lifecycleRequirementPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id is required")
			return
		}
		requirementID := strings.TrimSpace(path.ID)
		// 可见性与需求详情同源：看不到这个需求的人，也不该通过"它变没变"
		// 侧面知道它还活着、有人在动它。
		if err := logic.NewLifecycleAPILogic(r.Context(), svcCtx).EnsureRequirementReadable(requirementID); err != nil {
			writeLifecycleInternalError(r, w, err)
			return
		}
		response := requirementVersionResponse{
			ProbeIntervalSeconds: svcCtx.ConfPtr().RealtimeProbeIntervalSeconds(),
			SSEEnabled:           svcCtx.ConfPtr().RealtimeSSEEnabled(),
		}
		if svcCtx.DefaultDB == nil {
			writeLifecycleSuccess(r, w, http.StatusOK, response)
			return
		}
		type versionRow struct {
			Artifacts *time.Time
			WorkItems *time.Time
			Activity  *time.Time
			Schedules *time.Time
		}
		var row versionRow
		// 四个子查询各走一次索引；返回的是四个标量，不搬任何业务数据。
		err := svcCtx.DefaultDB.WithContext(r.Context()).Raw(`
			SELECT
			  (SELECT max(ta.updated_at) FROM task_artifacts ta
			     JOIN requirement_nodes rn ON rn.id = ta.requirement_node_id
			    WHERE rn.requirement_id = ? AND ta.deleted_at IS NULL)                 AS artifacts,
			  (SELECT max(wi.updated_at) FROM work_items wi
			    WHERE wi.requirement_id = ? AND wi.deleted_at IS NULL)                 AS work_items,
			  (SELECT max(al.created_at) FROM audit_logs al
			    WHERE al.resource_id = ?::uuid)                                        AS activity,
			  (SELECT max(rn.updated_at) FROM requirement_nodes rn
			    WHERE rn.requirement_id = ? AND rn.deleted_at IS NULL)                 AS schedules
		`, requirementID, requirementID, requirementID, requirementID).Scan(&row).Error
		if err != nil {
			writeLifecycleInternalError(r, w, err)
			return
		}
		response.Artifacts = formatVersionStamp(row.Artifacts)
		response.WorkItems = formatVersionStamp(row.WorkItems)
		response.Activity = formatVersionStamp(row.Activity)
		response.Schedules = formatVersionStamp(row.Schedules)
		writeLifecycleSuccess(r, w, http.StatusOK, response)
	}
}

// formatVersionStamp 把可空时间摊成字符串。空值给空串而不是零值时间——
// 零值时间会让前端把"这块还没有任何数据"当成"1年1月1日变过一次"。
func formatVersionStamp(value *time.Time) string {
	if value == nil || value.IsZero() {
		return ""
	}
	return value.UTC().Format(time.RFC3339Nano)
}
