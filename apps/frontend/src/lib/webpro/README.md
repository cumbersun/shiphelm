# WebPro 前端监控

[WebPro 后台管理](https://console.volcengine.com/observe/apmplus-client/region:apmplus-client+cn-beijing/webpro/url_list?start_time=1792375316&end_time=1792634516&site_type=web&aid=1003202&org_id=2109428633)

链接自带固定时间范围，查看最新数据时请在后台调整时间筛选。

应用 ID：`1003202`。SDK 使用当前页面同源 CDN 路径：
`/cdn/fe/static/libs/webpro.js?aid=0&globalName=apmPlus`。

不固定域名：开启时从当前页面域名加载，避免跨域请求不带认证凭证而被 SSO 重定向。

仅构建环境 `prod` / `production` 注入启动脚本，上报环境统一为 `production`。预发仅用于接入验证，验证结束后已关闭。
环境取 Vite 配置中的 `process.env.env`，没有设置时取 mode。本地、测试、预发不加载 SDK、不上报，也没有 URL 强制开启入口。

Vite 在 HTML head 最前面注入预采集脚本，先于业务模块加载，捕获启动阶段异常和性能记录。沿用参考项目的 history 页面监控、白屏监控配置，关闭 resource 插件，其他能力采用 SDK 默认值。

认证完成后同步 `user.userId`；等待 5 秒仍未完成时匿名启动。账号切换同步新 ID，退出登录切换为新的匿名 ID。初始化与登录同步均不新增业务请求，不影响现有业务埋点。

SDK 地址经过 SSO 网关；需在已登录的生产浏览器确认响应是 JavaScript，并验证 SDK 实际上报地址可达。上线后在平台验证错误、白屏、页面访问及用户身份。当前未配置 release 和 Source Map 上传，错误堆栈暂不能保证映射到原始源码。

验证命令：`pnpm exec vitest run --config vitest.analytics.config.ts`、`pnpm build`。生产构建检查 HTML 包含应用 ID、同源 CDN 路径及 production 环境；本地、测试和预发构建应不包含监控启动脚本。测试使用 SDK 命令队列，不向生产发送监控数据。
