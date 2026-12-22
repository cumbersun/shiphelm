import type { CaseImportSource } from '@/api/testCase';

/**
 * 导入向导的来源识别（纯函数）：只有「单行、没有空白」的输入才可能是链接或编号——
 * meegle / larksuite 的 detail 链接 → MEEGLE，纯数字（≥6 位）set_id → MEEGLE，
 * /api/v1/case-mindmap/ 或 one.gateio.tech 链接 → QCINFRA；多行正文一律 MARKDOWN。
 * 以前只按关键词判，整篇提到 meegle、detail 的 Markdown 会被当成 Meegle 链接塞进 source_ref，后端直接 500。
 */
export function detectImportSource(content: string): CaseImportSource {
    const trimmed = content.trim();
    if (!trimmed || /\s/.test(trimmed)) return 'MARKDOWN';
    const text = trimmed.toLowerCase();
    if (/^\d{6,}$/.test(text)) return 'MEEGLE';
    if ((text.includes('meegle') || text.includes('larksuite')) && text.includes('detail')) return 'MEEGLE';
    if (text.includes('/api/v1/case-mindmap/') || text.includes('one.gateio.tech')) return 'QCINFRA';
    return 'MARKDOWN';
}
