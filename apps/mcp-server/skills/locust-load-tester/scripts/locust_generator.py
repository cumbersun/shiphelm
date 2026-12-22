#!/usr/bin/env python3
"""
Locust 压测脚本生成器

根据 API 配置、query 列表和压测场景，自动生成可直接执行的 Locust 压测脚本。
支持流式/非流式 API、多场景权重分配、阶梯压测 (StepLoadShape)、自定义指标采集。
"""

import argparse
import json
import sys
import textwrap
from pathlib import Path
from typing import Any


def load_json_file(path: str) -> dict:
    """加载 JSON 文件"""
    with open(path, "r", encoding="utf-8") as f:
        return json.load(f)


def load_queries(queries_file: str) -> list[dict]:
    """
    从 04_queries.json 提取 query 文本列表。
    兼容多种 JSON 结构：顶层数组、{queries: [...]}, {query_list: [...]}
    """
    data = load_json_file(queries_file)

    if isinstance(data, list):
        raw_list = data
    elif isinstance(data, dict):
        raw_list = data.get("queries") or data.get("query_list") or data.get("data", [])
    else:
        raw_list = []

    queries = []
    for item in raw_list:
        if isinstance(item, str):
            queries.append({"text": item, "category": "default"})
        elif isinstance(item, dict):
            text = item.get("query_text") or item.get("text") or item.get("query", "")
            category = item.get("category") or item.get("scene") or item.get("type", "default")
            if text:
                queries.append({"text": text, "category": category})
    return queries


def detect_stream_mode(body_template: dict) -> bool:
    """检测 API 是否使用流式模式"""
    return body_template.get("stream", False) is True


def detect_query_placeholder(body_template: dict) -> str:
    """
    检测请求体中 query 占位符的路径。
    支持 OpenAI 格式 (messages[].content) 和自定义字段 (query/question/input)。
    """
    body_str = json.dumps(body_template)
    if "{query}" in body_str:
        return "{query}"

    # OpenAI 格式
    messages = body_template.get("messages", [])
    if messages:
        for msg in messages:
            if msg.get("role") == "user":
                return "messages.user.content"

    for key in ("query", "question", "input", "prompt", "content", "text"):
        if key in body_template:
            return key

    return "auto"


def build_query_pool_code(queries: list[dict]) -> str:
    """生成 query 池的 Python 代码片段"""
    if not queries:
        return textwrap.dedent('''\
            QUERY_POOL = [
                {"text": "你好", "category": "default"},
                {"text": "帮我查一下BTC的价格", "category": "default"},
                {"text": "什么是合约交易", "category": "default"},
                {"text": "ETH今天涨了多少", "category": "default"},
                {"text": "推荐一些理财产品", "category": "default"},
            ]
        ''')

    pool_items = []
    for q in queries[:500]:  # 最多 500 条避免脚本过大
        escaped_text = q["text"].replace("\\", "\\\\").replace('"', '\\"')
        escaped_cat = q["category"].replace("\\", "\\\\").replace('"', '\\"')
        pool_items.append(f'    {{"text": "{escaped_text}", "category": "{escaped_cat}"}}')

    pool_str = ",\n".join(pool_items)
    return f"QUERY_POOL = [\n{pool_str},\n]"


def _json_to_python_literal(obj) -> str:
    """将 Python 对象转换为合法的 Python 字面量字符串（而非 JSON）"""
    return repr(obj)


def _indent(code: str, spaces: int = 4) -> str:
    """为代码块添加统一缩进"""
    prefix = " " * spaces
    lines = code.splitlines()
    return "\n".join(prefix + line if line.strip() else line for line in lines)


def build_request_body_code(body_template: dict) -> str:
    """生成请求体构建代码（返回带 4 空格缩进的类方法）"""
    messages = body_template.get("messages", [])
    if messages:
        non_user_messages = [m for m in messages if m.get("role") != "user"]
        template_parts = _json_to_python_literal(non_user_messages)
        extra_fields = {k: v for k, v in body_template.items() if k != "messages"}
        extra_fields_str = _json_to_python_literal(extra_fields)
        raw = (
            f"def _build_body(self, query_text: str) -> dict:\n"
            f"    base_messages = {template_parts}\n"
            f"    base_messages.append({{\"role\": \"user\", \"content\": query_text}})\n"
            f"    body = {extra_fields_str}\n"
            f"    body[\"messages\"] = base_messages\n"
            f"    return body"
        )
        return _indent(raw)

    query_field = None
    for key in ("query", "question", "input", "prompt", "content", "text"):
        if key in body_template:
            query_field = key
            break

    if query_field:
        template_copy = dict(body_template)
        template_copy[query_field] = "__QUERY_PLACEHOLDER__"
        template_str = _json_to_python_literal(template_copy)
        template_str = template_str.replace("'__QUERY_PLACEHOLDER__'", "query_text")
        raw = (
            f"def _build_body(self, query_text: str) -> dict:\n"
            f"    body = {template_str}\n"
            f"    return body"
        )
        return _indent(raw)

    template_str = _json_to_python_literal(body_template)
    raw = (
        f"def _build_body(self, query_text: str) -> dict:\n"
        f"    body = {template_str}\n"
        f"    body[\"query\"] = query_text\n"
        f"    return body"
    )
    return _indent(raw)


def build_step_load_shape_code(scenarios: list[dict]) -> str:
    """生成阶梯压测 LoadTestShape 代码"""
    step_scenarios = [s for s in scenarios if s.get("step_load")]
    if not step_scenarios:
        return ""

    s = step_scenarios[0]
    step_users = s.get("step_users", 20)
    step_duration = _parse_duration(s.get("step_duration", "30s"))
    max_users = s.get("max_users", 200)
    spawn_rate = s.get("spawn_rate", step_users)

    return textwrap.dedent(f'''\


class StepLoadShape(LoadTestShape):
    """
    阶梯压测模型：每 {step_duration} 秒增加 {step_users} 个用户，
    直到达到 {max_users} 个用户，然后保持运行 {step_duration} 秒。
    """

    stages = []

    @classmethod
    def _build_stages(cls):
        if cls.stages:
            return
        current_users = {step_users}
        current_time = 0
        while current_users <= {max_users}:
            current_time += {step_duration}
            cls.stages.append({{
                "duration": current_time,
                "users": current_users,
                "spawn_rate": {spawn_rate},
            }})
            current_users += {step_users}
        # 峰值保持阶段
        current_time += {step_duration}
        cls.stages.append({{
            "duration": current_time,
            "users": {max_users},
            "spawn_rate": {spawn_rate},
        }})

    def tick(self):
        self._build_stages()
        run_time = self.get_run_time()
        for stage in self.stages:
            if run_time < stage["duration"]:
                return (stage["users"], stage["spawn_rate"])
        return None
    ''')


def _parse_duration(duration_str: str) -> int:
    """解析时间字符串为秒数 (如 '60s', '2m', '1h')"""
    duration_str = str(duration_str).strip().lower()
    if duration_str.endswith("s"):
        return int(duration_str[:-1])
    if duration_str.endswith("m"):
        return int(duration_str[:-1]) * 60
    if duration_str.endswith("h"):
        return int(duration_str[:-1]) * 3600
    return int(duration_str)


def generate_locust_script(
    api_config: dict,
    queries: list[dict],
    scenarios: list[dict],
) -> str:
    """生成完整的 Locust 压测脚本"""

    base_url = api_config.get("base_url", "http://localhost:8080")
    method = api_config.get("method", "POST").upper()
    headers = api_config.get("headers", {})
    body_template = api_config.get("body_template", {})
    is_stream = detect_stream_mode(body_template)

    has_step_load = any(s.get("step_load") for s in scenarios)

    # 提取 URL path（Locust host 只包含 scheme + netloc）
    from urllib.parse import urlparse
    parsed = urlparse(base_url)
    host = f"{parsed.scheme}://{parsed.netloc}"
    path = parsed.path or "/"

    headers_str = json.dumps(headers, ensure_ascii=False, indent=4)
    query_pool_code = build_query_pool_code(queries)
    request_body_code = build_request_body_code(body_template)
    step_load_code = build_step_load_shape_code(scenarios) if has_step_load else ""

    # 构建场景权重（从 query_distribution 推导 task 权重）
    category_weights = {}
    for s in scenarios:
        dist = s.get("query_distribution", {})
        for cat, weight in dist.items():
            category_weights[cat] = max(category_weights.get(cat, 0), weight)

    if not category_weights:
        category_weights = {"default": 1.0}

    stream_imports = ""
    stream_read_code = ""
    if is_stream:
        stream_imports = "import time as _time"
        stream_read_code = _indent(
            'def _read_stream_response(self, response) -> tuple:\n'
            '    first_chunk_time = None\n'
            '    chunks = []\n'
            '    start = _time.time()\n'
            '    for chunk in response.iter_lines():\n'
            '        if chunk:\n'
            '            if first_chunk_time is None:\n'
            '                first_chunk_time = _time.time()\n'
            '            chunks.append(chunk.decode("utf-8", errors="replace"))\n'
            '    end = _time.time()\n'
            '    ttft = (first_chunk_time - start) * 1000 if first_chunk_time else 0\n'
            '    return ttft, "\\n".join(chunks), (end - start) * 1000'
        )

    load_shape_import = ""
    if has_step_load:
        load_shape_import = "from locust import LoadTestShape"

    script = textwrap.dedent(f'''\
#!/usr/bin/env python3
"""
自动生成的 Locust 压测脚本
目标 API: {base_url}
请求方式: {method}
流式模式: {is_stream}

此脚本由 locust_generator.py 自动生成，可直接通过 locust 命令执行。
"""

import json
import random
import time
import logging

from locust import HttpUser, task, between, events
{load_shape_import}
{stream_imports}

logger = logging.getLogger(__name__)

# ──────────────────── 配置区 ────────────────────

HOST = "{host}"
API_PATH = "{path}"
REQUEST_METHOD = "{method}"
IS_STREAM = {is_stream}

HEADERS = {headers_str}

# ──────────────────── Query 池 ────────────────────

{query_pool_code}

# ──────────────────── 自定义指标 ────────────────────

request_metrics = []


@events.request.add_listener
def on_request(request_type, name, response_time, response_length, exception, **kwargs):
    """收集每次请求的指标数据"""
    request_metrics.append({{
        "request_type": request_type,
        "name": name,
        "response_time": response_time,
        "response_length": response_length,
        "exception": str(exception) if exception else None,
        "timestamp": time.time(),
    }})


@events.quitting.add_listener
def on_quitting(environment, **kwargs):
    """压测结束时导出自定义指标"""
    if request_metrics:
        try:
            metrics_file = "custom_metrics.json"
            with open(metrics_file, "w", encoding="utf-8") as f:
                json.dump(request_metrics, f, ensure_ascii=False, indent=2)
            logger.info(f"自定义指标已保存: {{metrics_file}} ({{len(request_metrics)}} 条记录)")
        except Exception as e:
            logger.warning(f"保存自定义指标失败: {{e}}")


# ──────────────────── 压测用户行为 ────────────────────

class AIAgentUser(HttpUser):
    """AI Agent 接口压测用户"""

    host = HOST
    wait_time = between(0.5, 2.0)

    def on_start(self):
        """用户启动时的初始化"""
        self.request_count = 0
        self.error_count = 0

{request_body_code}

{stream_read_code}

    @task
    def send_query(self):
        """发送 query 请求到 AI Agent"""
        query_item = random.choice(QUERY_POOL)
        query_text = query_item["text"]
        category = query_item["category"]

        body = self._build_body(query_text)

        request_name = f"[{{category}}] {{API_PATH}}"

        try:
            if REQUEST_METHOD == "POST":
                with self.client.post(
                    API_PATH,
                    json=body,
                    headers=HEADERS,
                    name=request_name,
                    catch_response=True,
                    stream=IS_STREAM,
                ) as response:
                    self._handle_response(response, query_text, category)
            elif REQUEST_METHOD == "GET":
                with self.client.get(
                    API_PATH,
                    params=body,
                    headers=HEADERS,
                    name=request_name,
                    catch_response=True,
                ) as response:
                    self._handle_response(response, query_text, category)
            else:
                with self.client.request(
                    REQUEST_METHOD,
                    API_PATH,
                    json=body,
                    headers=HEADERS,
                    name=request_name,
                    catch_response=True,
                ) as response:
                    self._handle_response(response, query_text, category)

            self.request_count += 1

        except Exception as e:
            self.error_count += 1
            logger.error(f"请求异常: {{e}}")

    def _handle_response(self, response, query_text: str, category: str):
        """处理响应，验证状态码和内容"""
        if response.status_code >= 400:
            response.failure(f"HTTP {{response.status_code}}")
            return

        if IS_STREAM:
            ttft, content, total_time = self._read_stream_response(response)
            if not content:
                response.failure("流式响应为空")
                return
            events.request.fire(
                request_type="STREAM_TTFT",
                name=f"[{{category}}] TTFT",
                response_time=ttft,
                response_length=0,
                exception=None,
            )
            response.success()
        else:
            try:
                resp_data = response.json()
                if not resp_data:
                    response.failure("响应体为空 JSON")
                    return
                response.success()
            except json.JSONDecodeError:
                if response.text:
                    response.success()
                else:
                    response.failure("响应体为空")

{step_load_code}
''')

    return script


def parse_args() -> argparse.Namespace:
    """解析命令行参数"""
    parser = argparse.ArgumentParser(description="Locust 压测脚本生成器")
    parser.add_argument(
        "--api-config",
        required=True,
        help="API 配置 JSON 字符串或文件路径",
    )
    parser.add_argument(
        "--queries-file",
        default=None,
        help="query 列表文件路径 (04_queries.json)",
    )
    parser.add_argument(
        "--scenarios",
        default=None,
        help="压测场景 JSON 字符串或文件路径",
    )
    parser.add_argument(
        "--output",
        required=True,
        help="输出的 Locust 脚本文件路径",
    )
    return parser.parse_args()


def load_json_arg(value: str) -> Any:
    """解析 JSON 参数（支持文件路径或直接 JSON 字符串）"""
    if Path(value).exists():
        return load_json_file(value)
    return json.loads(value)


def main():
    args = parse_args()

    api_config = load_json_arg(args.api_config)

    queries = []
    if args.queries_file and Path(args.queries_file).exists():
        queries = load_queries(args.queries_file)

    scenarios = [{"name": "normal_load", "users": 50, "spawn_rate": 10, "run_time": "60s"}]
    if args.scenarios:
        scenarios = load_json_arg(args.scenarios)
        if isinstance(scenarios, dict):
            scenarios = [scenarios]

    script_content = generate_locust_script(api_config, queries, scenarios)

    output_path = Path(args.output)
    output_path.parent.mkdir(parents=True, exist_ok=True)
    output_path.write_text(script_content, encoding="utf-8")

    print(f"Locust 脚本已生成: {output_path}")
    print(f"  - Query 池大小: {len(queries)} 条")
    print(f"  - 场景数量: {len(scenarios)}")
    print(f"  - 流式模式: {detect_stream_mode(api_config.get('body_template', {}))}")


if __name__ == "__main__":
    main()
