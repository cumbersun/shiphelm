---
name: locust-load-tester
description: Locust压测skill。根据测试方案中的压测策略和API接口配置，自动生成Locust压测脚本、执行压测并生成压测报告。支持正常负载、峰值负载、阶梯压测（寻找系统拐点）等多种场景。由测试方案或用户主动请求触发。
---

# Locust 压测引擎 (Locust Load Tester)

## 触发条件

当满足以下**任一**条件时激活：

1. **测试方案驱动**：`02.5_test_plan.json` 的 `strategy.load_test.enabled` 为 `true`
2. **用户主动请求**：用户在对话中明确要求进行压测（如"对接口做压测"、"测试并发性能"、"压力测试"）
3. **准出标准包含**：`exit_criteria` 中包含 QPS/吞吐量/并发响应时间等压测相关指标
4. **编排器调度**：`ai-test-orchestrator` 在 Step 7 完成后判断需要执行压测

## 输入要求

### 必选输入

| 输入项 | 来源 | 说明 |
|--------|------|------|
| API 接口配置 | Step 7 / 用户提供 | base_url、method、headers、body_template |
| 压测参数 | 测试方案 / 用户 / 默认配置 | 并发用户数、增长速率、持续时间 |

### 可选输入

| 输入项 | 来源 | 说明 |
|--------|------|------|
| `02.5_test_plan.json` | test-plan-designer | 压测策略、场景配置、准出标准 |
| `04_queries.json` | query-generator | query 列表，用于构建压测请求池 |
| `06_batch_test.py` | batch-test-executor | 复用已有的 API 配置 |
| 阶梯压测配置 | 测试方案 / 用户 | StepLoadShape 参数 |

### 输入验证

```
CHECK 1: API 接口信息完整（base_url、method 不为空）
CHECK 2: 至少有一个压测场景配置（或使用默认配置）
CHECK 3: query 池非空（至少 1 条可用 query）
```

任一检查失败，停止并提示用户补充信息。

## 前置环境检查

### 1. 读取配置

读取 `.cursor/skills/config/mcp-config.json` 的 `locust` 配置块获取默认参数。

### 2. 安装 Locust 依赖

```bash
pip install locust gevent requests
```

检查 Locust 是否安装成功：

```bash
locust --version
```

### 3. 创建产物子目录

```bash
mkdir -p test_artifacts/{project_name}_{timestamp}/11_load_test_results
```

## 工作流程

### Step 1: 收集压测配置

**1.1 获取 API 接口信息**

优先从已有产物中复用，避免重复收集：

1. 检查 `06_batch_test.py` 中的 `agent_api` 配置
2. 检查编排器上下文中记录的 API 配置
3. 如果上述都不可用，向用户收集（优先请求 curl 命令）

**1.2 获取压测参数**

来源优先级：

1. `02.5_test_plan.json` → `strategy.load_test.scenarios`（最高优先级）
2. `mcp-config.json` → `locust` 配置块（默认值）
3. 用户对话中提供的参数

**1.3 构建压测场景列表**

如果测试方案中定义了多个场景，按顺序执行：

| 场景类型 | 说明 | 典型配置 |
|----------|------|----------|
| normal_load | 正常负载测试 | 50 用户, 10/s 增长, 60s |
| peak_load | 峰值负载测试 | 200 用户, 20/s 增长, 120s |
| stress_test | 压力测试（寻找拐点） | 阶梯增长, 每步+20用户, 最大500 |
| endurance_test | 耐久测试 | 100 用户, 持续 300s |
| spike_test | 尖峰测试 | 瞬间 500 用户, 10s |

如果测试方案未定义场景，使用默认的 `normal_load` 场景。

**1.4 构建 Query 请求池**

从 `04_queries.json` 中提取 query 列表：

1. 按场景分类（search/market/chat 等）分组
2. 为每个场景分配权重（如 search: 40%, market: 30%, chat: 30%）
3. 如果无 query 文件，要求用户提供至少 5 条测试 query

### Step 2: 生成 Locust 压测脚本

调用 `locust_generator.py` 生成定制化的 Locust 脚本：

```bash
python .cursor/skills/locust-load-tester/scripts/locust_generator.py \
  --api-config '{"base_url": "...", "method": "POST", "headers": {...}, "body_template": {...}}' \
  --queries-file {artifacts_dir}/04_queries.json \
  --scenarios '[{"name": "normal_load", "users": 50, "spawn_rate": 10, "run_time": "60s"}]' \
  --output {artifacts_dir}/10_locust_script.py
```

**生成的脚本特性：**

- 继承 `HttpUser`，配置 `host` 为目标 API 的 base_url
- 从 query 池随机选取 query，填充到 body_template 的 `{query}` 占位符
- 多场景通过 `@task(weight)` 分配权重
- 流式请求使用 `stream=True` + 逐 chunk 读取
- 自定义事件上报 TTFT、E2E 等指标
- 阶梯压测通过自定义 `LoadTestShape` 实现
- 错误率超过阈值（默认 50%）时触发 `environment.runner.quit()`

### Step 3: 执行压测

调用 `locust_runner.py` 执行压测：

```bash
python .cursor/skills/locust-load-tester/scripts/locust_runner.py \
  --locustfile {artifacts_dir}/10_locust_script.py \
  --results-dir {artifacts_dir}/11_load_test_results \
  --scenarios '[{"name": "normal_load", "users": 50, "spawn_rate": 10, "run_time": "60s"}]'
```

**执行流程：**

1. 按场景列表顺序逐个执行
2. 每个场景启动 Locust headless 模式：
   ```bash
   locust -f {locustfile} --headless \
     -u {users} -r {spawn_rate} -t {run_time} \
     --csv {results_dir}/{scenario_name} \
     --html {results_dir}/{scenario_name}_report.html \
     --only-summary
   ```
3. 实时监控输出（每 10 秒汇报）：
   - 当前活跃用户数
   - RPS（每秒请求数）
   - 平均响应时间
   - 错误率
   - 已发送总请求数
4. 场景执行完成后，检查结果文件是否生成
5. 所有场景执行完毕后，汇总结果

**阶梯压测执行：**

当场景配置 `step_load: true` 时，使用 Locust 的 LoadTestShape：

- 每个阶梯持续 `step_duration`（默认 30s）
- 每步增加 `step_users`（默认 20）个用户
- 达到 `max_users` 后保持运行一段时间
- 记录每个阶梯的 RPS 和响应时间，用于拐点分析

**异常处理：**

- API 连接失败：等待 10 秒后重试，最多 3 次
- 错误率 > 阈值：提前终止并记录最后稳定状态的指标
- 超时：记录部分结果并标记为 `incomplete`

### Step 4: 分析压测结果

调用 `load_report_analyzer.py` 分析结果并生成报告：

```bash
python .cursor/skills/locust-load-tester/scripts/load_report_analyzer.py \
  --results-dir {artifacts_dir}/11_load_test_results \
  --test-plan {artifacts_dir}/02.5_test_plan.json \
  --output-md {artifacts_dir}/12_load_test_report.md \
  --output-json {artifacts_dir}/12_load_test_report.json
```

**分析内容：**

#### 4.1 吞吐量分析

| 指标 | 说明 |
|------|------|
| 平均 RPS | 整体每秒请求数 |
| 峰值 RPS | 最大每秒请求数 |
| 稳定 RPS | 去除爬坡期后的稳态 RPS |
| RPS 趋势 | 随并发用户增长的 RPS 变化 |

#### 4.2 响应时间分布

| 指标 | 说明 |
|------|------|
| 平均响应时间 | 所有请求的平均值 |
| 中位数（P50） | 50% 请求在此时间内完成 |
| P90 | 90% 请求在此时间内完成 |
| P95 | 95% 请求在此时间内完成 |
| P99 | 99% 请求在此时间内完成 |
| 最大响应时间 | 最慢请求的响应时间 |

#### 4.3 错误率分析

| 指标 | 说明 |
|------|------|
| 总错误率 | 失败请求 / 总请求 |
| 错误类型分布 | 按 HTTP 状态码和异常类型分类 |
| 错误趋势 | 随时间推移的错误率变化 |

#### 4.4 系统拐点分析（阶梯压测）

- 识别 RPS 开始下降的并发用户数
- 识别 P95 响应时间开始急剧上升的并发用户数
- 识别错误率开始上升的并发用户数
- 综合判断系统最大安全并发数

#### 4.5 准出标准对照

读取 `02.5_test_plan.json` 的 `strategy.load_test.exit_criteria`，逐项对照：

| 准出指标 | 阈值 | 实际值 | 是否达标 |
|----------|------|--------|----------|
| 平均响应时间 | <= X ms | Y ms | 是/否 |
| P95 响应时间 | <= X ms | Y ms | 是/否 |
| 错误率 | <= X% | Y% | 是/否 |
| 最小 RPS | >= X | Y | 是/否 |

#### 4.6 性能优化建议

基于分析数据给出针对性建议：
- 响应时间过长 → 建议排查后端处理逻辑或数据库查询
- 错误率随并发增长 → 建议检查连接池、限流配置
- RPS 存在天花板 → 建议检查系统资源瓶颈（CPU/内存/网络）
- TTFT 过长 → 建议检查模型推理队列和预处理逻辑

### Step 5: 结果汇报

向用户汇报压测概况：

```
🔥 压测执行完成

📊 场景汇总：
  - normal_load: 50并发, 60s, RPS {rps}, 平均响应 {avg_rt}ms, 错误率 {err}%
  - peak_load: 200并发, 120s, RPS {rps}, 平均响应 {avg_rt}ms, 错误率 {err}%

📈 核心指标：
  - 峰值 RPS: {peak_rps}
  - P95 响应时间: {p95}ms
  - 最大并发承载: {max_users} 用户
  - 总请求数: {total_requests}

✅ 准出标准：{pass_count}/{total_count} 项达标
  - ✅ 平均响应时间 <= 3000ms: 实际 {val}ms
  - ❌ P95 响应时间 <= 5000ms: 实际 {val}ms

📁 产物文件：
  - 压测脚本: {artifacts_dir}/10_locust_script.py
  - 原始结果: {artifacts_dir}/11_load_test_results/
  - 分析报告: {artifacts_dir}/12_load_test_report.md
```

## 输出产物

| 产物文件 | 格式 | 说明 |
|---------|------|------|
| `10_locust_script.py` | Python | 生成的 Locust 压测脚本 |
| `11_load_test_results/` | 目录 | Locust 原始结果（CSV + HTML） |
| `11_load_test_results/{scenario}_stats.csv` | CSV | 各场景的请求统计 |
| `11_load_test_results/{scenario}_stats_history.csv` | CSV | 时间序列统计（用于趋势分析） |
| `11_load_test_results/{scenario}_failures.csv` | CSV | 失败请求详情 |
| `11_load_test_results/{scenario}_exceptions.csv` | CSV | 异常详情 |
| `11_load_test_results/{scenario}_report.html` | HTML | Locust 自带的 HTML 报告 |
| `12_load_test_report.md` | Markdown | 压测分析报告 |
| `12_load_test_report.json` | JSON | 结构化压测数据（供下游消费） |

### 12_load_test_report.json 结构

```json
{
  "load_test_report": {
    "metadata": {
      "project_name": "项目名称",
      "executed_at": "YYYY-MM-DD HH:mm:ss",
      "locust_version": "2.x.x",
      "total_duration_seconds": 180
    },
    "scenarios": [
      {
        "name": "normal_load",
        "config": {
          "users": 50,
          "spawn_rate": 10,
          "run_time": "60s"
        },
        "results": {
          "total_requests": 5000,
          "total_failures": 10,
          "error_rate": 0.002,
          "avg_response_time_ms": 1200,
          "median_response_time_ms": 1000,
          "p90_response_time_ms": 2000,
          "p95_response_time_ms": 2500,
          "p99_response_time_ms": 4000,
          "max_response_time_ms": 8000,
          "min_response_time_ms": 200,
          "avg_rps": 83.3,
          "peak_rps": 120,
          "avg_content_length": 1500
        },
        "error_distribution": {
          "ConnectionError": 5,
          "HTTP 500": 3,
          "Timeout": 2
        }
      }
    ],
    "inflection_point": {
      "detected": true,
      "max_safe_users": 150,
      "rps_at_inflection": 95,
      "p95_at_inflection_ms": 4500,
      "description": "在并发用户数达到 150 时，P95 响应时间开始急剧上升"
    },
    "exit_criteria_check": {
      "total": 4,
      "passed": 3,
      "failed": 1,
      "details": [
        {
          "criterion": "avg_response_time_ms",
          "threshold": 3000,
          "actual": 1200,
          "passed": true
        }
      ]
    },
    "recommendations": [
      {
        "category": "performance",
        "severity": "medium",
        "finding": "P95 响应时间在峰值负载下超过阈值",
        "suggestion": "建议检查后端连接池配置和数据库查询优化"
      }
    ]
  }
}
```

## 质量自检清单

输出前检查以下项目：

- [ ] Locust 脚本语法正确，可直接执行
- [ ] 所有配置的压测场景均已执行完成（或标记为 incomplete 并说明原因）
- [ ] CSV 结果文件存在且数据完整
- [ ] 压测报告包含吞吐量、响应时间、错误率三大核心维度
- [ ] 阶梯压测场景有拐点分析（如适用）
- [ ] 准出标准对照表完整，每项有实际值和达标判定
- [ ] 性能优化建议与实际数据对应，不是通用模板
- [ ] `12_load_test_report.json` 结构完整，可被下游 skill 解析

## 下游消费指南

| 下游 Skill | 消费字段 | 用途 |
|-----------|---------|------|
| test-report-analyzer | `12_load_test_report.json` 全量 | 将压测结果纳入最终测试报告 |
| lark-report-publisher | `12_load_test_report.md` | 作为最终报告附录发布到飞书 |
| ai-test-orchestrator | `exit_criteria_check` | 判断压测是否达到准出标准 |

## 异常处理

| 异常场景 | 处理策略 |
|----------|---------|
| Locust 未安装 | 自动执行 `pip install locust`，安装失败则提示用户手动安装 |
| API 连接失败 | 先用 curl 验证 API 可达性，不可达则停止并提示 |
| 压测中错误率 > 50% | 提前终止当前场景，记录已采集数据，继续下一场景（如有） |
| 阶梯压测未检测到拐点 | 记录为"在测试范围内未观察到明显拐点"，建议增大 max_users 重测 |
| 结果文件生成失败 | 检查磁盘空间和写入权限，重试一次 |
| 压测脚本执行超时 | 默认总超时 = 所有场景 run_time 之和 × 1.5，超时后强制终止 |
| query 池为空 | 要求用户提供至少 5 条测试 query，或使用默认"你好"作为基准测试 |
| 产物目录不存在 | 自动创建完整目录结构 |

## 独立使用模式

除编排器调度外，该 skill 也支持独立触发：

用户在对话中直接请求压测时（如"帮我对这个接口做压测"），无需经过完整的 9 步测试流程：

1. 向用户收集 API 接口信息（优先 curl 命令）
2. 确认压测参数（并发数、持续时间等）
3. 生成 Locust 脚本
4. 执行压测
5. 生成报告并展示结果

此模式下产物目录使用独立命名：`test_artifacts/loadtest_{timestamp}/`

## 注意事项

- 压测可能对目标服务造成较大压力，执行前需确认测试环境（**严禁在生产环境执行**）
- 阶梯压测的 max_users 应根据系统预期承载量合理设置，避免过大导致测试环境崩溃
- 流式接口的压测需要特别处理响应读取逻辑，避免连接累积
- 压测脚本中的 API Key 等敏感信息不应写入报告或提交到版本控制
- 多场景按顺序执行，场景之间有 10 秒冷却期，确保系统恢复到基线状态
- Locust 的 HTML 报告可直接在浏览器中查看，提供交互式图表
- 压测结果受网络环境影响较大，建议在稳定网络环境下执行
- 如果目标 API 有限流策略，需在压测参数中体现（避免超出限流触发大量 429 错误）
