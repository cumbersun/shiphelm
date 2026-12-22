/**
 * @file apps/frontend/src/components/bug/bugStatusTransitionPanel.ts
 * @module bug
 * @description Bug 状态流转弹窗：已解决时的解决信息面板、灰度/生产关闭时的复盘缺项
 * @owner rock
 */
import type { BugResolution, BugRetrospective, BugStatus } from '../../types/bug';

export type RetrospectiveRequiredFieldKey =
    | 'missedReport'
    | 'missedTest'
    | 'notMissedTestReason'
    | 'improvement'
    | 'solution';

export interface BugStatusTransitionDraft {
    reason: string;
    fixDurationHours: string;
    note: string;
    impactScope: string;
    solution: string;
}

/** 未点「流转」就关闭时暂存，下次打开同 Bug 可恢复 */
export interface BugStatusTransitionDraftSnapshot {
    targetStatus: BugStatus | '';
    draft: BugStatusTransitionDraft;
}

const unsavedDraftByBugId = new Map<string, BugStatusTransitionDraftSnapshot>();

export function rememberBugStatusTransitionDraft(
    bugId: string,
    snapshot: BugStatusTransitionDraftSnapshot,
): void {
    if (!bugId) return;
    unsavedDraftByBugId.set(bugId, {
        targetStatus: snapshot.targetStatus,
        draft: { ...snapshot.draft },
    });
}

export function readBugStatusTransitionDraft(bugId: string): BugStatusTransitionDraftSnapshot | null {
    const snapshot = unsavedDraftByBugId.get(bugId);
    if (!snapshot) return null;
    return {
        targetStatus: snapshot.targetStatus,
        draft: { ...snapshot.draft },
    };
}

export function clearBugStatusTransitionDraft(bugId: string): void {
    if (!bugId) return;
    unsavedDraftByBugId.delete(bugId);
}

/** 仅供测试：清空进程内草稿缓存 */
export function resetBugStatusTransitionDraftCacheForTests(): void {
    unsavedDraftByBugId.clear();
}

export type BugStatusTransitionSavePlan =
    | { ok: false; message: string; missingRetrospectiveFields?: RetrospectiveRequiredFieldKey[] }
    | {
        ok: true;
        status: BugStatus;
        resolution?: BugResolution;
        note?: string;
        patch?: {
            note?: string;
            retrospective?: { impactScope?: string; solution?: string };
        };
    };

const HTML_TAG = /<[^>]*>/g;
const requiredFieldsListeners = new Set<(keys: RetrospectiveRequiredFieldKey[]) => void>();

export function retrospectivePlainText(value: string | undefined | null): string {
    return (value ?? '')
        .replace(HTML_TAG, ' ')
        .replace(/&nbsp;/g, ' ')
        .replace(/\s+/g, ' ')
        .trim();
}

export function isOnlineDiscoveryPhase(discoveryPhase?: string | null): boolean {
    return discoveryPhase === 'canary' || discoveryPhase === 'prod';
}

export function shouldShowResolutionPanel(
    targetStatus: BugStatus | '',
    _discoveryPhase?: string | null,
): boolean {
    return targetStatus === 'resolved';
}

export function shouldRequireResolveDetails(
    discoveryPhase: string | undefined | null,
    reason: string,
): boolean {
    return isOnlineDiscoveryPhase(discoveryPhase) && shouldShowResolveExtras(reason);
}

/** 已修复 / 延迟修复才展示影响范围、解决过程&方案 */
export function shouldShowResolveExtras(reason: string): boolean {
    return reason === 'fixed' || reason === 'delayed';
}

/** 灰度/生产且解决结果为已修复/延迟修复时，关闭才校验复盘必填 */
export function shouldRequireCloseRetrospective(
    discoveryPhase: string | undefined | null,
    resolutionReason: string | undefined | null,
): boolean {
    return isOnlineDiscoveryPhase(discoveryPhase) && shouldShowResolveExtras(String(resolutionReason ?? '').trim());
}

export function listMissingCloseRetrospectiveFields(
    retrospective?: BugRetrospective | null,
): RetrospectiveRequiredFieldKey[] {
    const missing: RetrospectiveRequiredFieldKey[] = [];
    if (retrospective?.missedReport !== true && retrospective?.missedReport !== false) {
        missing.push('missedReport');
    }
    if (retrospective?.missedTest !== true && retrospective?.missedTest !== false) {
        missing.push('missedTest');
    }
    // 是否漏测 = 否 → 「不属于漏测的原因」必填
    if (retrospective?.missedTest === false && !String(retrospective.notMissedTestReason ?? '').trim()) {
        missing.push('notMissedTestReason');
    }
    if (!retrospectivePlainText(retrospective?.improvement)) {
        missing.push('improvement');
    }
    return missing;
}

export function requestRetrospectiveRequiredFields(keys: RetrospectiveRequiredFieldKey[]): boolean {
    requiredFieldsListeners.forEach((listener) => listener(keys));
    return requiredFieldsListeners.size > 0;
}

export function subscribeRetrospectiveRequiredFields(
    listener: (keys: RetrospectiveRequiredFieldKey[]) => void,
): () => void {
    requiredFieldsListeners.add(listener);
    return () => {
        requiredFieldsListeners.delete(listener);
    };
}

function buildResolution(draft: BugStatusTransitionDraft): { ok: true; resolution: BugResolution } | { ok: false; message: string } {
    const reason = draft.reason.trim();
    if (!reason) return { ok: false, message: '请选择解决结果' };
    const resolution: BugResolution = { reason };
    const durationText = draft.fixDurationHours.trim();
    if (durationText) {
        const duration = Number(durationText);
        if (!Number.isFinite(duration) || duration <= 0) {
            return { ok: false, message: '请输入有效的修复时长' };
        }
        resolution.fixDurationHours = duration;
    }
    return { ok: true, resolution };
}

export function planBugStatusTransitionSave(
    targetStatus: BugStatus | '',
    discoveryPhase: string | undefined | null,
    draft: BugStatusTransitionDraft,
    retrospective?: BugRetrospective | null,
    /** 已解决时落库的解决结果；关闭校验依赖此字段，不读弹窗草稿 */
    resolutionReason?: string | null,
): BugStatusTransitionSavePlan {
    if (!targetStatus) return { ok: false, message: '请选择目标状态' };

    if (targetStatus === 'closed') {
        // 已解决→关闭：用已落库的解决结果；非已修复/延迟修复不拦复盘
        const reason = String(resolutionReason ?? '').trim();
        if (shouldRequireCloseRetrospective(discoveryPhase, reason)) {
            const missingRetrospectiveFields = listMissingCloseRetrospectiveFields(retrospective);
            if (missingRetrospectiveFields.length) {
                return { ok: false, message: '灰度/生产Bug请填写复盘字段', missingRetrospectiveFields };
            }
        }
        return { ok: true, status: targetStatus };
    }

    if (!shouldShowResolutionPanel(targetStatus)) {
        return { ok: true, status: targetStatus };
    }

    const resolutionResult = buildResolution(draft);
    if (!resolutionResult.ok) return resolutionResult;

    const noteHtml = draft.note.trim();
    const showExtras = shouldShowResolveExtras(resolutionResult.resolution.reason ?? '');
    const impactHtml = showExtras ? draft.impactScope.trim() : '';
    const solutionHtml = showExtras ? draft.solution.trim() : '';
    const noteText = retrospectivePlainText(noteHtml);
    const impactText = retrospectivePlainText(impactHtml);
    const solutionText = retrospectivePlainText(solutionHtml);

    if (shouldRequireResolveDetails(discoveryPhase, resolutionResult.resolution.reason ?? '')) {
        if (!noteText) return { ok: false, message: '请填写缺陷根因' };
        if (!impactText) return { ok: false, message: '请填写影响范围' };
        if (!solutionText) return { ok: false, message: '请填写解决过程&方案' };
    }

    const retrospectivePatch: { impactScope?: string; solution?: string } = {};
    if (showExtras && impactText) retrospectivePatch.impactScope = impactHtml;
    if (showExtras && solutionText) retrospectivePatch.solution = solutionHtml;

    return {
        ok: true,
        status: targetStatus,
        resolution: resolutionResult.resolution,
        // 缺陷根因与复盘共用，持久化为纯文本
        ...(noteText ? { note: noteText } : {}),
        ...(Object.keys(retrospectivePatch).length
            ? { patch: { retrospective: retrospectivePatch } }
            : {}),
    };
}
