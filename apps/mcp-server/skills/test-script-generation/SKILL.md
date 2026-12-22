---
name: test-script-generation
description: 测试脚本生成规范 - 测试类型规范（API自动化测试、集成测试、端到端测试、转自动化测试）和AI自主测试工作流程
---

# 测试类型规范

> ⚠️ **【核心规范】本规范定义了不同测试类型的编写规范和最佳实践**

本规范定义了测试脚本生成的完整体系，包括：
- 测试类型规范（API自动化测试、集成测试、端到端测试、转自动化测试）
- AI自主测试工作流程（从需求分析到测试报告生成的完整流程）

### 与 `full-process-testing` 编排衔接（**必须**）

当由 **`full-process-testing`** 进入 Phase 4 时，结构化用例的**唯一**输入文件为业务仓库中的：

`test_artifacts/{project}/`**`03_test_cases_merged.json`**

| 项 | 说明 |
|----|------|
| **读取内容** | 顶层 **`cases`** 数组；可选 **`merge_meta`** 用于日志与追溯 |
| **禁止** | 以 **`03_test_cases.json`**（未融合）作为本编排下的代码生成输入 |
| **B 轨为空** | merged 文件仍须存在（由 `case-merger` 产出，可与需求轨等价） |
| **路由** | 按每条用例的 **`requirement_type`**（如 `api` / `integration` 等）选择本 skill 下对应 `references/*.md` |

单独使用本 skill（非全流程）时，若用户仅提供 `03_test_cases.json`，须在对话中显式说明**未走双轨融合**，并建议先产出 merged 再生成代码。

## 📑 快速导航

### 测试类型
- [API自动化测试规范](references/api-auto-test.md) - API自动化测试规范（单接口测试）
- [集成测试规范](references/integration-test.md) - 集成测试自动化用例规则
- [端到端测试规范](references/e2e-test.md) - 端到端测试自动化用例规则
- [转自动化测试规范](references/test-case-to-automation.md) - 测试用例转自动化测试规范

### AI自主测试工作流程
- [AI自主测试工作流程](references/ai-autonomous-testing-workflow.md) - AI Agent自主执行测试工作的完整流程

### 规范层级

```
第0层：核心规范层
  └─ test-development-foundation（测试开发基础）

第1层：基础规范层
  ├─ test-development-foundation（pytest框架规范）
  └─ test-case-design（测试用例设计）

第2层：应用规范层（本规范）
  ├─ api-auto-test（API自动化测试）
  ├─ integration-test（集成测试）
  ├─ e2e-test（端到端测试）
  ├─ test-case-to-automation（转自动化测试）
  └─ ai-autonomous-testing-workflow（AI自主测试工作流程）

第3层：检查规范层
  └─ bug-identification-management（Bug识别与管理）
```

---

## 📋 规范说明

**本规范用于统一不同测试类型的编写规范和最佳实践**，确保测试用例符合各类型测试的特点和要求。

### 新增：代码风格继承（强制）

**生成自动化代码前，必须参考业务工作区内原有的自动化代码**，确保风格一致性。

```python
# 自动发现流程（Phase 4 执行）
def discover_code_style(workspace_path: Path) -> CodeStyle:
    """发现业务工作区的代码风格"""
    
    # 1. 寻找参考代码
    reference_files = find_reference_tests(workspace_path)
    
    # 2. 分析风格特征
    style = analyze_code_style(reference_files)
    
    # 3. 生成风格摘要
    return CodeStyle(
        file_headers=style.headers,        # 文件头格式
        imports=style.imports,              # 导入顺序和风格
        class_decorators=style.decorators,  # 类装饰器
        method_patterns=style.methods,      # 方法命名和结构
        assertion_style=style.assertions,   # 断言风格
        comments_language=style.language    # 注释语言（中文/英文）
    )
```

**必须读取的参考文件**（按优先级）：
1. `.cursor/skills/{project}/references/*code-style*` - 项目特定的代码风格参考
2. `test_cases/{module}/test_*_prod.py` - 生产环境测试脚本
3. `test_cases/{module}/test_*.py` - 其他测试脚本
4. 最近修改的测试文件（`ls -lt test_cases/**/*.py | head -5`）

**提取的风格要素**：
| 要素 | 提取来源 | 示例 |
|------|----------|------|
| 文件头模板 | 参考文件的头部注释 | `# description: ... # author: ...` |
| 导入顺序 | import 语句分组 | 标准库 → 第三方 → 项目模块 |
| 类命名 | `class Test*` | `TestOrderFuture` vs `Test_OrderFuture` |
| 装饰器顺序 | 方法装饰器堆叠 | `@allure.story` → `@pytest.mark.parametrize` → `@pytest.mark.P0` |
| 方法命名 | `def test_*` | `test_future_limit_open` |
| 参数化风格 | `@pytest.mark.parametrize` | 使用 `gen_pytest_parametrize_data` 还是直接列表 |
| 断言风格 | `assert` 语句 | 是否包含详细失败信息、步骤编号 |
| 注释语言 | docstring 和行注释 | 中文 vs 英文 |
| 日志格式 | `logger.info` | 格式和时机 |

### 规范依赖

**基础规范**：
- **《测试开发基础规范》**（`test-development-foundation` skill）- Python开发和pytest框架基础规范
- **《测试用例设计规范》**（`test-case-design` skill）- 用例设计方法
- **《测试对象分析规范》**（`test-object-analysis` skill）- 通用的业务工作流和业务限制分析方法

**检查规范**：
- **《Bug识别与管理规范》**（`bug-identification-management` skill）- Bug识别和管理流程 ⚠️ **强制执行**
- **《测试脚本调试与自愈规范》**（`test-script-debugging-healing` skill）- 测试脚本调试和自动修复

**报告规范**：
- **《测试报告生成规范》**（`test-report-generation` skill）- 测试报告生成规范

**业务规范**：
- 项目特定的业务工作流规范应在项目定制部分定义（如AMS业务工作流）

---

## 📝 更新记录

| 版本 | 日期 | 更新内容 |
|-----|------|---------|
| v2.1 | 2026-01-27 | **优化增强**：添加测试脚本生成后自主调试和自愈要求，添加业务限制自主识别和记录要求 |
| v2.0 | 2026-01-27 | **重构整合**：重命名为test-script-generation，合并ai-autonomous-testing-workflow，清理AMS引用 |
| v1.0 | 2026-01-27 | **初始整合**：将测试类型相关skills整合为一个主skill + references结构 |

---

## 测试类型对比

| 维度 | API自动化测试 | 集成测试 | 端到端测试 | 转自动化测试 |
|-----|-------------|---------|-----------|-------------|
| **测试范围** | 单个接口 | 单个业务流程（一个工作流） | 完整业务生命周期（多个工作流） | 从md文档转换为py代码 |
| **工作流数量** | 无工作流 | 1个工作流 | 多个工作流（完整链路） | 支持单接口/集成/端到端 |
| **角色数量** | 通常1个角色 | 通常1-2个角色 | 多个角色 | 根据用例类型确定 |
| **时间跨度** | 瞬时（单次调用） | 短期（单次操作） | 长期（多个周期） | 一次性转换 |
| **数据一致性** | 接口返回数据校验 | 单工作流内数据一致性 | 跨工作流、跨模块数据一致性 | 转换后执行Checker |

---

## 测试类型文件索引

| 测试类型 | 文件 | 说明 |
|---------|------|------|
| **API自动化测试** | [references/api-auto-test.md](references/api-auto-test.md) | API自动化测试规范（单接口测试），基于OpenAPI规范生成测试用例 |
| **集成测试** | [references/integration-test.md](references/integration-test.md) | 集成测试自动化用例规则，覆盖单个业务流程 |
| **端到端测试** | [references/e2e-test.md](references/e2e-test.md) | 端到端测试自动化用例规则，覆盖完整业务生命周期 |
| **转自动化测试** | [references/test-case-to-automation.md](references/test-case-to-automation.md) | 测试用例转自动化测试规范，从md文档转换为py代码 |

---

## 使用建议

### 何时使用哪个测试类型

| 场景 | 使用规范 | 说明 |
|-----|---------|------|
| 测试单个接口 | api-auto-test.md | 如：GET /api/resource/list、POST /api/resource/create |
| 测试单个业务流程 | integration-test.md | 如：业务流程工作流测试 |
| 测试完整业务生命周期 | e2e-test.md | 如：完整业务生命周期测试 |
| 从md文档生成py代码 | test-case-to-automation.md | 将测试用例文档转换为自动化测试代码 |
| AI自主测试工作流程 | ai-autonomous-testing-workflow.md | 从需求分析到测试报告生成的完整自动化流程 |

### 规范继承关系

- **API自动化测试**：继承核心规范 + 基础规范的全部内容，扩展OpenAPI解析、API方法生成等特有内容
- **集成测试**：继承核心规范 + 基础规范的全部内容，扩展集成测试特有内容
- **端到端测试**：继承集成测试规范的全部内容，扩展端到端测试特有内容
- **转自动化测试**：整合所有测试类型规范，定义转换规则

### 代码风格继承（强制）

**生成自动化代码前，必须扫描业务工作区内的原有自动化代码**，确保新生成的代码与既有代码风格保持一致。

#### 发现流程

```python
def discover_business_code_style(project_name: str, workspace: Path) -> CodeStyleGuide:
    """
    自动发现业务工作区的代码风格
    在 Phase 4 代码生成前自动执行
    """
    
    # 1. 定位参考文件（按优先级）
    reference_files = [
        # 最高优先级：项目特定的代码风格参考
        *find_files(workspace / ".cursor/skills", f"*{project_name}*style*.md"),
        
        # 次优先级：生产环境测试脚本
        *find_files(workspace / "test_cases", "test_*_prod.py"),
        
        # 第三优先级：最近修改的测试文件
        *get_recently_modified(workspace / "test_cases", pattern="test_*.py", n=3),
        
        # 最后：任意测试文件
        *find_files(workspace / "test_cases", "test_*.py"),
    ]
    
    # 2. 分析风格特征
    style_guide = CodeStyleGuide()
    for ref_file in reference_files[:2]:  # 取前2个作为参考
        style_guide.ingest(ref_file)
    
    return style_guide
```

#### 提取的风格要素

| 要素 | 提取来源 | 影响 |
|------|----------|------|
| **文件头模板** | 参考文件的头部注释 | 生成的 .py 文件头部格式 |
| **导入分组** | import 语句的顺序和分组 | 新代码的 import 结构 |
| **类命名风格** | `class Test*` 的命名 | 测试类的命名方式 |
| **装饰器顺序** | 方法装饰器的堆叠顺序 | `@allure.story` → `@pytest.mark.parametrize` → `@pytest.mark.P0` 的顺序 |
| **参数化风格** | `@pytest.mark.parametrize` 的参数 | 使用 `gen_pytest_parametrize_data` 还是直接列表 |
| **断言消息** | `assert` 语句的格式 | 是否包含"步骤X失败"前缀 |
| **日志时机** | `logger.info` 的位置 | 用例开始、步骤记录、结果验证 |
| **注释语言** | docstring 和行注释的语言 | 中文 vs 英文 |
| **字符串引号** | 单引号 `' '` vs 双引号 `" "` | 保持一致 |
| **缩进风格** | 4空格 vs TAB | 与项目一致 |

#### 强制应用规则

1. **生成前必须读取参考文件**（至少读取1个）
2. **如果没有找到参考文件，必须提示用户**：
   ```
   ⚠️ 未找到业务工作区内的参考代码
   请确认：
   - test_cases/ 目录下是否存在测试脚本？
   - 是否需要创建示例模板？
   ```
3. **生成的代码必须与参考风格一致**，不得引入新风格
4. **记录使用的参考文件**到 `04_code_generation_log.json`

**规范版本**：v1.1  
**最后更新**：2026-03-30  
**维护者**：测试团队

---

## 附录：代码风格发现示例

### 示例1：CrossX 项目风格发现

```python
# 自动发现流程示例
workspace = "/Users/micro/Documents/ai_work_tree/crossx_auto_test"

# 1. 发现参考文件
reference_files = [
    "test_cases/openapi/test_order_future_prod.py",
    "test_cases/openapi/test_order_spot_prod.py",
]

# 2. 提取风格特征
style_guide = {
    "file_header": {
        "format": "triple_quote_docstring",
        "content": "功能描述\\n\\n覆盖场景"
    },
    "imports": {
        "std_lib": ["json", "time"],
        "third_party": ["allure", "pytest"],
        "project": ["apis.crossx.*"],
        "order": "std -> third -> project"
    },
    "class": {
        "decorator": "@allure.feature",
        "naming": "Test{Module}{Feature}",
        "attributes": ["case_set_name", "case_set_id"]
    },
    "method": {
        "decorators_order": [
            "@allure.story",
            "@pytest.mark.parametrize", 
            "@pytest.mark.P0",
            "@pytest.mark.OL"
        ],
        "docstring_format": "步骤与预期结果（1v1对应）"
    }
}
```

### 示例2：生成日志格式

```json
{
  "phase": "4",
  "step": "code_generation",
  "reference_files": [
    {
      "path": "test_cases/openapi/test_order_future_prod.py",
      "lines_analyzed": 450
    }
  ],
  "style_extracted": {
    "class_decorator": "@allure.feature",
    "assertion_message_language": "zh_CN"
  }
}
```
