import type { ConfirmationSummary } from './write-confirmation.service';

/**
 * 服务端下发的确认卡摘要：**逐字段列出这次真正会写入的值**，而不是靠模型自述。
 *
 * 2026-09-04 prod 事故（work_item.save）的第三道防线：模型把 `description` 当操作说明填时，
 * 确认卡上会明明白白出现「描述：用户已确认，将工作项计划截止时间写入…」，用户一眼就能看出不对
 * 而不是点确认。前端 WriteConfirmCard 按 summary.fields 顺序渲染；limen 也会把它原样带回给模型。
 *
 * 四个建/改合一的写工具（work_item / project / bug / requirement）共用这一份，别各写各的。
 */

/** 字段 → 卡片标签，按展示顺序。 */
export type SummaryLabels = ReadonlyArray<readonly [key: string, label: string]>;

export interface BuildConfirmSummaryOptions {
    /** 长文本字段（描述/背景等）：折叠空白并截断，整段塞进卡片没法读。 */
    longTextKeys?: ReadonlySet<string>;
    /** 前置行，例如 ['工作项', id]、['经办人', '默认当前用户']。 */
    extra?: ReadonlyArray<readonly [label: string, value: string]>;
}

/** 确认卡上长文本的展示长度。 */
export const SUMMARY_TEXT_PREVIEW_LIMIT = 80;

export function previewText(value: string): string {
    const collapsed = value.replace(/\s+/g, ' ').trim();
    return collapsed.length > SUMMARY_TEXT_PREVIEW_LIMIT
        ? `${collapsed.slice(0, SUMMARY_TEXT_PREVIEW_LIMIT)}…`
        : collapsed;
}

/** 值 → 卡片文案。空串/null 是"清空"语义（各工具的 isoDateOrEmpty / optionalStableId 约定）。 */
export function formatSummaryValue(value: unknown, longText = false): string {
    if (value === '' || value === null) return '清空';
    if (typeof value === 'boolean') return value ? '是' : '否';
    if (typeof value === 'number') return String(value);
    if (typeof value === 'string') return longText ? previewText(value) : value;
    if (Array.isArray(value)) {
        if (value.length === 0) return '清空';
        if (value.every((item) => typeof item === 'string')) return value.join('、');
        const changes = formatChangeList(value);
        if (changes !== null) return changes;
        return `${value.length} 项`;
    }
    if (typeof value === 'object') return previewText(JSON.stringify(value));
    return String(value);
}


/**
 * `{operation, name}` 形状的增量变更数组 → 「添加 SP26、移除 待排期」。
 *
 * 这类字段（目前是 requirement 的 tag_changes）是对象数组，会落到通用分支渲染成
 * 「2 项」——而确认卡的原则是**逐字段列出真正会写入的值**，「2 项」等于把用户
 * 正要批准的内容藏起来，也正好藏在"增量"这种最容易搞反方向的字段上。
 *
 * 认不出形状就返回 null，交回通用分支：member_changes 没有 name（它是
 * role_key + user_ids），不会被这里误接管，渲染维持原样。
 */
function formatChangeList(value: readonly unknown[]): string | null {
    const WORD: Record<string, string> = { add: '添加', remove: '移除' };
    const parts: string[] = [];
    for (const item of value) {
        if (!item || typeof item !== 'object') return null;
        const { operation, name } = item as { operation?: unknown; name?: unknown };
        if (typeof operation !== 'string' || typeof name !== 'string' || name === '') return null;
        const word = WORD[operation];
        if (word === undefined) return null;
        parts.push(`${word} ${name}`);
    }
    return parts.length > 0 ? parts.join('、') : null;
}

export function buildConfirmSummary(
    action: string,
    fields: Record<string, unknown>,
    labels: SummaryLabels,
    options: BuildConfirmSummaryOptions = {},
): ConfirmationSummary {
    const longText = options.longTextKeys ?? new Set<string>();
    const listed: Array<{ label: string; value: string }> = (options.extra ?? []).map(([label, value]) => ({ label, value }));
    const seen = new Set<string>();
    for (const [key, label] of labels) {
        if (!(key in fields) || fields[key] === undefined) continue;
        seen.add(key);
        listed.push({ label, value: formatSummaryValue(fields[key], longText.has(key)) });
    }
    // 标签表里没配的字段也要列出来（用原键名）：确认卡的原则是"逐字段列出真正会写入的值"，
    // 不能因为新增字段忘了配标签就把它藏起来——藏起来的那个字段正是用户看不见的风险。
    for (const [key, value] of Object.entries(fields)) {
        if (seen.has(key) || value === undefined) continue;
        listed.push({ label: key, value: formatSummaryValue(value, longText.has(key)) });
    }
    return { action, fields: listed };
}
