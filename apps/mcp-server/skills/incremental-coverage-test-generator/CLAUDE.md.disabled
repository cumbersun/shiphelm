# incremental-coverage-test-generator - AI 上下文文档

## 技能概述

**技能名称**: `incremental-coverage-test-generator`
**技能类型**: 工具与文档类
**技能描述**: 为增量覆盖率未覆盖代码行自动生成 AI 测试用例，支持单服务和批量多服务处理

---

## 核心功能

本技能通过以下 8 步流程自动生成增量测试用例：

1. **服务连通性检查** - 验证 qc-coverage-backend 服务是否可达
2. **验证服务部署信息** - 检查服务是否有最新部署记录
3. **检查覆盖率支持** - 验证服务是否支持覆盖率采集
   - Go 服务: 检查 GOC 注册状态（支持虚拟机和云枢部署）
   - Java 服务: 检查 JaCoCo agent 连通性
4. **设置基线版本** - 在最新部署信息上设置基线版本
5. **触发增量覆盖率任务** - 提交增量覆盖率采集任务到 Jenkins
6. **轮询任务状态** - 等待覆盖率任务完成并获取 coverage_report_id
7. **触发 AI 场景生成** - 使用 coverage_report_id 触发 AI 测试用例生成
8. **输出测试用例** - 展示 AI 生成的测试用例

**批量模式特性**：
- 支持多服务并发处理
- 错误隔离：某服务失败不影响其他服务
- 结果汇总：自动统计成功/失败并展示详细信息
- 环境匹配：支持容器化服务的环境和分组验证

---

## 关键参数

### 单服务模式

- **service_name**: 服务名称（必需）
- **baseline**: 基线版本（分支名或 commit hash）（必需）
- **is_branch**: 是否为分支（默认: True）
  - `True`: baseline 是分支名（如 `main`, `feature/develop`）
  - `False`: baseline 是 commit hash（如 `abc123def456`）

### 批量模式

**JSON 配置文件字段：**

| 字段 | 类型 | 必填 | 说明 |
|-----|------|-----|------|
| `service_name` | string | 是 | 服务名称 |
| `baseline` | string | 是 | 基线版本（分支名或 commit hash） |
| `is_branch` | boolean | 否 | 是否为分支（默认 `true`） |
| `env_name` | string | 否 | 环境名称（容器化服务用于匹配部署信息） |
| `group_name` | string | 否 | 分组名称（云枢部署的 Go 容器服务必填） |

---

## 环境配置

### 环境变量

```bash
# 默认服务地址
QC_BACKEND_URL=http://qc-coverage-backend-dev.halftrust.xyz

# 自定义服务地址（可选）
export QC_BACKEND_URL=http://your-backend-url:port
```

### 依赖安装

```bash
pip install requests
```

---

## 使用方式

### 模式 1：单服务模式

#### 虚拟机部署服务

```bash
# 基本用法（虚拟机部署，无需环境和分组）
python3 scripts/implementation.py <service_name> <baseline> [is_branch]

# 示例
python3 scripts/implementation.py go_cover main true
python3 scripts/implementation.py go_cover abc123def false
```

#### 容器化部署服务

```bash
# 容器化服务（需要环境和分组信息）
python3 scripts/implementation.py <service_name> <baseline> <is_branch> <env_name> [group_name]

# 示例：容器化 Go 服务（带环境和分组）
python3 scripts/implementation.py user-service main true testing backend-services

# 示例：容器化服务（仅环境）
python3 scripts/implementation.py order-service main true production
```

### 模式 2：批量模式

```bash
# 使用 JSON 配置文件
python3 scripts/implementation.py <config_file.json>

# 示例
python3 scripts/implementation.py services_config.json
```

**配置文件示例（`services_config.json`）：**

```json
[
  {
    "service_name": "go_cover",
    "baseline": "main",
    "is_branch": true,
    "_comment": "虚拟机部署的 Go 服务"
  },
  {
    "service_name": "user-service",
    "baseline": "main",
    "is_branch": true,
    "env_name": "testing",
    "group_name": "backend-services",
    "_comment": "容器化部署服务（云枢）"
  },
  {
    "service_name": "payment-service",
    "baseline": "abc123def",
    "is_branch": false,
    "_comment": "使用 commit hash 作为基线"
  }
]
```

---

## 典型使用场景

### 场景 1: 虚拟机部署服务

```bash
python3 scripts/implementation.py go_cover main true
```

用途：为虚拟机部署的服务生成测试用例，无需环境和分组信息

### 场景 2: 容器化部署服务（带环境和分组）

```bash
python3 scripts/implementation.py user-service main true testing backend-services
```

用途：为容器化部署的 Go 服务生成测试用例，指定环境和分组确保匹配正确的部署实例

### 场景 3: 批量多服务测试

```bash
# 1. 创建配置文件
cat > batch_services.json << 'EOF'
[
  {"service_name": "go_cover", "baseline": "main", "is_branch": true},
  {
    "service_name": "user-service", 
    "baseline": "main", 
    "is_branch": true,
    "env_name": "testing",
    "group_name": "backend-services"
  },
  {"service_name": "order-service", "baseline": "main", "is_branch": true}
]
EOF

# 2. 批量执行
python3 scripts/implementation.py batch_services.json
```

用途：一次性为多个服务生成测试用例

### 场景 4: 容器化服务环境匹配

```bash
# 指定环境和分组，确保匹配正确的部署
python3 scripts/implementation.py payment-service main true production payment-group
```

用途：确保为正确的环境和分组生成测试用例，避免匹配错误的部署实例

---

## 输出格式

### 单服务模式输出

```
================================================================================
增量覆盖率测试用例生成器 - v1.0
================================================================================
服务名称: go_cover
基线版本: main (分支)
目标后端: http://qc-coverage-backend-dev.halftrust.xyz
================================================================================

[步骤 1/8] 检查服务连通性
✓ 服务连通性正常

[步骤 2/8] 获取服务部署信息
✓ 部署信息获取成功
  - 部署ID: 12345
  - 当前版本: feature/test-branch
  - 语言类型: Go

...

[步骤 8/8] AI 场景生成完成
✓ 测试场景生成成功

================================================================================
📋 AI 生成的测试用例
================================================================================

✅ 共生成 7 个测试用例

================================================================================
【测试用例 1/7】
================================================================================
用例标题: 测试用户注册接口
前置条件: 数据库已连接
测试步骤:
  1. 调用 POST /api/register
  2. 传入参数: {"username": "test", "password": "123456"}
预期结果: 返回 200，用户创建成功
```

### 批量模式输出

```
================================================================================
批量生成增量覆盖率测试用例
================================================================================
待处理服务数: 3

================================================================================
处理服务 [1/3]: go_cover
================================================================================
基线版本: main (分支)

[步骤执行过程...]

✓ 服务 go_cover 处理成功！

================================================================================
处理服务 [2/3]: user-service
================================================================================
基线版本: main (分支)
环境: testing
分组: backend-services

[步骤执行过程...]

✓ 服务 user-service 处理成功！

================================================================================
处理服务 [3/3]: payment-service
================================================================================
基线版本: abc123def (commit)

[步骤执行过程...]

✗ 服务 payment-service 处理失败: 服务不支持覆盖率采集

================================================================================
批量处理结果汇总
================================================================================
总服务数: 3
成功: 2 个
失败: 1 个
================================================================================

================================================================================
✓ 成功生成测试用例的服务 (2 个)
================================================================================

================================================================================
服务 [1/2]: go_cover
================================================================================
基线版本: main (分支)
部署ID: 12345
当前版本: feature/test-branch
语言类型: Go

📋 AI 生成的测试用例
...

================================================================================
✗ 处理失败的服务 (1 个)
================================================================================

服务 [1/1]: payment-service
  基线版本: abc123def (commit)
  错误信息: 服务不支持覆盖率采集

================================================================================
✓ 批量处理完成！
================================================================================
```

---

## 技术栈与依赖

- **GOC**: Go Coverage Server（Go 服务覆盖率采集）
- **JaCoCo**: Java Code Coverage Library（Java 服务覆盖率采集）
- **Dify**: AI Workflow Orchestration Platform（AI 测试用例生成）
- **Jenkins**: CI/CD 自动化平台（任务调度）
- **MinIO**: S3-compatible Object Storage（报告存储）

---

## 错误处理

### 常见错误与解决方案

#### 1. 服务连通性检查失败

**错误提示**: qc-coverage-backend 服务不可达

**解决方案**:
- 检查 `QC_BACKEND_URL` 环境变量是否正确
- 验证网络连通性
- 确认服务是否正在运行
- 检查防火墙和代理设置

#### 2. Go 服务未注册到 GOC

**错误提示**: Go 服务未注册到 GOC 服务器

**解决方案**:
- 检查 GOC agent 是否启动
- 确认服务启动参数包含 GOC agent
- 验证服务是否正确注册到 GOC
- 虚拟机部署不需要环境和分组信息（`virtual_machine=1`）
- 容器化部署必须提供环境和分组信息（`virtual_machine=0`），系统会自动传递 `environment` 和 `group_name` 到 `/api/v1/incremental/collect` 接口

#### 3. Java 服务 JaCoCo 连通性失败

**错误提示**: Java 服务 JaCoCo 连通性检查失败

**解决方案**:
- 检查 JaCoCo agent 是否正确配置
- 确认服务启动参数包含 `-javaagent:jacocoagent.jar`
- 验证 IP 和 Port 是否正确
- 测试 `http://{IP}:{Port}/jacoco/file` 是否可访问

#### 4. 任务状态查询超时

**错误提示**: 覆盖率任务等待超时（240秒）

**解决方案**:
- 检查 Jenkins Job 是否正常触发
- 查看 `coverage_tasks` 表中的任务状态
- 确认服务代码仓库可访问
- 检查服务覆盖率采集配置
- 增加 timeout 参数值

#### 5. 容器化应用任务失败

**错误提示**: 覆盖率任务失败或超时

**原因**:
- 容器化 Go 应用调用 `/api/v1/incremental/collect` 时需要传递 `environment` 和 `group_name` 参数
- 如果未传递或传递错误的环境/分组信息，任务会失败

**解决方案**:
- 系统会自动从部署信息的顶层字段获取 `environment` 和 `group_name`
- 确保部署信息中包含正确的 `environment` 和 `group_name` 字段
- 手动指定环境/分组时，确保与部署信息中的环境/分组匹配
- 检查 GOC/JaCoCo 服务状态
- 如果任务复杂，可增加超时时间

#### 5. AI 生成超时

**错误提示**: AI 场景生成超时

**解决方案**:
- 检查 Jenkins Job 是否正常触发
- 确认 qc-coverage-core-backend 服务状态
- 查看 `scenario_analysis` 表记录状态
- 检查 Dify 服务连通性

---

## 重要注意事项

1. **服务连通性**: 执行前会自动检查 qc-coverage-backend 连通性
2. **最新部署信息**: 所有操作基于服务的最新部署信息
3. **基线版本格式**:
   - 分支名: `feature/develop`, `main`, `release/v1.0`
   - Commit hash: 40 位完整 hash 或 7 位短 hash
4. **语言类型**:
   - Go 服务: `lan_type=0`，需要 GOC agent
   - Java 服务: `lan_type=1`，需要 JaCoCo agent
5. **部署类型**（Go 服务）:
   - 虚拟机部署（`virtual_machine=1`）: 不需要分组信息
   - 云枢部署（`virtual_machine=0`）: 必须提供分组信息
6. **轮询策略**:
   - **任务状态轮询**: 15 秒间隔，240 秒超时（步骤 5）
   - **AI 场景轮询**: 25 秒间隔，360 秒超时（步骤 7）
7. **关键 ID 传递**:
   ```
   步骤 4: task_id
     ↓
   步骤 5: coverage_report_id
     ↓
   步骤 6: analysis_id
     ↓
   步骤 7: scenarios_content
   ```

---

## 文件结构

```
incremental-coverage-test-generator/
├── SKILL.md              # 技能详细文档（面向用户）
├── CLAUDE.md             # AI 上下文文档（本文件）
├── COPY_SUMMARY.md       # 变更摘要
└── scripts/
    └── implementation.py # 主要实现脚本
```

---

## API 端点概览

| 步骤 | 端点 | 方法 | 说明 |
|-----|------|-----|------|
| 1 | `/api/v1/deployments/service/{service_name}/latest` | GET | 获取最新部署信息 |
| 2a | `/api/v1/goc/check` | POST | Go 服务覆盖率支持检查 |
| 2b | `/api/v1/java-deployment-info/check-connectivity` | POST | Java 服务覆盖率支持检查 |
| 3 | `/api/v1/baseline/create` | POST | 创建基线版本 |
| 4 | `/api/v1/incremental/collect` | POST | 触发增量覆盖率任务 |
| 5 | `/api/v1/coverage/manual-task/{task_id}/status` | GET | 查询任务状态 |
| 6 | `/api/v1/analysis/scenario/generate` | POST | 触发 AI 场景生成 |
| 7 | `/api/v1/analysis/scenario/status/{analysis_id}` | GET | 查询 AI 生成状态 |

---

## 版本历史

- **v2.0** (2026-03-25): 优化任务状态轮询，修复 SSL 警告，支持虚拟机部署
- **v1.0** (2026-03-20): 初始版本

---

**最后更新**: 2026-03-25
**维护者**: QC-Skill Project Team
