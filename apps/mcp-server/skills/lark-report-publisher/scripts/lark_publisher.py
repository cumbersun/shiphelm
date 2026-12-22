"""
飞书文档自动发布脚本：Markdown 报告发布 + Excel 上传 + Lark 通知
支持测试方案（--doc-type plan）和测试报告（--doc-type report）两种模式
"""

import json
import sys
import time
import base64
import logging
import argparse
from pathlib import Path
from typing import Optional

import requests

sys.path.insert(0, str(Path(__file__).resolve().parent))
from markdown_parser import (
    MarkdownParser, parse_inline_styles, text_run, make_block,
    BLOCK_TEXT, BLOCK_CALLOUT, CALLOUT_STYLES, calculate_column_widths
)

logging.basicConfig(level=logging.INFO, format="%(asctime)s [%(levelname)s] %(message)s")
logger = logging.getLogger(__name__)

API_BASE = "https://open.feishu.cn/open-apis"
REQUEST_INTERVAL = 0.3
MAX_TABLE_ROWS = 9


class FeishuClient:
    """飞书 Open API 客户端，封装文档和文件操作"""

    def __init__(self, app_id: str, app_secret: str):
        self.app_id = app_id
        self.app_secret = app_secret
        self._token: Optional[str] = None

    @property
    def token(self) -> str:
        if not self._token:
            self._token = self._get_tenant_token()
        return self._token

    def _get_tenant_token(self) -> str:
        resp = requests.post(
            f"{API_BASE}/auth/v3/tenant_access_token/internal/",
            json={"app_id": self.app_id, "app_secret": self.app_secret},
            timeout=15
        )
        resp.raise_for_status()
        data = resp.json()
        if data.get("code") != 0:
            raise RuntimeError(f"获取 token 失败: {data.get('msg')}")
        return data["tenant_access_token"]

    def _headers(self) -> dict:
        return {
            "Authorization": f"Bearer {self.token}",
            "Content-Type": "application/json; charset=utf-8"
        }

    def _api_call(self, method: str, path: str, **kwargs) -> dict:
        """统一 API 调用，自动添加认证头和限流"""
        time.sleep(REQUEST_INTERVAL)
        url = f"{API_BASE}{path}"
        kwargs.setdefault("headers", self._headers())
        kwargs.setdefault("timeout", 30)

        resp = getattr(requests, method)(url, **kwargs)

        try:
            result = resp.json()
        except Exception:
            result = {"code": resp.status_code, "msg": resp.text[:500]}

        if resp.status_code >= 400:
            logger.error(f"HTTP {resp.status_code} [{path}]: {json.dumps(result, ensure_ascii=False)[:300]}")
            return result

        if result.get("code") != 0:
            logger.error(f"API 错误 [{path}]: code={result.get('code')}, msg={result.get('msg')}")
        return result

    # ── 文档操作 ─────────────────────────────────────────────

    def create_document(self, title: str, folder_token: str = "") -> tuple[str, str]:
        """创建飞书文档，并自动设置为组织内可编辑"""
        body = {"title": title}
        if folder_token:
            body["folder_token"] = folder_token

        result = self._api_call("post", "/docx/v1/documents", json=body)
        doc = result.get("data", {}).get("document", {})
        doc_id = doc.get("document_id", "")
        logger.info(f"文档创建成功: {title} (id={doc_id})")

        if doc_id:
            self._set_editable(doc_id, "docx")

        return doc_id, str(doc.get("revision_id", "1"))

    def _set_editable(self, token: str, doc_type: str = "docx"):
        """将文档/文件设置为组织内获得链接可编辑"""
        result = self._api_call(
            "patch",
            f"/drive/v1/permissions/{token}/public",
            params={"type": doc_type},
            json={
                "external_access_entity": "open",
                "security_entity": "anyone_can_view",
                "comment_entity": "anyone_can_edit",
                "share_entity": "anyone",
                "link_share_entity": "tenant_editable",
            }
        )
        if result.get("code") == 0:
            logger.info(f"权限设置成功: {token} → 组织内可编辑")
        else:
            logger.warning(f"权限设置失败 ({token}): {result.get('msg', '')}")

    def append_blocks(self, doc_id: str, parent_id: str,
                      blocks: list[dict]) -> list[dict]:
        """批量追加文档块到末尾（每次最多 50 个），失败时逐个重试"""
        created = []
        for batch_start in range(0, len(blocks), 50):
            batch = blocks[batch_start:batch_start + 50]
            result = self._api_call(
                "post",
                f"/docx/v1/documents/{doc_id}/blocks/{parent_id}/children",
                json={"children": batch, "index": -1}
            )
            children = result.get("data", {}).get("children", [])
            if children:
                created.extend(children)
                logger.info(f"成功写入 {len(children)} 个块")
            elif len(batch) > 1:
                logger.warning(f"批量写入 {len(batch)} 个块失败，逐个重试")
                for single_block in batch:
                    single_result = self._api_call(
                        "post",
                        f"/docx/v1/documents/{doc_id}/blocks/{parent_id}/children",
                        json={"children": [single_block], "index": -1}
                    )
                    single_children = single_result.get("data", {}).get("children", [])
                    created.extend(single_children)
        return created

    def append_table_and_fill(self, doc_id: str, parent_id: str,
                              table_data: dict) -> int:
        """
        创建表格并填充内容，列宽自适应文字长度。
        大表格自动拆分（每表最多 MAX_TABLE_ROWS 行）。
        """
        headers = table_data["headers"]
        all_data_rows = table_data["rows"]
        col_size = table_data["col_size"]
        column_widths = table_data.get("column_widths")
        max_data_rows = MAX_TABLE_ROWS - 1

        if not column_widths:
            column_widths = calculate_column_widths(headers, all_data_rows)

        chunks = []
        for start in range(0, max(len(all_data_rows), 1), max_data_rows):
            chunk_rows = all_data_rows[start:start + max_data_rows]
            chunks.append(chunk_rows)

        if not chunks:
            chunks = [[]]

        tables_created = 0
        for chunk_idx, data_rows in enumerate(chunks):
            row_size = 1 + len(data_rows)

            if chunk_idx > 0:
                hint = make_block(BLOCK_TEXT, [
                    text_run(f"（续表 {chunk_idx + 1}/{len(chunks)}）", bold=True)
                ])
                self.append_blocks(doc_id, parent_id, [hint])

            table_block = {
                "block_type": 31,
                "table": {
                    "property": {
                        "row_size": row_size,
                        "column_size": col_size,
                        "column_width": column_widths,
                    }
                }
            }
            result = self._api_call(
                "post",
                f"/docx/v1/documents/{doc_id}/blocks/{parent_id}/children",
                json={"children": [table_block], "index": -1}
            )

            children = result.get("data", {}).get("children", [])
            if not children:
                logger.warning(f"表格创建含 column_width 失败，尝试不带 column_width")
                table_block["table"]["property"].pop("column_width", None)
                result = self._api_call(
                    "post",
                    f"/docx/v1/documents/{doc_id}/blocks/{parent_id}/children",
                    json={"children": [table_block], "index": -1}
                )
                children = result.get("data", {}).get("children", [])

            if not children:
                logger.error(f"表格创建失败 (chunk {chunk_idx + 1}/{len(chunks)})，跳过")
                continue

            cell_ids = children[0].get("table", {}).get("cells", [])
            if not cell_ids:
                logger.error("表格创建成功但无法获取单元格 ID")
                continue

            all_rows = [headers] + data_rows
            for row_idx, row_data in enumerate(all_rows):
                for col_idx, cell_text in enumerate(row_data):
                    cell_index = row_idx * col_size + col_idx
                    if cell_index >= len(cell_ids):
                        break
                    self._write_cell(doc_id, cell_ids[cell_index],
                                     cell_text, bold=(row_idx == 0))

            tables_created += 1
            logger.info(f"表格 {chunk_idx + 1}/{len(chunks)} 写入完成 ({len(data_rows)} 行数据)")

        return tables_created

    def _write_cell(self, doc_id: str, cell_id: str, content: str,
                    bold: bool = False):
        """向表格单元格写入内容"""
        if not content.strip():
            return

        if bold:
            elements = []
            for elem in parse_inline_styles(content):
                if "text_run" in elem:
                    style = elem["text_run"].setdefault("text_element_style", {})
                    style["bold"] = True
                elements.append(elem)
        else:
            elements = parse_inline_styles(content)

        text_block = make_block(BLOCK_TEXT, elements)

        self._api_call(
            "post",
            f"/docx/v1/documents/{doc_id}/blocks/{cell_id}/children",
            json={"children": [text_block], "index": 0}
        )

    # ── 图片操作 ─────────────────────────────────────────────

    def upload_docx_image(self, doc_id: str, image_data: bytes,
                          filename: str = "diagram.png") -> Optional[str]:
        """上传图片到飞书文档（用于文档内嵌图片）"""
        time.sleep(REQUEST_INTERVAL)
        resp = requests.post(
            f"{API_BASE}/drive/v1/medias/upload_all",
            headers={"Authorization": f"Bearer {self.token}"},
            files={"file": (filename, image_data, "image/png")},
            data={
                "file_name": filename,
                "parent_type": "docx_image",
                "parent_node": doc_id,
                "size": str(len(image_data)),
            },
            timeout=30
        )
        result = resp.json()
        if result.get("code") == 0:
            file_token = result.get("data", {}).get("file_token", "")
            logger.info(f"图片上传成功: {filename} (token={file_token})")
            return file_token
        logger.error(f"图片上传失败: {result.get('msg', result)}")
        return None

    def create_image_block(self, doc_id: str, parent_id: str,
                           image_token: str, width: int = 600,
                           height: int = 400) -> bool:
        """在文档中创建图片块"""
        image_block = {
            "block_type": 27,
            "image": {
                "token": image_token,
                "width": width,
                "height": height,
            }
        }
        result = self._api_call(
            "post",
            f"/docx/v1/documents/{doc_id}/blocks/{parent_id}/children",
            json={"children": [image_block], "index": -1}
        )
        return bool(result.get("data", {}).get("children"))

    # ── 高亮块操作 ───────────────────────────────────────────

    def create_callout_block(self, doc_id: str, parent_id: str,
                             level: str, content_lines: list[str]) -> bool:
        """创建高亮块（Callout），内部可包含文本块"""
        style = CALLOUT_STYLES.get(level, CALLOUT_STYLES["NOTE"])

        callout_block = {
            "block_type": BLOCK_CALLOUT,
            "callout": {
                "background_color": style["background_color"],
                "border_color": style["border_color"],
                "emoji_id": style["emoji_id"],
            }
        }

        result = self._api_call(
            "post",
            f"/docx/v1/documents/{doc_id}/blocks/{parent_id}/children",
            json={"children": [callout_block], "index": -1}
        )

        children = result.get("data", {}).get("children", [])
        if not children:
            logger.warning(f"高亮块创建失败 (level={level})，降级为普通文本")
            fallback_prefix = {"NOTE": "📝", "WARNING": "⚠️", "TIP": "💡",
                               "IMPORTANT": "🚨", "CAUTION": "🚫", "SUCCESS": "✅"}
            prefix = fallback_prefix.get(level, "📝")
            fallback_blocks = []
            for line in content_lines:
                fallback_blocks.append(make_block(BLOCK_TEXT,
                                                  parse_inline_styles(f"{prefix} {line}")))
            self.append_blocks(doc_id, parent_id, fallback_blocks)
            return False

        callout_id = children[0].get("block_id", "")
        if callout_id and content_lines:
            inner_blocks = []
            for line in content_lines:
                if line.strip():
                    inner_blocks.append(make_block(BLOCK_TEXT, parse_inline_styles(line)))
            if inner_blocks:
                self.append_blocks(doc_id, callout_id, inner_blocks)

        logger.info(f"高亮块写入完成: {level} ({len(content_lines)} 行)")
        return True

    # ── 文件上传 ─────────────────────────────────────────────

    def upload_file(self, file_path: str, parent_token: str = "") -> Optional[str]:
        """上传文件到飞书 Drive，返回 file_token"""
        path = Path(file_path)
        if not path.exists():
            logger.error(f"文件不存在: {file_path}")
            return None

        time.sleep(REQUEST_INTERVAL)
        with open(path, "rb") as f:
            resp = requests.post(
                f"{API_BASE}/drive/v1/medias/upload_all",
                headers={"Authorization": f"Bearer {self.token}"},
                files={"file": (path.name, f, "application/octet-stream")},
                data={
                    "file_name": path.name,
                    "parent_type": "explorer",
                    "parent_node": parent_token or "",
                    "size": str(path.stat().st_size),
                },
                timeout=60
            )

        result = resp.json()
        if result.get("code") == 0:
            file_token = result.get("data", {}).get("file_token", "")
            logger.info(f"文件上传成功: {path.name} (token={file_token})")
            if file_token:
                self._set_editable(file_token, "file")
            return file_token

        logger.error(f"文件上传失败: {result.get('msg', result)}")
        return None

    def upload_excel(self, file_path: str, folder_token: str = "",
                     domain: str = "") -> dict:
        """
        上传 Excel 到飞书 Drive 并返回可访问 URL。

        流程:
        1. 上传文件到飞书 Drive
        2. 设置组织内可编辑权限
        3. 通过 batch_query 获取文件的实际飞书 URL
        4. 如 API 获取失败，根据 domain 拼接 fallback URL

        Returns:
            {"file_token": "xxx", "url": "https://...", "name": "xxx.xlsx"}
        """
        path = Path(file_path)
        if not path.exists():
            logger.error(f"Excel 文件不存在: {file_path}")
            return {"file_token": None, "url": None, "name": None}

        file_token = self.upload_file(file_path, folder_token)
        if not file_token:
            return {"file_token": None, "url": None, "name": path.name}

        file_url = self._get_file_url(file_token, domain)

        logger.info(f"Excel 上传完成: {path.name}")
        logger.info(f"  file_token: {file_token}")
        logger.info(f"  url: {file_url}")

        return {
            "file_token": file_token,
            "url": file_url,
            "name": path.name,
        }

    def _get_file_url(self, file_token: str, domain: str = "") -> str:
        """
        通过飞书 API 获取文件的实际可访问 URL。
        使用 POST /drive/v1/metas/batch_query 接口。
        如果 API 查询失败，根据 domain 拼接 fallback URL。
        """
        result = self._api_call(
            "post",
            "/drive/v1/metas/batch_query",
            json={
                "request_docs": [
                    {"doc_token": file_token, "doc_type": "file"}
                ],
                "with_url": True,
            }
        )

        metas = result.get("data", {}).get("metas", [])
        if metas:
            url = metas[0].get("url", "")
            if url:
                logger.info(f"文件 URL 查询成功: {url}")
                return url

        failed_list = result.get("data", {}).get("failed_list", [])
        if failed_list:
            logger.warning(f"文件 meta 查询失败: {failed_list}")

        return self._build_file_url_fallback(file_token, domain)

    @staticmethod
    def _build_file_url_fallback(file_token: str, domain: str = "") -> str:
        """根据 domain 拼接文件 URL（batch_query 失败时的兜底方案）"""
        if domain:
            return f"https://{domain}/file/{file_token}"
        return f"https://open.feishu.cn/file/{file_token}"

    @staticmethod
    def build_doc_url(doc_id: str, domain: str = "") -> str:
        if not domain:
            return f"https://open.feishu.cn/docx/{doc_id}"
        return f"https://{domain}/docx/{doc_id}"


# ── Mermaid 渲染 ──────────────────────────────────────────────

def render_mermaid_to_png(mermaid_code: str) -> Optional[bytes]:
    """通过 mermaid.ink 将 Mermaid 代码渲染为 PNG 图片"""
    try:
        encoded = base64.urlsafe_b64encode(mermaid_code.encode('utf-8')).decode('ascii')
        url = f"https://mermaid.ink/img/{encoded}?type=png&bgColor=white"
        resp = requests.get(url, timeout=30)
        if resp.status_code == 200 and resp.headers.get('content-type', '').startswith('image'):
            logger.info(f"Mermaid 渲染成功: {len(resp.content)} bytes")
            return resp.content
        logger.warning(f"Mermaid 渲染失败: HTTP {resp.status_code}")
    except Exception as e:
        logger.warning(f"Mermaid 渲染异常: {e}")
    return None


# ── 配置加载 ──────────────────────────────────────────────────

import sys as _sys
_sys.path.insert(0, str(Path(__file__).resolve().parents[2] / "config"))
from config_loader import load_config  # noqa: E402


# ── 发布函数 ──────────────────────────────────────────────────

def publish_report(client: FeishuClient, report_path: str, project_name: str,
                   folder_token: str = "", domain: str = "") -> Optional[str]:
    """发布测试报告到飞书文档，支持表格自适应列宽、Mermaid 图、高亮块"""
    report_file = Path(report_path)
    if not report_file.exists():
        logger.error(f"测试报告不存在: {report_path}")
        return None

    md_content = report_file.read_text(encoding="utf-8")
    parser = MarkdownParser()
    parsed_blocks = parser.parse(md_content)
    logger.info(f"Markdown 解析完成: {len(parsed_blocks)} 个块")

    title = f"{project_name} - 测试报告"
    doc_id, _ = client.create_document(title, folder_token)
    if not doc_id:
        return None

    batch = []
    total_written = 0

    for block in parsed_blocks:
        block_type = block.get("_type")

        if block_type == "table":
            if batch:
                client.append_blocks(doc_id, doc_id, batch)
                total_written += len(batch)
                batch = []
            n = client.append_table_and_fill(doc_id, doc_id, block)
            total_written += n

        elif block_type in ("mermaid", "plantuml"):
            if batch:
                client.append_blocks(doc_id, doc_id, batch)
                total_written += len(batch)
                batch = []
            _publish_diagram_block(client, doc_id, block)
            total_written += 1

        elif block_type == "callout":
            if batch:
                client.append_blocks(doc_id, doc_id, batch)
                total_written += len(batch)
                batch = []
            client.create_callout_block(
                doc_id, doc_id,
                block["level"], block["content_lines"]
            )
            total_written += 1

        else:
            batch.append(block)
            if len(batch) >= 50:
                client.append_blocks(doc_id, doc_id, batch)
                total_written += len(batch)
                batch = []

    if batch:
        client.append_blocks(doc_id, doc_id, batch)
        total_written += len(batch)

    doc_url = client.build_doc_url(doc_id, domain)
    logger.info(f"测试报告发布完成: 共写入 {total_written} 个块")
    logger.info(f"文档 URL: {doc_url}")
    return doc_url


def _publish_diagram_block(client: FeishuClient, doc_id: str, block: dict):
    """发布 Mermaid/PlantUML 图到文档。渲染失败时降级为代码块。"""
    code = block["code"]
    diagram_type = block["_type"]

    image_data = render_mermaid_to_png(code) if diagram_type == "mermaid" else None

    if image_data:
        image_token = client.upload_docx_image(doc_id, image_data,
                                               f"{diagram_type}_diagram.png")
        if image_token:
            client.create_image_block(doc_id, doc_id, image_token,
                                      width=660, height=400)
            logger.info(f"{diagram_type} 图已渲染为图片嵌入文档")
            return

    logger.info(f"{diagram_type} 图渲染失败，降级为代码块")
    fallback_block = {
        "block_type": 14,
        "code": {
            "elements": [{"text_run": {"content": code}}],
            "style": {"language": 1}
        }
    }
    client.append_blocks(doc_id, doc_id, [fallback_block])


# ── CLI 入口 ──────────────────────────────────────────────────

from publish_utils import (
    auto_detect_excel, load_test_results, send_publish_notification
)


def main():
    parser = argparse.ArgumentParser(description="飞书文档自动发布工具")
    parser.add_argument("--report", default="", help="测试报告 Markdown 文件路径")
    parser.add_argument("--excel", default="",
                        help="Excel 测试结果文件路径（不传则自动检测同目录 07_test_results.xlsx）")
    parser.add_argument("--project", default="AI测试", help="项目名称")
    parser.add_argument("--folder-token", default="", help="飞书目标文件夹 token")
    parser.add_argument("--domain", default="", help="飞书/Lark 域名")
    parser.add_argument("--title", default="", help="自定义文档标题")
    parser.add_argument("--doc-type", choices=["plan", "report"], default="report",
                        help="文档类型：plan=测试方案，report=测试报告")
    parser.add_argument("--plan-url", default="",
                        help="测试方案飞书文档链接（report 模式时在通知中关联显示）")
    parser.add_argument("--notify", action="store_true", default=True,
                        help="发布后自动发送 Lark 通知（默认开启）")
    parser.add_argument("--no-notify", action="store_true",
                        help="禁用发布后的 Lark 通知")
    parser.add_argument("--notify-phase", default="",
                        help="通知中显示的阶段名称（不传则根据 doc-type 自动设置）")
    args = parser.parse_args()

    config = load_config()
    feishu_cfg = config.get("feishu_mcp", {})
    publish_cfg = config.get("lark_publish", {})

    app_id = feishu_cfg.get("feishu_app_id", "")
    app_secret = feishu_cfg.get("feishu_app_secret", "")
    if not app_id or not app_secret:
        logger.error("飞书凭证未配置，请在 mcp-config.json 中填写 feishu_app_id 和 feishu_app_secret")
        sys.exit(1)

    folder_token = args.folder_token or publish_cfg.get("folder_token", "")
    domain = args.domain or publish_cfg.get("lark_domain", "")

    excel_path = args.excel
    if not excel_path and args.report and args.doc_type == "report":
        excel_path = auto_detect_excel(args.report)

    test_results = None
    if args.report and args.doc_type == "report":
        test_results = load_test_results(args.report)

    client = FeishuClient(app_id, app_secret)
    output = {"report_url": None, "excel_url": None, "excel_token": None}

    if args.report:
        doc_title = args.title or args.project
        report_url = publish_report(client, args.report, doc_title,
                                    folder_token, domain)
        output["report_url"] = report_url

    if excel_path:
        excel_result = client.upload_excel(excel_path, folder_token, domain)
        output["excel_url"] = excel_result["url"]
        output["excel_token"] = excel_result["file_token"]
        if not excel_result["file_token"]:
            logger.error(f"Excel 上传失败: {excel_path}")

    doc_type_label = "测试方案" if args.doc_type == "plan" else "测试报告"
    print("\n" + "=" * 60)
    print(f"飞书{doc_type_label}发布结果")
    print("=" * 60)
    if output["report_url"]:
        print(f"📋 {doc_type_label}:   {output['report_url']}")
    if output["excel_url"]:
        print(f"📊 测试数据:     {output['excel_url']}")
    elif output.get("excel_token"):
        print(f"📊 测试数据:     已上传 (token: {output['excel_token']})")
    elif excel_path:
        print(f"⚠️ Excel 上传失败: {excel_path}")
    print("=" * 60)

    result_json = json.dumps(output, ensure_ascii=False, indent=2)
    print(f"\n{result_json}")

    should_notify = args.notify and not args.no_notify
    if should_notify:
        notify_phase = args.notify_phase
        if not notify_phase:
            notify_phase = "测试方案审阅" if args.doc_type == "plan" else "测试报告发布"
        send_publish_notification(
            config, args.project,
            output["report_url"], output["excel_url"],
            doc_type=args.doc_type,
            notify_phase=notify_phase,
            test_results=test_results,
            plan_url=args.plan_url,
        )


if __name__ == "__main__":
    main()
