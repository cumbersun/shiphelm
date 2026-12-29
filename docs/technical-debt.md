# 技术债务与发布阻断

这是当前仍影响 v0.1 的问题清单，不收录已完成事项。状态依据当前源码和仓库配置；关闭条目时删除本行，解决依据由 Git 记录。P0 必须在公开候选前关闭；P1 必须在稳定发布前关闭，或由维护者明确接受并记录延期。

| ID | 优先级 | 问题与证据 | 退出条件 |
| --- | --- | --- | --- |
| TD-04 | P0 | Backend 侧跨平台（Linux/Windows）Gateway 绑定校验、设备列表/主动撤销接口与活跃 WS 即时断连已由 `S3-3` 完成；Gateway 企业默认地址与空 `SharedSecret`/通配 CORS 旁路已由 `S3-4` 清除并闭合；Local Gateway Linux/Windows 跨平台编译、平台受保护凭据存储（Linux Secret Service + `0600` 回退 / Windows DPAPI）与客户端撤销断连停机闭环已由 `S3-5` 完成；Gateway 公开源码构建发布脚本、校验和生成与遗留技能脱敏已由 `S3-7` 完成；Frontend Linux（Bash）/Windows（PowerShell）跨平台 `shiphelm-gateway` 绑定引导与已绑定设备列表/撤销交互已由 `S3-6` 完成；剩余 Windows 实机绑定、凭据保护与撤销重连验收（`S4-3`）待用户在 Windows 实机上完成后关闭本条目。 | 无企业默认地址；Linux 原生绑定、设备凭据保护、撤销和重连实机通过；Windows 实机待用户验收。 |

发现新的首发阻断时补充最小条目和可验证退出条件；不把已完成历史工作留在本表。应用自身已有的代码债务若不影响 v0.1，不在此汇总。

Gateway 环境切换配置与双端校验见 [Gateway 环境切换配置](architecture/gateway-environments.md)；Linux/Windows 实机验收仍归 TD-04。

Abee 公开研究链接的内部域名拒绝规则暂予保留，其公开卫生处置仍由 TD-07 跟踪。
