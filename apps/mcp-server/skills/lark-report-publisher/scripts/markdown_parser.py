"""
Markdown 到飞书文档块解析器
将 Markdown 文本解析为飞书 Docx API 可接受的块结构列表。

支持的 Markdown 元素:
- 标题 (# ~ ####)
- 文本段落 (含 **粗体**、`行内代码`、[链接](url))
- 表格 (| header | ... |)  — 自动计算列宽
- 无序列表 (- item)
- 有序列表 (1. item)
- 代码块 (```lang ... ```)
- Mermaid 图 (```mermaid ... ```)  — 输出为 _type=mermaid 由 publisher 渲染
- 引用 (> text)
- 高亮块 / Callout (> [!NOTE], > [!WARNING], > [!TIP], > [!IMPORTANT])
- 分割线 (---)
"""

import re
from typing import Optional

BLOCK_TEXT = 2
BLOCK_HEADING1 = 3
BLOCK_HEADING2 = 4
BLOCK_HEADING3 = 5
BLOCK_HEADING4 = 6
BLOCK_HEADING5 = 7
BLOCK_BULLET = 12
BLOCK_ORDERED = 13
BLOCK_CODE = 14
BLOCK_QUOTE = 15
BLOCK_DIVIDER = 22
BLOCK_CALLOUT = 33

BLOCK_FIELD_MAP = {
    BLOCK_TEXT: "text",
    BLOCK_HEADING1: "heading1",
    BLOCK_HEADING2: "heading2",
    BLOCK_HEADING3: "heading3",
    BLOCK_HEADING4: "heading4",
    BLOCK_HEADING5: "heading5",
    BLOCK_BULLET: "bullet",
    BLOCK_ORDERED: "ordered",
    BLOCK_CODE: "code",
    BLOCK_QUOTE: "quote",
}

CALLOUT_STYLES = {
    "NOTE":      {"background_color": 15, "border_color": 15, "emoji_id": "pencil"},
    "TIP":       {"background_color": 4,  "border_color": 4,  "emoji_id": "bulb"},
    "WARNING":   {"background_color": 3,  "border_color": 3,  "emoji_id": "warning"},
    "IMPORTANT": {"background_color": 2,  "border_color": 2,  "emoji_id": "rotating_light"},
    "CAUTION":   {"background_color": 1,  "border_color": 1,  "emoji_id": "no_entry"},
    "SUCCESS":   {"background_color": 4,  "border_color": 4,  "emoji_id": "white_check_mark"},
}


def text_run(content: str, bold: bool = False, inline_code: bool = False,
             link_url: Optional[str] = None,
             background_color: Optional[int] = None,
             text_color: Optional[int] = None) -> dict:
    """构建单个 text_run 元素"""
    style = {}
    if bold:
        style["bold"] = True
    if inline_code:
        style["inline_code"] = True
    if link_url:
        style["link"] = {"url": link_url}
    if background_color is not None:
        style["background_color"] = background_color
    if text_color is not None:
        style["text_color"] = text_color

    result = {"text_run": {"content": content}}
    if style:
        result["text_run"]["text_element_style"] = style
    return result


def parse_inline_styles(raw_text: str) -> list[dict]:
    """
    解析文本中的内联样式，返回 text_run 元素列表。
    支持: **粗体**、`行内代码`、[链接文本](url)、~~删除线~~
    """
    if not raw_text or not raw_text.strip():
        return [text_run(raw_text or "")]

    pattern = r'(\*\*.*?\*\*|`[^`]+`|\[[^\]]+\]\([^)]+\)|~~.*?~~)'
    parts = re.split(pattern, raw_text)

    elements = []
    for part in parts:
        if not part:
            continue
        if part.startswith('**') and part.endswith('**') and len(part) > 4:
            elements.append(text_run(part[2:-2], bold=True))
        elif part.startswith('`') and part.endswith('`') and len(part) > 2:
            elements.append(text_run(part[1:-1], inline_code=True))
        elif part.startswith('~~') and part.endswith('~~') and len(part) > 4:
            elem = text_run(part[2:-2])
            elem["text_run"].setdefault("text_element_style", {})["strikethrough"] = True
            elements.append(elem)
        else:
            link_match = re.match(r'\[([^\]]+)\]\(([^)]+)\)', part)
            if link_match:
                elements.append(text_run(link_match.group(1), link_url=link_match.group(2)))
            else:
                elements.append(text_run(part))

    return elements if elements else [text_run(raw_text)]


def make_block(block_type: int, elements: list[dict]) -> dict:
    """构建标准飞书文档块"""
    field = BLOCK_FIELD_MAP.get(block_type)
    if not field:
        return {"block_type": block_type}
    return {"block_type": block_type, field: {"elements": elements}}


def estimate_text_width(text: str) -> int:
    """
    估算文本的显示宽度（像素）。
    用于表格列宽自适应计算。
    """
    width = 0
    for ch in str(text):
        if '\u4e00' <= ch <= '\u9fff' or '\u3000' <= ch <= '\u303f' or '\uff00' <= ch <= '\uffef':
            width += 14
        elif ch in ('✅', '❌', '⚠️', '📄', '📊', '📎', '🔴', '🟡', '🟢', '⭐'):
            width += 16
        else:
            width += 8
    return max(width, 50)


def calculate_column_widths(headers: list[str], rows: list[list[str]],
                            total_available: int = 660) -> list[int]:
    """
    根据表头和数据内容自适应计算每列宽度。

    策略:
    1. 计算每列的最大内容宽度
    2. 设置最小宽度(50px)和最大宽度(350px)
    3. 按比例缩放，使总宽度适配文档宽度
    """
    col_count = len(headers)
    max_widths = [0] * col_count

    for col in range(col_count):
        max_widths[col] = estimate_text_width(headers[col])
        for row in rows:
            if col < len(row):
                max_widths[col] = max(max_widths[col], estimate_text_width(row[col]))

    max_widths = [max(50, min(w, 350)) for w in max_widths]

    total = sum(max_widths)
    if total > total_available:
        scale = total_available / total
        max_widths = [max(50, int(w * scale)) for w in max_widths]
    elif total < total_available * 0.6:
        scale = (total_available * 0.85) / total
        max_widths = [int(w * scale) for w in max_widths]

    return max_widths


class MarkdownParser:
    """
    Markdown 文本解析器。

    输出列表中每个元素为以下类型之一:
    1. 标准块:  {"block_type": N, "fieldName": {"elements": [...]}}
    2. 表格:    {"_type": "table", "headers": [...], "rows": [...], "column_widths": [...], ...}
    3. Mermaid: {"_type": "mermaid", "code": "graph TD..."}
    4. 高亮块:  {"_type": "callout", "level": "NOTE|WARNING|...", "content_lines": [...]}
    """

    def parse(self, markdown_text: str) -> list[dict]:
        """解析 Markdown 文本为飞书块列表"""
        lines = markdown_text.split('\n')
        blocks = []
        i = 0

        while i < len(lines):
            line = lines[i]
            stripped = line.strip()

            if not stripped:
                i += 1
                continue

            if stripped.startswith('```'):
                block, consumed = self._parse_code_block(lines, i)
                blocks.append(block)
                i += consumed
                continue

            if stripped.startswith('#'):
                block = self._parse_heading(stripped)
                if block:
                    blocks.append(block)
                i += 1
                continue

            if stripped.startswith('|') and stripped.endswith('|') and stripped.count('|') >= 3:
                table, consumed = self._parse_table(lines, i)
                if table:
                    blocks.append(table)
                i += consumed
                continue

            if stripped in ('---', '***', '___'):
                blocks.append({"block_type": BLOCK_DIVIDER, "divider": {}})
                i += 1
                continue

            if stripped.startswith('- [ ] ') or stripped.startswith('- [x] '):
                checked = stripped.startswith('- [x] ')
                content = stripped[6:]
                prefix = "✅ " if checked else "☐ "
                blocks.append(make_block(BLOCK_BULLET, parse_inline_styles(prefix + content)))
                i += 1
                continue

            if stripped.startswith('- ') or stripped.startswith('* '):
                content = stripped[2:]
                blocks.append(make_block(BLOCK_BULLET, parse_inline_styles(content)))
                i += 1
                continue

            ordered_match = re.match(r'^(\d+)\.\s+(.*)', stripped)
            if ordered_match:
                content = ordered_match.group(2)
                blocks.append(make_block(BLOCK_ORDERED, parse_inline_styles(content)))
                i += 1
                continue

            if stripped.startswith('>'):
                callout_block, consumed = self._parse_blockquote_or_callout(lines, i)
                blocks.append(callout_block)
                i += consumed
                continue

            blocks.append(make_block(BLOCK_TEXT, parse_inline_styles(stripped)))
            i += 1

        return blocks

    def _parse_heading(self, line: str) -> Optional[dict]:
        """解析标题行: # text → heading block"""
        m = re.match(r'^(#{1,6})\s+(.*)', line)
        if not m:
            return None
        level = len(m.group(1))
        heading_text = m.group(2).strip()
        block_type = min(BLOCK_HEADING1 + level - 1, BLOCK_HEADING5)
        return make_block(block_type, parse_inline_styles(heading_text))

    def _parse_code_block(self, lines: list[str], start: int) -> tuple[dict, int]:
        """
        解析代码块。
        - ```mermaid → 输出为 {"_type": "mermaid", "code": "..."}
        - 其他语言 → 输出为标准 code block
        """
        first_line = lines[start].strip()
        lang_hint = first_line[3:].strip()

        code_lines = []
        i = start + 1
        while i < len(lines):
            if lines[i].strip() == '```':
                i += 1
                break
            code_lines.append(lines[i])
            i += 1

        code_content = '\n'.join(code_lines)

        if lang_hint.lower() in ('mermaid', 'plantuml'):
            return {
                "_type": lang_hint.lower(),
                "code": code_content,
            }, i - start

        lang_map = {
            "python": 49, "java": 33, "javascript": 34, "js": 34,
            "typescript": 67, "ts": 67, "go": 29, "rust": 56,
            "sql": 61, "bash": 9, "shell": 9, "json": 35,
            "yaml": 74, "xml": 73, "html": 30, "css": 17,
            "markdown": 41, "plain": 1, "": 1,
        }
        language_code = lang_map.get(lang_hint.lower(), 1)

        block = {
            "block_type": BLOCK_CODE,
            "code": {
                "elements": [{"text_run": {"content": code_content}}],
                "style": {"language": language_code}
            }
        }
        return block, i - start

    def _parse_table(self, lines: list[str], start: int) -> tuple[Optional[dict], int]:
        """解析 Markdown 表格，自动计算列宽"""
        table_lines = []
        i = start
        while i < len(lines):
            stripped = lines[i].strip()
            if not stripped.startswith('|'):
                break
            table_lines.append(stripped)
            i += 1

        if len(table_lines) < 2:
            return None, i - start

        def split_row(row_str: str) -> list[str]:
            cells = row_str.strip('|').split('|')
            return [c.strip() for c in cells]

        headers = split_row(table_lines[0])

        data_start = 1
        if data_start < len(table_lines) and re.match(r'^[\s|:\-]+$', table_lines[data_start]):
            data_start = 2

        rows = []
        for j in range(data_start, len(table_lines)):
            row = split_row(table_lines[j])
            while len(row) < len(headers):
                row.append("")
            rows.append(row[:len(headers)])

        column_widths = calculate_column_widths(headers, rows)

        return {
            "_type": "table",
            "headers": headers,
            "rows": rows,
            "col_size": len(headers),
            "row_size": 1 + len(rows),
            "column_widths": column_widths,
        }, i - start

    def _parse_blockquote_or_callout(self, lines: list[str], start: int) -> tuple[dict, int]:
        """
        解析引用块或高亮块（Callout）。

        GitHub/Obsidian 风格高亮块语法:
          > [!NOTE]
          > 内容文本

        普通引用:
          > 引用文本
        """
        first_stripped = lines[start].strip()
        first_content = first_stripped.lstrip('>').strip()

        callout_match = re.match(r'^\[!(NOTE|TIP|WARNING|IMPORTANT|CAUTION|SUCCESS)\]$',
                                 first_content, re.IGNORECASE)

        if callout_match:
            level = callout_match.group(1).upper()
            content_lines = []
            i = start + 1
            while i < len(lines):
                s = lines[i].strip()
                if s.startswith('>'):
                    content_lines.append(s.lstrip('>').strip())
                    i += 1
                else:
                    break
            return {
                "_type": "callout",
                "level": level,
                "content_lines": content_lines,
            }, i - start

        content = first_content
        elements = parse_inline_styles(content)
        for elem in elements:
            if "text_run" in elem:
                style = elem["text_run"].setdefault("text_element_style", {})
                style["background_color"] = 14
        return make_block(BLOCK_TEXT, elements), 1
