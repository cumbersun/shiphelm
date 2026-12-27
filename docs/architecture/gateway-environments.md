# Gateway 环境切换配置

单 Backend 的绑定和连接继续使用既有 `Gateway.ConversationBackendURL` 与本机 `BackendURL`；不配置切换列表不会阻断普通绑定。环境切换默认关闭，部署方必须分别配置 Backend 的 `Gateway.Environments` 和每台 Local Gateway 安装配置中的 `Environments`。共享契约不提供任何默认地址。

例如 Backend 配置（示例地址需替换为实际部署）：

```yaml
Gateway:
  ConversationBackendURL: https://backend.example.com
  Environments:
    - id: production
      name: Production
      backend_url: https://backend.example.com
      origins:
        - https://app.example.com
```

Gateway 的 `~/.shiphelm-gateway/config.json` 可包含多个同格式的 `Environments` 项，覆盖该机器允许切换到的每个 Backend。例如将以下字段加入现有 JSON 对象（保留其他字段和凭据配置）：

```json
"Environments": [{
  "id": "production",
  "name": "Production",
  "backend_url": "https://backend.example.com",
  "origins": ["https://app.example.com"]
}]
```

每个 Backend 的相应条目必须与 Gateway 中该目标的 `id`、`backend_url`、Origin 集合一致；保持各机器的配置同步。其他既有配置和本机凭据仍须正常设置。修改后重启对应服务使配置生效。

只允许明确配置的 HTTP(S) Backend 根地址和精确的 `scheme://host[:port]` Origin；不允许内嵌凭据、通配符、路径、查询、片段、重复 ID、Backend 或 Origin。配置缺失或非法时切换不可用。loopback 的环境入口从请求的浏览器 Origin 选择唯一映射，并要求目标 Backend 匹配；切换前 Gateway 从目标 Inner 的 `/internal/v1/gateway/config` 读取部署方映射，校验目标与 Origin 集合一致，失败时不绑定或切换。该接口应仅对受信网络与 Gateway 可访问，生产部署应使用 TLS 保护 Backend 连接。浏览器提供的请求数据不能增加信任关系。
