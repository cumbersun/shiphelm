import type { BugDetail, BugRetrospective, BugRetrospectivePatch } from '@/types/bug';

/** 灰度 / 生产阶段的 Bug 才展示复盘 */
export const PRODUCTION_DISCOVERY_PHASE = 'prod';
export const CANARY_DISCOVERY_PHASE = 'canary';
/** P0 / P1 展示完整复盘，其余精简 */
const P0P1_SEVERITIES = new Set(['blocker', 'critical']);

export type RetrospectiveFieldKind = 'yesno' | 'enum' | 'richtext' | 'users' | 'note' | 'resolution';

export interface RetrospectiveFieldDef {
    key: keyof BugRetrospective | 'note' | 'resolutionReason';
    label: string;
    kind: RetrospectiveFieldKind;
    /** 仅 P0 / P1 展示 */
    p0p1Only?: boolean;
    /** label 旁 ⓘ 的说明（PRD 2.2 旁注） */
    hint?: string;
}

/** 顺序即页面顺序（对齐 Figma 6647-164476） */
export const RETROSPECTIVE_FIELDS: RetrospectiveFieldDef[] = [
    { key: 'missedReport', label: '是否漏提', kind: 'yesno', hint: '未通知 QC 私改现网；复杂逻辑未同步测试；回归范围未覆盖改动' },
    { key: 'missedTest', label: '是否漏测', kind: 'yesno', hint: '用例覆盖不足；结果误判 / 未执行 / 评审后未更新；偶发未记录即上线' },
    { key: 'notMissedTestReason', label: '不属于漏测的原因', kind: 'enum' },
    { key: 'impactScope', label: '影响范围', kind: 'richtext' },
    { key: 'note', label: '缺陷根因', kind: 'note' },
    { key: 'codeImages', label: '引起缺陷的代码贴图', kind: 'richtext' },
    { key: 'codeReviewerIds', label: '代码CR人', kind: 'users', p0p1Only: true },
    { key: 'occurrence', label: '缺陷发生过程', kind: 'richtext', p0p1Only: true },
    { key: 'solution', label: '解决过程&方案', kind: 'richtext' },
    { key: 'resolutionReason', label: '解决结果', kind: 'resolution', p0p1Only: true },
    { key: 'improvement', label: '改进措施', kind: 'richtext' },
];

/** Figma 提示是 `-` 分行，文案仍用 hint 原句，只按分号拆开 */
export function formatRetrospectiveHintLines(hint: string): string[] {
    return hint.split('；').map((item) => item.trim()).filter(Boolean);
}

type RetrospectiveVisibilityInput = Pick<BugDetail, 'discoveryPhase' | 'severity'> & {
    retrospective?: BugRetrospective | null;
};

export function isRetrospectiveVisible(bug: Pick<BugDetail, 'discoveryPhase'>): boolean {
    return bug.discoveryPhase === PRODUCTION_DISCOVERY_PHASE || bug.discoveryPhase === CANARY_DISCOVERY_PHASE;
}

export function isP0P1Severity(severity: string | undefined | null): boolean {
    return P0P1_SEVERITIES.has(severity ?? '');
}

/**
 * 按等级 + 漏测联动算出当前要展示的字段：
 * - 非 P0/P1 隐藏 p0p1Only 字段（数据保留，切回等级后再出现）
 * - 「是否漏测」不是「否」时隐藏「不属于漏测的原因」
 */
export function getVisibleRetrospectiveFields(bug: RetrospectiveVisibilityInput): RetrospectiveFieldDef[] {
    const full = isP0P1Severity(bug.severity);
    const showReason = bug.retrospective?.missedTest === false;
    return RETROSPECTIVE_FIELDS.filter((field) => {
        if (field.p0p1Only && !full) return false;
        if (field.key === 'notMissedTestReason' && !showReason) return false;
        return true;
    });
}

/** 漏测改为「是」（或清空）时，原因一并清空——PRD 明确是清空而不是隐藏保留 */
export function buildMissedTestPatch(next: boolean | null): BugRetrospectivePatch {
    if (next === false) return { missedTest: false };
    return { missedTest: next, notMissedTestReason: null };
}

/** 后端返回的 retrospective 可能缺省 / null / 脏数据，读取时统一兜底成对象 */
export function normalizeRetrospective(value: unknown): BugRetrospective {
    const raw: Record<string, unknown> = value && typeof value === 'object' && !Array.isArray(value)
        ? (value as Record<string, unknown>)
        : {};
    const bool = (v: unknown) => (typeof v === 'boolean' ? v : null);
    const str = (v: unknown) => (typeof v === 'string' ? v : '');
    return {
        missedReport: bool(raw.missedReport),
        missedTest: bool(raw.missedTest),
        notMissedTestReason: str(raw.notMissedTestReason),
        impactScope: str(raw.impactScope),
        codeImages: str(raw.codeImages),
        codeReviewerIds: Array.isArray(raw.codeReviewerIds)
            ? raw.codeReviewerIds.filter((id): id is string => typeof id === 'string' && id.trim() !== '')
            : [],
        occurrence: str(raw.occurrence),
        solution: str(raw.solution),
        improvement: str(raw.improvement),
    };
}
