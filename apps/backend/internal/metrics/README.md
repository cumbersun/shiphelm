# Backend HTTP Metrics 说明

本文档说明 `apps/backend/internal/metrics/http.go` 中定义的后端 HTTP 指标，以及在业务代码和 Grafana 中的使用方式。

## 1. 指标列表

| 指标名 | 类型 | 标签 | 含义 |
| --- | --- | --- | --- |
| `aicp_http_requests_total` | Counter | `scope`, `method`, `route`, `http_status_code` | 按接口维度统计请求总量，适合计算 QPS、错误率 |
| `aicp_http_panics_total` | Counter | `scope`, `method`, `route` | HTTP handler panic 次数。panic 仍会继续抛出，由服务端 Recover 写响应；显式返回的 5xx 不计入 |
| `aicp_goroutine_panics_total` | Counter | `app_name`, `caller` | `safego.Go` / `safego.TryRecover` / `safego.ErrGroup` 接住的 goroutine panic。`app_name` 由使用方通过 `safego.SetAppName` 设置，本服务为 `aicp`。直接 `go func()` 不会进入 |
| `aicp_http_request_duration_milliseconds` | Histogram | `scope`, `method`, `route`, `http_status_code`, `le` | 按接口维度统计耗时分布（毫秒），适合计算 P50/P95/P99 延迟 |
| `aicp_query_search_duration_milliseconds` | Histogram | `entity`, `le` | `POST /api/query/search` 端到端耗时（毫秒） |
| `aicp_query_search_stage_duration_milliseconds` | Histogram | `entity`, `stage`, `le` | `POST /api/query/search` 分阶段耗时（毫秒） |

标签说明：
- `scope`: 接口所属服务域，当前为 `outer` 或 `inner`
- `method`: HTTP 方法，如 `GET` / `POST`
- `route`: 路由模板（例如 `/api/tasks/:task_id`），不是具体 URL
- `http_status_code`: HTTP 状态码（字符串）
- `le`: Histogram bucket 上界，仅 `*_duration_milliseconds` 会携带
- `entity`: 查询实体（`requirement` / `bug` / `project` / `work_item`）
- `stage`: 查询阶段（`build_filter` / `list_query` / `count_query` / `aggregate`）

## 2. 代码用量说明（如何埋点）

当前设计是“中间件采集 + metrics 包上报”：

1. 中间件在请求进入时记录开始时间、在响应返回时拿到状态码
2. 中间件调用：

```go
metrics.ObserveHTTPRequest(scope, method, route, statusCode, duration)
```

3. `ObserveHTTPRequest` 内部会：
   - 对 `aicp_http_requests_total` 计数 +1
   - 对 `aicp_http_request_duration_milliseconds` 写入一次耗时样本
   - 指标注册由 `metrics.go` 在包初始化时统一完成（集中维护“当前注册了哪些指标”）

建议：
- 新增路由时保持走统一路由注册封装，避免遗漏埋点
- `route` 使用路由模板而非原始 URL，防止高基数标签
- 如果后续增加业务标签（如租户、业务线），要先评估标签基数

## 3. Grafana 查询示例

> 时间窗口用 `$__rate_interval`，可直接在 Grafana Prometheus 数据源面板使用。

| 场景 | PromQL | Grafana 配置语句 |
| --- | --- | --- |
| 全量请求速率（RPS） | `sum(rate(aicp_http_requests_total[$__rate_interval]))` | `Legend: total-rps; Unit: reqps; Min step: 10s` |
| 按 scope 请求速率 | `sum by (scope) (rate(aicp_http_requests_total[$__rate_interval]))` | `Legend: {{scope}}; Unit: reqps; Stack: off` |
| 按接口请求速率（Top 10） | `topk(10, sum by (scope, method, route) (rate(aicp_http_requests_total[$__rate_interval])))` | `Legend: {{scope}} {{method}} {{route}}; Unit: reqps` |
| 全局错误率（5xx） | `sum(rate(aicp_http_requests_total{http_status_code=~"5.."}[$__rate_interval])) / sum(rate(aicp_http_requests_total[$__rate_interval]))` | `Legend: 5xx-error-rate; Unit: percentunit; Transform: *100 (optional)` |
| Panic 次数 | `sum(increase(aicp_http_panics_total[$__range])) by (route)` | `Legend: {{route}}; Unit: short` |
| 按 scope 错误率（5xx） | `sum by (scope) (rate(aicp_http_requests_total{http_status_code=~"5.."}[$__rate_interval])) / sum by (scope) (rate(aicp_http_requests_total[$__rate_interval]))` | `Legend: {{scope}}-5xx-rate; Unit: percentunit` |
| 全局 P95 延迟 | `histogram_quantile(0.95, sum by (le) (rate(aicp_http_request_duration_milliseconds_bucket[$__rate_interval])))` | `Legend: p95-latency; Unit: ms` |
| 按 scope P95 延迟 | `histogram_quantile(0.95, sum by (scope, le) (rate(aicp_http_request_duration_milliseconds_bucket[$__rate_interval])))` | `Legend: {{scope}}-p95; Unit: ms` |
| 按接口 P95 延迟（Top 10 慢接口） | `topk(10, histogram_quantile(0.95, sum by (scope, method, route, le) (rate(aicp_http_request_duration_milliseconds_bucket[$__rate_interval]))))` | `Legend: {{scope}} {{method}} {{route}}; Unit: ms` |
| Query Search 按 entity P95 | `histogram_quantile(0.95, sum by (entity, le) (rate(aicp_query_search_duration_milliseconds_bucket[$__rate_interval])))` | `Legend: {{entity}}-p95; Unit: ms` |
| Query Search 分阶段 P95 | `histogram_quantile(0.95, sum by (entity, stage, le) (rate(aicp_query_search_stage_duration_milliseconds_bucket[$__rate_interval])))` | `Legend: {{entity}} {{stage}} p95; Unit: ms` |

## 4. 仪表盘落地建议

- 建议至少建 2 个 Row：
  - `Overview`：总 RPS、总错误率、全局 P95
  - `By Scope / Route`：按 `scope` 与 `route` 的速率与延迟
- 对 `route` 维度图建议配合 `topk`，避免一次性渲染过多时序
- 错误率图建议加阈值线（例如 1%、5%）便于告警联动
