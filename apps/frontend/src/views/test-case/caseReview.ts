import type { CaseGraphCase, CaseReviewPassRule, CaseReviewScopeItem } from '@/api/testCase';

/**
 * 评审收尾裁决的纯函数层：按规则给出每条范围条目的默认裁决。
 * - DRAFT/废弃条目不参与裁决（excluded 单列只读）；
 * - 有效 PASS（打了 PASS 且内容未变更）默认 PASS，可改 KEEP；
 * - 其余默认 KEEP，可改 PASS。
 */

export type CaseCloseDecision = 'PASS' | 'KEEP';

export interface CaseCloseDecisionRow {
    caseId: string;
    decision: CaseCloseDecision;
    defaultDecision: CaseCloseDecision;
    excluded: boolean;
    markState: CaseReviewScopeItem['mark_state'];
    hashMatches: boolean;
}

export function buildCloseDecisionRows(
    scopeItems: CaseReviewScopeItem[],
    casesById: Map<string, CaseGraphCase>,
): CaseCloseDecisionRow[] {
    return scopeItems.map((item) => {
        const caseItem = casesById.get(item.case_id);
        const excluded = item.deprecated_flag
            || caseItem?.lifecycle === 'DEPRECATED'
            || caseItem?.lifecycle === 'DRAFT';
        const validPass = item.mark_state === 'PASS' && item.current_hash_matches;
        const defaultDecision: CaseCloseDecision = validPass ? 'PASS' : 'KEEP';
        return {
            caseId: item.case_id,
            decision: defaultDecision,
            defaultDecision,
            excluded,
            markState: item.mark_state,
            hashMatches: item.current_hash_matches,
        };
    });
}

/** 裁决行 → close 请求的 decisions 映射（excluded 不进裁决）。 */
export function buildCloseDecisions(rows: CaseCloseDecisionRow[]): Record<string, CaseCloseDecision> {
    const decisions: Record<string, CaseCloseDecision> = {};
    for (const row of rows) {
        if (!row.excluded) decisions[row.caseId] = row.decision;
    }
    return decisions;
}

/**
 * 发起评审是否必须至少一名参与人（TC_M07_002）。
 * 技术方案 §5.4（2026-10-21 决议）：默认 OWNER_DECIDE——参与人为可选；
 * 仅 REQUIRED_ALL（必审人全部完成）需要至少一名参与人，否则规则无从满足。
 */
export function reviewRequiresParticipants(passRule: CaseReviewPassRule): boolean {
    return passRule === 'REQUIRED_ALL';
}

/** 本地日期 → `<input type="date">` 的值（YYYY-MM-DD，按浏览器本地时区）。 */
export function dateInputValue(date: Date): string {
    const pad = (n: number) => String(n).padStart(2, '0');
    return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`;
}

/** 发起评审的截止日期不能早于今天（同日放行，前端按该日 23:59:59 发送）；空值不校验。 */
export function isDueDateBeforeToday(dueDate: string, now: Date = new Date()): boolean {
    const value = dueDate.trim();
    if (!value) return false;
    return value < dateInputValue(now);
}

/** 评审范围列表的标记筛选档：全部 / 待修复 / 疑问 / 未标记（通过的用例不需要单独找）。 */
export type ReviewMarkFilter = 'ALL' | 'NEED_FIX' | 'QUESTION' | 'NONE';
export const REVIEW_MARK_FILTERS: ReviewMarkFilter[] = ['ALL', 'NEED_FIX', 'QUESTION', 'NONE'];

export function filterScopeItemsByMark<T extends { mark_state: string }>(items: T[], filter: ReviewMarkFilter): T[] {
    return filter === 'ALL' ? items : items.filter((item) => item.mark_state === filter);
}

/** 收尾快捷裁决：全部通过 / 全部保留 / 未标记的全部通过；只动参与裁决的行，草稿 / 废弃单列不动。 */
export type CloseDecisionPreset = 'PASS_ALL' | 'KEEP_ALL' | 'PASS_UNMARKED';

export function applyCloseDecisionPreset(rows: CaseCloseDecisionRow[], preset: CloseDecisionPreset): CaseCloseDecisionRow[] {
    return rows.map((row) => {
        if (row.excluded) return row;
        if (preset === 'PASS_ALL') return { ...row, decision: 'PASS' };
        if (preset === 'KEEP_ALL') return { ...row, decision: 'KEEP' };
        return row.markState === 'NONE' ? { ...row, decision: 'PASS' } : row;
    });
}

/**
 * 打完一条后自动跳的下一条：按列表顺序从当前条之后找（到末尾回绕），第一条未标记且不是刚标的那条；
 * 全标完返回 undefined。刚标的那条在详情刷新前仍是未标记，所以要单独排除。
 */
export function nextUnmarkedCaseId<T extends { case_id: string; mark_state: string }>(
    items: T[],
    currentCaseId: string,
    justMarkedCaseId: string = currentCaseId,
): string | undefined {
    if (items.length === 0) return undefined;
    const start = items.findIndex((item) => item.case_id === currentCaseId);
    for (let step = 1; step <= items.length; step += 1) {
        const item = items[(start + step + items.length) % items.length];
        if (item.case_id !== justMarkedCaseId && item.mark_state === 'NONE') return item.case_id;
    }
    return undefined;
}
