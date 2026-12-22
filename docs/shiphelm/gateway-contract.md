# Gateway 首发契约

WBS 1.2.2，基线 `24bf773dc`。路由和代理范围见[公开入口矩阵](public-interfaces.md)。共享 [Platform WebSocket v1 模块](../../packages/local-conversation-contract/README.md)继续作为帧、事件、限额和失败语义的事实源。

| 边界 | 现有入口与行为 | v0.1 实现约束 |
| --- | --- | --- |
| 用户授权与绑定 | 浏览器通过会话请求安装票据。Gateway 用 `POST /internal/v1/local-gateways/bind` 兑换设备凭据，更新本地存储。当前设备平台限定 Darwin。 | 票据短期一次性，限签发实例及用户。6.1 和 6.6/6.8 一起支持 Linux、Windows 的平台与架构。验证过期、重复、错误用户及跨实例换绑；客户端只在完整成功后保存新凭据。 |
| 设备身份和撤销 | 设备以独立 Bearer 连接 `/internal/v1/local-gateways/ws`；本机 forget 删除本地记录。 | 服务端管理设备授权与撤销；撤销后终止设备活动并拒绝重连，用户可重新签发票据绑定。Linux 和 Windows 使用用户态受保护存储。 |
| 平台会话 | `hello` / `hello.ack` 确认身份、能力和连接 ID；`run.dispatch` → `run.accepted` 或 `run.rejected`；设备发送 `run.events`，平台回 `run.events.ack`。 | HTTPS 站点通过 WSS 代理升级此一路由。重连以累计确认水位补送，按 Run ID 和序号保持有序。成功连接不代表执行成功，最终状态由持久化结果提供。 |
| 浏览器会话 | 设备在 loopback 注册 `/api/execution/v1/ws`。订阅 `run.subscribe` 携带 `run_id` 和 `after_seq`，产生 `run.event` 或 `history_gap`。显式 `run.stop` 回复 `run.stop_ack`，浏览器断开只终止订阅。 | 按精确 Origin 和本机连接凭据验证 6.2.2 的敏感操作授权，Web 从服务端读已持久化历史并续订。最终显示实际停止、完成、失败或中断状态。 |
| 结果与失败 | 共享模块定义错误码和可选的大结果分块能力。 | 保留既有 wire schema 和能力协商。验收重复帧、确认重试、丢帧、乱序、取消与完成竞态；可恢复失败保留本地事件，跨用户历史由 Backend 权限校验。 |

源码入口见 [Backend 路由](../../apps/backend/internal/handler/routes.go)、[绑定客户端](../../apps/local-gateway/internal/conversation/device/bind.go)、[平台 WS 客户端](../../apps/local-gateway/internal/conversation/platformclient/client.go)、[浏览器订阅处理](../../apps/local-gateway/internal/conversation/browserws/handler.go)和 [Web 会话消费](../../apps/frontend/src/views/local-conversation/session.ts)。真实浏览器和平台样本见[试点](gateway-pilot.md)。
