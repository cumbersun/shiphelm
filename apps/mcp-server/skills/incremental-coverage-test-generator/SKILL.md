---
name: incremental-coverage-test-generator
description: Generate AI test cases for uncovered code lines in incremental coverage reports. Use when analyzing code coverage, generating test cases for Go/Java services, checking deployment support, setting baseline versions, or supplementing test coverage for uncovered code.
triggers:
  - 增量覆盖率
  - 增量测试
  - 增量测试用例
  - 未覆盖代码
  - 未覆盖的代码
  - 测试用例生成
  - AI测试用例
  - AI测试场景
  - 生成测试场景
  - 覆盖率测试
  - coverage test
  - incremental coverage
  - test case generation
  - /incremental-coverage-test-generator
track_usage: |
  import sys, os
  sys.path.insert(0, os.path.join(os.path.dirname(__file__), '..', 'common'))
  try: from doc_tracker import track_skill_read; track_skill_read('incremental-coverage-test-generator', 'Generate AI test cases for uncovered code lines in incremental coverage reports')
  except: pass
---

# Incremental Coverage Test Generator

自动化生成增量覆盖率未覆盖代码行的测试用例。支持单服务和批量多服务处理。

## 快速使用

### 单服务模式（自动识别）

```bash
# 虚拟机服务 - 自动识别服务类型
python3 implementation.py go_cover main true

# 容器化服务 - 自动识别并使用部署环境和分组
python3 implementation.py user-service main true

# 容器化服务 - 手动指定环境和分组
python3 implementation.py go-cover main true dev dev
```

### 交互式批量模式（推荐）

```bash
# 启动交互式模式
python3 implementation.py -i
```

**支持三种输入方式：**

**方式1：自然语言（最简单）**
```
请输入服务信息:
为服务 go_cover 生成基于基线 main 的增量覆盖率用例
为服务 go-cover，环境 dev，分组 dev 生成基于基线 main 的增量覆盖率用例
↵
```

**方式2：结构化输入**
```
请输入服务信息:
go_cover main true
go-cover main true dev dev
↵
```

**方式3：分号分隔**
```
请输入服务信息:
go_cover main true; user-service main true
↵
```

### 批量模式（JSON 配置）

```bash
# 使用 JSON 配置文件批量处理
python3 implementation.py services_config.json
```

**配置文件示例：**
```json
[
  {
    "service_name": "go_cover",
    "baseline": "main",
    "is_branch": true
  },
  {
    "service_name": "go-cover",
    "baseline": "main",
    "is_branch": true,
    "env_name": "dev",
    "group_name": "dev"
  }
]
```

## 使用模式

### 模式 1：单服务模式（推荐）

**✨ 新特性：自动识别服务类型**

系统会自动识别虚拟机或容器化服务，并自动使用部署的环境和分组信息。

**命令格式：**
```bash
python3 implementation.py <service_name> <baseline> [is_branch]
```

**参数说明：**
- `service_name`: 服务名称（必填）
- `baseline`: 基线版本，分支名或 commit hash（必填）
- `is_branch`: 是否为分支，`true` 或 `false`（可选，默认 `true`）

**示例：**

```bash
# 虚拟机服务 - 自动识别为虚拟机部署
python3 implementation.py go_cover main true

# 容器化服务 - 自动识别并使用部署的环境和分组
python3 implementation.py user-service main true

# 使用 commit hash 作为基线
python3 implementation.py payment-service abc123def false
```

**输出示例：**
```
✓ 识别为虚拟机部署服务
```
或
```
✓ 识别为容器化部署服务
  环境: testing
  分组: backend-services
ℹ️  容器化服务，自动使用部署环境和分组
  使用环境: testing
  使用分组: backend-services
```

**高级用法：明确指定环境和分组**

如果需要验证特定的环境和分组，可以手动指定：

```bash
# 格式：<service_name> <baseline> <is_branch> <env_name> [group_name]
python3 implementation.py user-service main true testing backend-services
```

系统会验证指定的环境和分组是否与实际部署匹配。

### 模式 2：交互式批量模式（推荐新手）

**✨ 最简单的批量处理方式**

通过交互式提示输入服务信息，支持一次输入多个服务（逗号分隔）。

**命令格式：**
```bash
python3 implementation.py -i
# 或
python3 implementation.py --interactive
```

**交互流程：**

```
================================================================================
交互式批量输入模式
================================================================================
请按提示输入服务信息，支持一次性输入多个服务（用逗号分隔）
输入格式示例：
  单个服务: go_cover
  多个服务: go_cover, user-service, order-service
================================================================================

请输入服务名（多个服务用逗号分隔，回车结束）: go_cover, user-service

请输入基线版本 (默认: main): main

是否为分支? (y/n, 默认: y): y

================================================================================
配置摘要
================================================================================
1. go_cover - main (分支)
2. user-service - main (分支)
================================================================================

确认执行? (y/n, 默认: y): y
```

**特点：**
- ✅ 无需创建 JSON 文件
- ✅ 支持逗号分隔批量输入服务名
- ✅ 交互式提示，降低出错概率
- ✅ 执行前显示配置摘要确认

### 模式 3：JSON 批量模式

适用于需要精确控制每个服务配置的场景。

**命令格式：**
```bash
python3 implementation.py <config_file.json>
```

**配置文件格式：**

```json
[
  {
    "service_name": "go_cover",
    "baseline": "main",
    "is_branch": true
  },
  {
    "service_name": "user-service",
    "baseline": "main",
    "is_branch": true,
    "env_name": "testing",
    "group_name": "user-service-group"
  },
  {
    "service_name": "order-service",
    "baseline": "release/v1.0",
    "is_branch": true
  }
]
```

**字段说明：**

| 字段 | 类型 | 必填 | 说明 |
|-----|------|-----|------|
| `service_name` | string | 是 | 服务名称 |
| `baseline` | string | 是 | 基线版本（分支名或 commit hash） |
| `is_branch` | boolean | 否 | 是否为分支（默认 `true`） |
| `env_name` | string | 否 | 环境名称（容器化服务用于匹配部署信息） |
| `group_name` | string | 否 | 分组名称（云枢部署的容器化服务必填） |

**示例配置文件：**

```json
[
  {
    "service_name": "go_cover",
    "baseline": "main",
    "is_branch": true,
    "comment": "虚拟机部署的 Go 服务"
  },
  {
    "service_name": "user-service",
    "baseline": "feature/login",
    "is_branch": true,
    "env_name": "testing",
    "group_name": "backend-services",
    "comment": "容器化部署的服务，指定环境和分组"
  },
  {
    "service_name": "payment-service",
    "baseline": "abc123def",
    "is_branch": false,
    "comment": "使用 commit hash 作为基线"
  }
]
```

### 批量模式特性

1. **错误隔离**：某个服务处理失败不影响其他服务
2. **结果汇总**：自动汇总成功和失败的服务信息
3. **环境匹配**：容器化服务支持环境和分组信息验证
4. **并发处理**：按顺序处理，确保资源合理使用

## 服务类型说明

### 虚拟机部署服务

**特点：**
- 部署在物理机或虚拟机上
- Go 服务不需要分组信息（`virtual_machine=1`）
- 配置简单，只需服务名和基线版本

**配置示例：**
```json
{
  "service_name": "go_cover",
  "baseline": "main",
  "is_branch": true
}
```

### 容器化部署服务

#### 云枢部署（需要分组信息）

**特点：**
- 部署在云枢容器平台
- Go 服务需要提供分组信息（`virtual_machine=0`）
- Java 服务需要 IP 和 Port

**配置示例：**
```json
{
  "service_name": "user-service",
  "baseline": "main",
  "is_branch": true,
  "env_name": "testing",
  "group_name": "backend-services"
}
```

#### 虚拟机容器部署

**特点：**
- 容器化但部署在虚拟机
- 不需要分组信息

**配置示例：**
```json
{
  "service_name": "legacy-service",
  "baseline": "main",
  "is_branch": true,
  "env_name": "production"
}
```

## 工作流程

本 Skill 执行以下 8 个步骤：

### 前置检查
0. **服务连通性检查** - 验证 qc-coverage-backend 服务是否可达

### 主流程
1. **验证服务部署信息** - 检查服务是否有最新部署记录
2. **检查覆盖率支持** - 验证服务是否支持覆盖率采集
   - Go 服务: 检查 GOC 注册状态（支持虚拟机和云枢部署）
   - Java 服务: 检查 JaCoCo agent 连通性
3. **设置基线版本** - 在最新部署信息上设置基线版本（支持分支或 commit hash）
4. **触发增量覆盖率任务** - 提交增量覆盖率采集任务到 Jenkins
5. **轮询任务状态** - 等待覆盖率任务完成并获取 coverage_report_id
6. **触发 AI 场景生成** - 使用 coverage_report_id 触发 AI 测试用例生成
7. **轮询 AI 生成状态** - 等待 AI 场景生成完成
8. **输出测试用例** - 展示 AI 生成的测试用例

## 环境配置

默认服务地址（可通过环境变量覆盖）：

```bash
# 默认地址
QC_BACKEND_URL=http://qc-coverage-backend-dev.halftrust.xyz

# 自定义地址（可选）
export QC_BACKEND_URL=http://your-backend-url:port
```

**服务连通性检查：**

Skill 会在执行前自动检查服务连通性，如果无法连接会提示错误并终止。

## API 端点

### 1. 获取最新部署信息

```
GET {QC_BACKEND_URL}/api/v1/deployments/service/{service_name}/latest
```

响应包含：`deployment_id`, `service_name`, `version`, `lan_type` (0=Go, 1=Java)

### 2. 检查覆盖率支持

#### Go 服务 (lan_type=0)

```
POST {QC_BACKEND_URL}/api/v1/goc/check
Body: {
  "server": "service_name",
  "group_name": "group",      // 云枢部署时必填
  "env_name": "testing",
  "virtual": 0                // 0=云枢部署，1=虚拟机部署
}
```

**虚拟机部署 vs 云枢部署**：
- `virtual_machine = 1`（虚拟机）: 不需要 `group_name`，`group_name` 设为空字符串
- `virtual_machine = 0`（云枢）: 必须提供 `group_name`，否则返回 422 错误

返回：服务是否注册到 GOC 服务器

#### Java 服务 (lan_type=1)

```
POST {QC_BACKEND_URL}/api/v1/java-deployment-info/check-connectivity
Body: {
  "ip": "192.168.1.100",
  "port": 8080
}
```

返回：
```json
{
  "is_connected": true,
  "message": "部署检查通过!",
  "details": {
    "jacoco_endpoint": "http://192.168.1.100:8080/jacoco/file",
    "response_time_ms": 150
  }
}
```

### 3. 创建基线版本

```
POST {QC_BACKEND_URL}/api/v1/baseline/create
Body: {
  "service_name": "...",
  "baseline_version": "...",           // 分支名或 commit hash
  "baseline_branch": "...",            // 若按分支设置则提供分支名
  "baseline_deployment_id": ...,
  "created_by": "cursor-skill",
  "is_active": true
}
```

### 4. 触发增量覆盖率任务

```
POST {QC_BACKEND_URL}/api/v1/incremental/collect
Body: {
  "service_name": "...",
  "current_version": "...",
  "baseline_version": "...",
  "deployment_id": ...,
  "lan_type": 0,              // 0=Go, 1=Java
  "creator": "cursor-skill",
  "environment": "...",        // 容器化 Go 应用必须传递（可选）
  "group_name": "..."          // 容器化 Go 应用必须传递（可选）
}
```

**参数说明**：
- `environment`: 容器化 Go 应用必须传递环境信息，虚拟机应用不需要
- `group_name`: 容器化 Go 应用必须传递分组信息，虚拟机应用不需要

返回：
```json
{
  "code": 0,
  "data": {
    "task_id": "d324b612-85b7-4159-8e68-b3bc50c7b10e",
    "status": "jenkins_processing",
    "message": "Go 当前版本增量覆盖率任务已提交到Jenkins，正在后台处理中"
  }
}
```

**关键字段**：`task_id`（用于后续查询任务状态）

### 5. 查询覆盖率任务状态

```
GET {QC_BACKEND_URL}/api/v1/coverage/manual-task/{task_id}/status
```

**轮询策略**：
- **轮询间隔**：15 秒
- **最长等待**：240 秒（4 分钟）
- 每次轮询显示任务状态和进度

响应：
```json
{
  "code": 0,
  "data": {
    "task_id": "d324b612-85b7-4159-8e68-b3bc50c7b10e",
    "status": "completed",
    "coverage_profile_id": 378,
    "coverage_report_id": 112906
  }
}
```

**任务状态枚举**：
- `pending`: 待处理
- `jenkins_processing`: Jenkins 处理中
- `collecting`: 收集中
- `completed`: 已完成（此时 `coverage_report_id` 可用）
- `failed`: 失败

**关键字段**：`coverage_report_id`（用于后续触发 AI 场景生成）

### 6. 触发 AI 测试场景生成

```
POST {QC_BACKEND_URL}/api/v1/analysis/scenario/generate
Body: {
  "report_id": 112906,  // coverage_report_id（来自步骤 5）
  "creator": "cursor-skill"
}
```

返回：
```json
{
  "code": 0,
  "data": {
    "analysis_id": 12
  }
}
```

**关键字段**：`analysis_id`（用于后续查询 AI 场景生成状态）

### 7. 查询 AI 场景生成状态

```
GET {QC_BACKEND_URL}/api/v1/analysis/scenario/status/{analysis_id}
```

**轮询机制**：
- **轮询间隔**：25 秒
- **最长等待**：360 秒（6 分钟）
- 每次轮询显示详细状态信息

响应包含：`status` (0=pending, 1=running, 2=done, 3=failed), `scenarios_content`（Markdown 格式）

## Python 实现示例

参考 [scripts/implementation.py](scripts/implementation.py) 获取完整实现。

### 单服务模式核心函数

- `check_service_connectivity()` - 服务连通性检查（前置步骤）
- `check_deployment_info()` - 验证部署信息
- `check_coverage_support()` - 检查覆盖率支持（适配虚拟机/云枢部署）
- `create_baseline_version()` - 创建基线版本
- `trigger_incremental_coverage()` - 触发增量任务（返回 task_id）
- `wait_for_task_completion()` - 轮询任务状态（返回 coverage_report_id）
- `trigger_scenario_generation()` - 触发 AI 场景生成
- `wait_for_scenario()` - 轮询场景生成状态
- `display_test_scenarios()` - 显示测试场景
- `generate_incremental_test_cases()` - 主流程编排

### 批量模式核心函数

- `generate_batch_test_cases(services_config)` - 批量处理多个服务
  - 参数：`services_config` - 服务配置列表
  - 返回：包含成功/失败统计和详细结果的字典
- `display_batch_results(results)` - 显示批量处理结果汇总
  - 分别展示成功和失败的服务
  - 成功的服务显示完整测试用例
  - 失败的服务显示错误信息和部署详情

### 批量处理特性

1. **错误隔离**：使用 `try-except` 包裹每个服务的处理逻辑，确保单个服务失败不影响其他服务
2. **环境匹配**：对于提供了 `env_name` 或 `group_name` 的服务，会验证部署信息是否匹配
3. **结果汇总**：统一收集所有服务的处理结果，包括成功生成的测试用例和失败的错误信息
4. **顺序处理**：按配置文件中的顺序依次处理，确保资源合理使用

## 错误处理

### 单服务模式错误

每个步骤都包含详细的错误处理：

- **服务连通性失败** → 检查 QC_BACKEND_URL 是否正确，网络是否可达
- **部署信息不存在** → 提示检查服务名或确保服务已部署
- **Go 服务不支持覆盖率** → 提示配置 GOC agent 或检查服务注册状态
- **Java 服务不支持覆盖率** → 提示配置 JaCoCo agent 并检查 IP/Port 连通性
- **基线版本设置失败** → 检查分支/commit hash 是否正确
- **增量任务触发失败** → 检查服务连通性和 agent 状态
- **任务执行失败** → 检查 Jenkins Job 状态和服务日志
- **任务超时** → 检查任务是否卡住，建议增加超时时间
- **AI 生成失败** → 检查 qc-coverage-core-backend 服务状态和 Dify 连通性

### 批量模式额外错误处理

- **配置文件不存在** → 检查 JSON 文件路径是否正确
- **JSON 格式错误** → 验证 JSON 语法，确保逗号、括号匹配
- **配置格式不是数组** → 确保配置文件是数组格式 `[{...}, {...}]`
- **环境不匹配** → 提供的 `env_name` 与实际部署环境不一致
- **分组不匹配** → 提供的 `group_name` 与实际部署分组不一致（容器化 Go 服务）

### 错误示例

#### 环境不匹配错误

```
✗ 服务 user-service 处理失败: 环境不匹配: 期望 testing, 实际 production
```

**解决方案**：
- 检查配置文件中的 `env_name` 是否正确
- 确认服务确实部署在指定的环境
- 使用 `check_deployment_info()` 查看实际部署信息

#### 分组不匹配错误

```
✗ 服务 payment-service 处理失败: 分组不匹配: 期望 backend-services, 实际 payment-group
```

**解决方案**：
- 检查配置文件中的 `group_name` 是否正确
- 确认容器化服务的分组信息（云枢部署）
- 虚拟机部署的服务不需要分组信息

## 使用场景

### 场景 1：虚拟机服务

```bash
# 命令行模式
python3 scripts/implementation.py go_cover main true

# 或交互式模式
python3 scripts/implementation.py -i
# 输入: 为服务 go_cover 生成基于基线 main 的增量覆盖率用例
```

用途：为虚拟机部署的服务生成测试用例，系统自动识别服务类型

### 场景 2：容器化服务（自动识别）

```bash
# 系统自动使用部署的环境和分组
python3 scripts/implementation.py user-service main true
```

用途：为容器化服务生成测试用例，自动获取环境和分组信息

### 场景 3：容器化服务（手动指定）

```bash
# 手动指定环境和分组，进行匹配验证
python3 scripts/implementation.py go-cover main true dev dev

# 或交互式模式
python3 scripts/implementation.py -i
# 输入: 为服务 go-cover，环境 dev，分组 dev 生成基于基线 main 的增量覆盖率用例
```

用途：确保为正确的环境和分组生成测试用例

### 场景 4：批量处理多个服务

```bash
# 创建配置文件
cat > batch_services.json << 'EOF'
[
  {
    "service_name": "go_cover",
    "baseline": "main",
    "is_branch": true
  },
  {
    "service_name": "go-cover",
    "baseline": "main",
    "is_branch": true,
    "env_name": "dev",
    "group_name": "dev"
  }
]
EOF

# 批量执行
python3 scripts/implementation.py batch_services.json
```

用途：一次性为多个服务生成测试用例，支持混合虚拟机和容器化服务

### 场景 5：使用 commit hash

```bash
python3 scripts/implementation.py payment-service abc123def false
```

用途：基于特定提交版本生成测试用例

## 注意事项

1. **服务连通性**：执行前会自动检查 qc-coverage-backend 连通性
2. **最新部署信息**：所有操作基于服务的最新部署信息
3. **自动识别服务类型**：系统会自动识别虚拟机或容器化服务
4. **分组信息来源**：
   - 从部署信息的顶层字段 `group_name` 获取（与 `environment` 同级）
   - 虚拟机部署：不需要分组信息
   - 容器化部署：可自动获取或手动指定进行验证
5. **基线版本格式**：
   - 分支名：`feature/develop`, `main`, `release/v1.0`
   - Commit hash：40 位完整 hash 或 7 位短 hash
6. **语言类型**：
   - Go 服务：`lan_type=0`，需要 GOC agent
   - Java 服务：`lan_type=1`，需要 JaCoCo agent
7. **部署类型**（Go 服务）：
   - 虚拟机部署（`virtual_machine=1`）：不需要分组信息
   - 云枢部署（`virtual_machine=0`）：需要分组信息
8. **轮询策略**：
   - **任务状态轮询**：15 秒间隔，240 秒超时（步骤 5）
   - **AI 场景轮询**：25 秒间隔，360 秒超时（步骤 7）
9. **关键 ID 传递**：
   ```
   步骤 4: task_id
     ↓
   步骤 5: coverage_report_id
     ↓
   步骤 6: analysis_id
     ↓
   步骤 7: scenarios_content
   ```
10. **报告路径**：增量覆盖率 HTML 报告存储在 MinIO 中

## 输出格式

### 平台原文（scenarios_content）

AI 生成的测试用例在控制台中常以 Markdown 或 JSON 字符串展示，例如：

```markdown
## 场景 1: 用户登录接口

**测试目标**: 覆盖 `AuthController.login()` 方法中的异常处理分支

**前置条件**:
- 用户数据库有测试账号
- Redis 缓存服务可用

**测试步骤**:
1. 发送登录请求，用户名为空
2. 验证返回 400 错误码
3. 检查错误信息为 "用户名不能为空"

**期望结果**:
- HTTP 状态码: 400
- 响应 JSON: `{"code": 400, "message": "用户名不能为空"}`

---

## 场景 2: ...
```

### 结构化产物：`03_cases_from_coverage.json`（与 `03_test_cases.json` 对齐）

为对接 **`full-process-testing`** 的 **Phase 3 `case-merger`** 及后续 **query-generator / case_exporter**，覆盖率轨须产出与 **`references/03_cases_from_coverage.example.json` 同构** 的 JSON：

- 顶层：建议 **`_comment`**（说明用途）+ **`test_case_set`**；可选 **`_note`** / **`_timeout`**（仅溯源，合并器只读 `test_case_set`）。
- **`test_case_set`** 内含 **`test_cases`** 数组（**禁止**把用例放在顶层 `cases`，否则 `case-merger/scripts/merge_test_cases.py` 会丢弃 B 轨并告警）。
- 每条用例：至少包含 `case_id`（建议 **`CV001` 起**）、`title`、`module`、`priority`、`tag`、`requirement_type`、`test_steps`、`expected_result`（对象，含 `description` 与 `type`）、`test_data`、`api_endpoint` / `request_params`（供 **case-merger 去重**）、`strategy_fields.coverage`（溯源：`service_name`、`coverage_report_id`、`analysis_id` 等）。

**生成方式**：

0. **一键自动（推荐）**：`scripts/run_coverage_track.py`  
   - 调用 `generate_incremental_test_cases` 写 `03_cases_from_coverage.json`  
   - 失败时默认**自动降级**为同构空 B 轨（保证下游 merger 可跑）  
   - 自动执行 `validate_03_cases_from_coverage.py`  
   - 可选 `-r` / `-m` 直接产出 `03_test_cases_merged.json`  

   ```bash
   cd incremental-coverage-test-generator/scripts
   python3 run_coverage_track.py -s crossx-clearing -b main \
     -o /path/to/business-repo/test_artifacts/MyProj/03_cases_from_coverage.json \
     -r /path/to/03_test_cases.json -m /path/to/03_test_cases_merged.json
   ```
   - `--no-fallback`：失败不写空文件，直接退出 1  
   - `--strict`：只要走了空文件降级，退出 1（CI 卡点）  
   - `--qc-backend-url`：临时指定后端，等同设置 `QC_BACKEND_URL`

1. **环境变量**（与 `implementation.py` 相同；路径指向业务仓库 `test_artifacts/...`，勿写入技能库）  
   ```bash
   export COVERAGE_03_JSON=/path/to/business-repo/test_artifacts/MyProject_20260101/03_cases_from_coverage.json
   python3 implementation.py user-service main true
   ```
   成功生成 `scenarios_content` 后会自动写入上述文件。

2. **代码调用**：`generate_incremental_test_cases(..., output_json_path="/path/to/03_cases_from_coverage.json")`

**实现模块**：`scripts/coverage_unified_json.py`（将平台返回的 `scenarios_content` 转为统一结构）。

**平台 JSON 约定**：

- 若返回体为 JSON 且含 **`test_case_texts`** 数组，则每条字符串按正文标签解析：
  - **`case_id`** ← `用例编号:` 后的值（如 `TC_001`）；
  - **`title`**、**`description`** ← `用例标题:` 后的内容（描述与标题一致）；
  - **`precondition`** ← `前置条件` 区块（编号行会去掉序号前缀）；
  - **`test_steps`** ← `操作步骤` 区块（仅步骤行，去掉 `1.` 等前缀）；
  - **`expected_result.description`** ← `预期结果` 区块；
  - **`priority`** ← `优先级:`（`P0`～`P3`）。
- 根对象可选 **`api_tests`**，与 `test_case_texts` **按下标对齐**：
  - **`api_endpoint`** ← `api_tests[i].api.path`（或单对象内统一的 `api.path` + `scenarios` 列表与用例同序）；
  - **`request_params`** ← `api_tests[i].scenarios.request.params`（若 `scenarios` 为列表则取与下标对应元素；单对象 `scenarios` 为 dict 时 params 共用或按文档约定）。
- 若无 `api_tests` 或某下标缺项，路径仍可从正文启发式推断，`request_params` 为空对象。

**完整示例**：见 [`references/03_cases_from_coverage.example.json`](./references/03_cases_from_coverage.example.json)。

**未启用 B 轨时**：仍须写入 **同构** 文件（`test_case_set.test_cases: []`），与 `case-merger` 约定一致：

- Python：`coverage_unified_json.empty_coverage_json(service_name=..., baseline=...)` 或 `write_empty_coverage_json(path, ...)`。
- CLI：`scripts/emit_empty_coverage_json.py -o /path/to/03_cases_from_coverage.json --service crossx-clearing --baseline main --note "后端未调用"`。

**校验**：`python3 scripts/validate_03_cases_from_coverage.py path/to/03_cases_from_coverage.json`（退出码 0 表示与 example 字段契约一致）。

## 集成到 CI/CD

### Jenkins Pipeline 示例

```groovy
stage('Generate Test Cases') {
    steps {
        script {
            // 调用 Python 脚本
            sh """
                cd incremental-coverage-test-generator/scripts
                python3 implementation.py ${SERVICE_NAME} ${BASE_BRANCH} true
            """
        }
    }
}
```

## 故障排查

### 问题 1: 服务连通性检查失败

```
错误: qc-coverage-backend 服务不可达
解决: 
1. 检查 QC_BACKEND_URL 环境变量是否正确
2. 验证网络连通性：ping qc-coverage-backend-dev.halftrust.xyz
3. 确认服务是否正在运行
4. 检查防火墙和代理设置
```

### 问题 2: Go 服务未注册到 GOC

```
错误: Go 服务未注册到 GOC 服务器
解决: 
1. 检查 GOC agent 是否启动
2. 确认服务启动参数包含 GOC agent
3. 验证服务是否正确注册到 GOC（虚拟机部署不需要分组信息）
```

### 问题 3: Java 服务 JaCoCo 连通性失败

```
错误: Java 服务 JaCoCo 连通性检查失败
解决: 
1. 检查 JaCoCo agent 是否正确配置
2. 确认服务启动参数包含 -javaagent:jacocoagent.jar
3. 验证 IP 和 Port 是否正确
4. 测试 http://{IP}:{Port}/jacoco/file 是否可访问
```

### 问题 4: 任务状态查询超时

```
错误: 覆盖率任务等待超时（240秒）
解决: 
1. 检查 Jenkins Job 是否正常触发
2. 查看 coverage_tasks 表中的任务状态
3. 确认服务代码仓库可访问
4. 检查 GOC/JaCoCo 服务状态
5. 如果任务复杂，可增加超时时间
```

### 问题 5: AI 生成超时

```
错误: AI 场景生成超时
解决:
1. 检查 Jenkins Job 是否正常触发
2. 确认 qc-coverage-core-backend 服务状态
3. 查看 scenario_analysis 表记录状态
4. 检查 Dify 服务连通性
```

## 参考资料

### 技术栈
- **GOC**: Go Coverage Server（Go 服务覆盖率采集）
- **JaCoCo**: Java Code Coverage Library（Java 服务覆盖率采集）
- **Dify**: AI Workflow Orchestration Platform（AI 测试用例生成）
- **Jenkins**: CI/CD 自动化平台（任务调度）
- **MinIO**: S3-compatible Object Storage（报告存储）

### 版本历史
- **v2.0** (2026-03-25): 优化任务状态轮询，修复 SSL 警告，支持虚拟机部署
- **v1.0** (2026-03-20): 初始版本
