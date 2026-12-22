---
name: strategy_performance
type: test-case-strategy
description: 性能需求测试用例编写策略。适用于有明确 SLA 指标的性能验证场景，覆盖 API/服务端与 APP 端性能，关注响应时间、吞吐量、并发能力、资源消耗、性能退化检测及平台差异化。
---

# 性能需求测试策略 (Strategy: Performance)

## 适用场景

当需求类型包含 `performance` 时激活。典型特征：
- `constraints.performance` 中有数值化 SLA 指标（响应时间、并发数、吞吐量）
- 需求明确提到性能优化、容量规划或性能基线建立
- 技术变更可能影响系统承载能力（架构改造、模型切换等）
- 需要验证系统在不同负载下的表现
- APP 端：启动、渲染、内存、电量、包体积等性能需求

## 测试设计技术（9 种）

### 1. SLA 基线验证（SLA Validation）— 核心技术

适用：验证系统性能是否达到需求定义的指标

方法：
- 从 `constraints.performance` 中提取每个 SLA 指标
- 对每个指标构造至少 1 条验证用例
- 每条用例明确：测试条件（负载量级）、测量指标、目标阈值

常见 SLA 指标及验证方式：

| SLA 指标 | 测试方法 | 典型阈值 |
|----------|---------|---------|
| 单请求延迟（E2E） | 发送单个请求，记录响应时间 | < 200ms / < 500ms / < 2000ms |
| P95 延迟 | 发送 100+ 请求，取 95 分位 | < SLA 值 x 1.5 |
| TTFT（首 Token 时间） | 流式接口记录首个 Token 返回时间 | < 1000ms / < 2000ms |
| 吞吐量（QPS） | 固定并发持续请求，计算每秒完成数 | > 目标 QPS |
| 错误率 | 固定负载下统计错误请求占比 | < 1% / < 0.1% |
| 超时率 | 统计超过超时阈值的请求占比 | < 5% |

### 2. 负载梯度测试（Load Gradient Testing）

适用：验证系统在不同负载下的表现变化

方法：
- 设计 3 个负载级别：正常负载、峰值负载、压力负载
- 每个级别至少 1 条用例
- 记录各级别的延迟、吞吐量和错误率

| 级别 | 并发用户 | 说明 | 目的 |
|------|---------|------|------|
| normal | 预期并发的 50% | 日常使用场景 | 确认基本性能达标 |
| peak | 预期并发的 100% | 峰值使用场景 | 确认峰值下性能可接受 |
| stress | 预期并发的 150%-200% | 超出预期场景 | 找到系统性能拐点 |

### 3. 资源消耗基线（Resource Baseline）

适用：验证系统资源消耗在合理范围

方法：
- 监控正常负载下的 CPU、内存、Token 消耗
- 定义基线值和告警阈值
- 验证资源消耗不随时间异常增长（内存泄漏等）

### 4. 性能退化检测（Degradation Detection）

适用：对比变更前后的性能差异

方法：
- 使用相同的 query 集合和负载条件
- 对比新旧版本的延迟、吞吐量、错误率
- 性能退化超过 10% 需标记为 P1 问题

### 5. 基线对比法（Baseline Comparison）

适用：版本迭代、框架变更

方法：
- 建立基线值（启动时间、内存、CPU 等）
- 变更后执行相同场景，对比偏差
- 偏差超过阈值（如 10%）需分析根因

### 6. 长时间稳定性法（Long-Run Stability）

适用：内存泄漏、资源累积

方法：
- 持续运行 30min-2h，监控资源变化趋势
- 关注内存、句柄、连接数是否持续增长
- 无文档支撑时按通用稳定性要求设计

### 7. 场景组合法（Scenario Combination）

适用：多功能并发使用

方法：
- 多个功能同时运行（如列表滑动 + 网络请求 + 动画）
- 验证组合场景下的 FPS、CPU、内存
- 确保无相互干扰导致的性能劣化

### 8. 降级验证法（Degradation Verification）

适用：低端机、弱网

方法：
- 在低端设备或弱网环境下执行
- 验证性能降级策略是否生效（如简化动效、降低画质）
- 确保降级后仍满足最低可用标准

### 9. 恢复测试法（Recovery Testing）

适用：异常恢复、断线重连

方法：
- 模拟异常（断网、进程杀、内存压力）
- 验证恢复时间和恢复后正确性
- 记录恢复耗时、数据一致性

## 平台差异化

| 平台类型 | 性能关注点 | 特有问题 |
|---------|-----------|---------|
| Android | 内存碎片化、机型适配、后台限制 | ANR、内存泄漏、Bitmap 回收 |
| iOS | 内存压力、后台挂起、审核合规 | 内存警告、后台刷新限制 |
| Flutter | 渲染性能、平台通道、包体积 | Dart GC、Widget 重建、平台桥接延迟 |
| 通用 | 跨平台通用的性能验证 | - |

每个用例需标注 `platform` 字段（Android / iOS / Flutter / 通用）。

## 10 维性能指标体系

| 维度 | 核心指标示例 |
|------|------------|
| 启动性能 | 冷启动 ≤3s(Android)/≤2.5s(iOS)，热启动 ≤1s |
| 页面加载 | 首屏 ≤1s，完整 ≤2s |
| 渲染性能 | FPS ≥55，卡顿率 ≤5% |
| 实时数据 | 延迟 ≤100ms，无丢帧 |
| 内存性能 | 基础 ≤200MB(Android)/≤180MB(iOS)，峰值 ≤350MB |
| CPU 性能 | 空闲 ≤5%，活跃 ≤15%，峰值 ≤40% |
| 电量消耗 | 前台活跃 1h ≤8%，后台 1h ≤2% |
| 网络性能 | 流量 1h ≤50MB，网络切换恢复 ≤2s |
| 稳定性 | 崩溃率 ≤0.1%，ANR 率 ≤0.05% |
| 包体积 | Android ≤80MB，iOS ≤100MB |

## 低端机专项

低端机定义：
- Android: RAM ≤4GB / 32 位系统 / 老旧芯片
- iOS: iPhone X 以下 / RAM ≤2GB

低端机放宽指标：冷启动 ≤5s，页面 ≤2s，FPS ≥45，内存 ≤150MB

低端机专项场景：内存压力、低内存恢复、降级策略、极限稳定性、发热控制、32 位兼容

## 变更驱动场景化测试

| 变更类型 | 核心测试指标 |
|---------|-----------|
| 图片/视频/动效新增 | GPU ≤60%，内存增量 ≤50MB，FPS ≥50 |
| 新增页面 | 打开 ≤1-2s，内存增量 ≤20-50MB，释放率 ≥90% |
| 计算密集/列表滑动 | CPU ≤40%，FPS ≥55，1000+ 数据稳定 |
| 底层框架变更 | 启动变化 ≤10%，内存变化 ≤5%，CPU 变化 ≤2% |

## 用户体验性能专项（自驱型，无需文档支撑）

手势操作体验、页面导航返回体验、页面切换过渡、滚动列表体验、加载状态反馈、网络状态体验、异常场景体验

## 测试工具参考

| 平台 | 工具 | 用途 |
|-----|------|------|
| Android | Android Profiler, Systrace, LeakCanary | CPU/内存/泄漏 |
| iOS | Instruments, Xcode Memory Graph | 综合/内存 |
| Flutter | Flutter DevTools, Observatory | 性能/VM |
| 通用 | Charles/Fiddler, PerfDog | 网络/跨平台 |

## strategy_fields 扩展

```json
{
  "sla_target": {
    "metric": "cold_start_time",
    "threshold": 3000,
    "unit": "ms",
    "operator": "lt"
  },
  "load_profile": {
    "concurrent_users": 10,
    "duration_seconds": 60
  },
  "resource_limits": {
    "cpu_percent_max": 80,
    "memory_mb_max": 512,
    "tokens_per_request_max": 2000
  },
  "baseline_version": "v1.0",
  "degradation_threshold_percent": 10,
  "comparison_metrics": ["e2e_latency_avg", "e2e_latency_p95", "qps"],
  "platform": "Android",
  "device_tier": "standard",
  "performance_dimension": "startup",
  "change_type": "new_page",
  "test_tool": "Android Profiler",
  "test_environment": {
    "device": "Samsung Galaxy S21",
    "os_version": "Android 12",
    "network": "WiFi",
    "app_version": "v6.5.0"
  }
}
```

## 用例分类要求

| 类别 | 占比要求 | 说明 |
|------|---------|------|
| SLA 基线验证 | >= 20% | 每个 SLA 指标 1 条用例 |
| 正常负载 | >= 15% | 日常使用场景的性能表现 |
| 峰值/压力 | >= 10% | 峰值并发下的性能表现 |
| 资源消耗 | >= 10% | CPU/内存/Token 消耗 |
| 低端机专项 | >= 10% | 低端设备性能验证 |
| 用户体验 | >= 10% | 手势、导航、滚动等体验 |
| 退化对比 | >= 5% | 变更前后性能差异 |
| 持久运行 | >= 5% | 长时间运行的稳定性 |
| 恢复能力 | >= 5% | 过载/异常后恢复 |
| 变更专项 | 按需 | 图片/页面/框架变更驱动 |

## 用例编写规范

### 标题格式

`[维度]_[测试场景]_[平台]-P[0/1/2]`

示例：`[启动]_冷启动_Android-P0`、`[内存]_内存泄漏检测_通用-P1`

### 用例结构要求

每条用例必须包含：
- 测试环境：设备型号、系统版本、网络条件、App 版本
- 前置条件：设备状态、App 状态、数据准备
- 步骤 + 预期（量化指标）
- 性能指标：核心指标 + 阈值
- 测试工具：具体工具名称

### test_steps 要求

- 第 1 步：定义负载条件（并发数、持续时间、增长速率）或测试环境
- 第 2 步：执行负载测试或操作步骤
- 第 3 步：收集性能指标
- 第 4 步：与 SLA 阈值对比判定

### test_data 要求

- 必须包含 `load_profile`（负载配置）或 `test_environment`（APP 场景）
- 必须包含 `sla_target`（目标阈值）
- 如有对比基线，包含 `baseline_metrics`
- APP 用例包含 `platform`、`test_tool`

### expected_result 要求

- `validation_type` 为 `composite`
- `value_assertions` 必须包含数值化断言（如 `{"field": "p95_latency_ms", "operator": "lt", "value": 500}`）
- 所有数值阈值必须通过 Python 脚本验证

### pass_criteria 要求

- 必须量化，示例："P95 延迟 < 500ms, 错误率 < 1%, QPS > 100"
- 退化用例："相比基线版本，P95 延迟退化 < 10%"
- APP 用例："冷启动 ≤3s, FPS ≥55, 内存 ≤200MB"

## 与 locust-load-tester 的关系

本策略生成的用例为性能测试的"测试设计"层面，定义了要验证什么指标、在什么条件下。
实际执行层面由 `locust-load-tester` skill 完成（生成 Locust 脚本、执行压测、产出数据报告）。

两者的关系：
- 本策略 → 定义性能测试用例（What to test）
- locust-load-tester → 执行性能测试（How to test）
- 本策略的 `sla_target` → 传递给 locust-load-tester 作为准出标准

注：locust-load-tester 主要适用于 API/服务端压测；APP 端性能测试需使用平台工具（Android Profiler、Instruments 等）。

## 与主路由器 SKILL.md 的关系

本策略由 test-case-writer 主路由器根据 `constraints.performance` 或 `performance` 类型检测自动加载；支持与 business、api、ai_agent 等策略组合使用。

## 策略专项自检

- [ ] 每个 `constraints.performance` 中的 SLA 指标都有对应用例
- [ ] 包含正常/峰值/压力三个负载级别的用例
- [ ] 所有 SLA 阈值都有数值化的 pass_criteria
- [ ] 流式接口有 TTFT 验证用例
- [ ] 有资源消耗（CPU/内存/Token）的监控用例
- [ ] 变更类需求有性能退化对比用例
- [ ] 数值阈值已通过 Python 计算验证
- [ ] 长时间运行（>= 60s）的稳定性用例至少 1 条
- [ ] APP 用例标注 platform、test_tool、test_environment
- [ ] 低端机专项用例占比 >= 10%（若适用）
- [ ] 用户体验专项用例占比 >= 10%（若适用）
