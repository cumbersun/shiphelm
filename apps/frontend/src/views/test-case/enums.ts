import i18n from '@/i18n';
import { getApiErrorCode } from '@/utils/request';
import { getCaseApiErrorData } from '@/api/testCase';
import type {
    CaseCatalogType,
    CaseEffectiveReviewStatus,
    CaseImportItemResult,
    CaseImportSource,
    CaseLifecycle,
    CaseSetStatus,
} from '@/api/testCase';
import type { TagTone, TagVariant } from '@/ui/Tag';

/**
 * 用例管理平台：枚举→文案/徽标色调的集中映射，以及错误码→文案的集中映射。
 * 文案一律走 i18n（caseManagement.*），组件内调用即可随语言切换。
 */

export interface CaseTagStyle {
    variant: TagVariant;
    tone: TagTone;
}

export const CASE_CATALOG_TYPES: CaseCatalogType[] = ['REQUIREMENT', 'BASELINE'];

export function getCatalogTypeLabel(catalog: CaseCatalogType): string {
    return i18n.t(`caseManagement.catalog.${catalog}`);
}

export function getSetStatusLabel(status: CaseSetStatus): string {
    return i18n.t(`caseManagement.enums.setStatus.${status}`);
}

export function getSetStatusTag(status: CaseSetStatus): CaseTagStyle {
    if (status === 'ACTIVE') return { variant: 'status', tone: 'success' };
    return { variant: 'status', tone: 'muted' };
}

export function getReviewStatusLabel(status: CaseEffectiveReviewStatus | string): string {
    const known: string[] = ['NONE', 'IN_REVIEW', 'NEED_FIX', 'APPROVED'];
    if (!known.includes(status)) return status;
    return i18n.t(`caseManagement.enums.reviewStatus.${status}`);
}

export function getReviewStatusTag(status: CaseEffectiveReviewStatus | string): CaseTagStyle {
    switch (status) {
        case 'APPROVED':
            return { variant: 'status', tone: 'success' };
        case 'IN_REVIEW':
            return { variant: 'status', tone: 'warning' };
        case 'NEED_FIX':
            return { variant: 'priority', tone: 'p0' };
        default:
            return { variant: 'status', tone: 'muted' };
    }
}

export function getLifecycleLabel(lifecycle: CaseLifecycle | string): string {
    const known: string[] = ['DRAFT', 'ACTIVE', 'DEPRECATED'];
    if (!known.includes(lifecycle)) return lifecycle;
    return i18n.t(`caseManagement.enums.lifecycle.${lifecycle}`);
}

export function getLifecycleTag(lifecycle: CaseLifecycle | string): CaseTagStyle {
    if (lifecycle === 'ACTIVE') return { variant: 'status', tone: 'success' };
    return { variant: 'status', tone: 'muted' };
}

export function getBlockingOpLabel(blockingOp: string): string {
    if (blockingOp === 'IMPORTING') return i18n.t('caseManagement.enums.blockingOp.IMPORTING');
    return blockingOp;
}

export function getImportSourceLabel(source: CaseImportSource): string {
    switch (source) {
        case 'MEEGLE':
            return i18n.t('caseManagement.import.sourceMeegle');
        case 'QCINFRA':
            return i18n.t('caseManagement.import.sourceQcinfra');
        default:
            return i18n.t('caseManagement.import.sourceMarkdown');
    }
}

export function getImportResultLabel(result: CaseImportItemResult | string): string {
    const known: string[] = ['CREATED', 'UPDATED', 'PENDING_FIX', 'CONFLICT', 'FAILED'];
    if (!known.includes(result)) return result;
    return i18n.t(`caseManagement.enums.importResult.${result}`);
}

export function getImportResultTag(result: CaseImportItemResult | string): CaseTagStyle {
    switch (result) {
        case 'CREATED':
            return { variant: 'status', tone: 'success' };
        case 'CONFLICT':
        case 'FAILED':
            return { variant: 'priority', tone: 'p0' };
        case 'PENDING_FIX':
        case 'UPDATED':
            return { variant: 'status', tone: 'warning' };
        default:
            return { variant: 'status', tone: 'muted' };
    }
}

/** 用例域错误码码表（与后端 CaseError.Code 对齐）。 */
const CASE_ERROR_CODES = [
    'CASE_NOT_FOUND',
    'CASE_PERMISSION_DENIED',
    'CASE_BUSINESS_NOT_ENABLED',
    'CASE_NAME_DUPLICATE',
    'CASE_MODULE_BUSINESS_MISMATCH',
    'CASE_MODULE_NOT_EMPTY',
    'CASE_SET_BLOCKED_IMPORTING',
    'CASE_CONFLICT_VERSION',
    'CASE_SET_SIZE_EXCEEDED',
    'CASE_IMPORT_UPDATED_UNSUPPORTED',
    'CASE_STATE_INVALID',
    'CASE_INVALID_PARAM',
    'CASE_CONFLICT_DRAFT_REV',
    'CASE_REVIEW_OPEN_EXISTS',
    'CASE_REVIEW_BLOCKING_UNRESOLVED',
    'CASE_REVIEW_PARTICIPANT_INVISIBLE',
    'CASE_IMPORT_REQUIREMENT_REQUIRED',
] as const;

/**
 * 错误码→文案的集中映射。
 * CASE_NAME_DUPLICATE 且携带 data.suggested_name 时提示建议名称；
 * 未知错误码回退到后端 message。
 */
export function getCaseErrorMessage(error: unknown): string {
    const code = getApiErrorCode(error);
    if (code === 'CASE_NAME_DUPLICATE') {
        const suggested = getCaseApiErrorData(error).suggested_name;
        if (suggested) {
            return i18n.t('caseManagement.errors.CASE_NAME_DUPLICATE_SUGGEST', { name: suggested });
        }
    }
    // 参数类错误：后端 message 带具体原因（「内容没有变化」「无法识别的用例格式」…），直接给用户看，不糊成「参数不合法」
    if (code === 'CASE_INVALID_PARAM' && error instanceof Error && error.message && error.message !== '请求失败') {
        return error.message;
    }
    if ((CASE_ERROR_CODES as readonly string[]).includes(code)) {
        return i18n.t(`caseManagement.errors.${code}`);
    }
    if (error instanceof Error && error.message) return error.message;
    return i18n.t('caseManagement.common.loadFailed');
}

/** publish 的 NO_CHANGES 409：CASE_STATE_INVALID 且 current_state=NO_CHANGES。 */
export function isPublishNoChangesError(error: unknown): boolean {
    return getApiErrorCode(error) === 'CASE_STATE_INVALID'
        && getCaseApiErrorData(error).current_state === 'NO_CHANGES';
}

/** 草稿 PUT 的 409：本人其他会话已更新草稿，需走 draft/merge。 */
export function isDraftRevConflictError(error: unknown): boolean {
    return getApiErrorCode(error) === 'CASE_CONFLICT_DRAFT_REV';
}

// ===== 批次二：评审 / 提案 / 冲突 =====

export function getReviewRunStatusLabel(status: string): string {
    const known: string[] = ['OPEN', 'CLOSED', 'WITHDRAWN'];
    if (!known.includes(status)) return status;
    return i18n.t(`caseManagement.enums.reviewRunStatus.${status}`);
}

export function getReviewMarkLabel(mark: string): string {
    const known: string[] = ['NONE', 'PASS', 'NEED_FIX', 'QUESTION'];
    if (!known.includes(mark)) return mark;
    return i18n.t(`caseManagement.enums.reviewMark.${mark}`);
}

export function getReviewMarkTag(mark: string): CaseTagStyle {
    switch (mark) {
        case 'PASS':
            return { variant: 'status', tone: 'success' };
        case 'NEED_FIX':
            return { variant: 'priority', tone: 'p0' };
        case 'QUESTION':
            return { variant: 'status', tone: 'warning' };
        default:
            return { variant: 'status', tone: 'muted' };
    }
}

export function getParticipantProgressLabel(progress: string): string {
    const known: string[] = ['PENDING', 'IN_PROGRESS', 'DONE', 'WAIVED'];
    if (!known.includes(progress)) return progress;
    return i18n.t(`caseManagement.enums.participantProgress.${progress}`);
}

export function getProposalStatusLabel(status: string): string {
    const known: string[] = ['PENDING', 'ACCEPTED', 'PARTIAL', 'REJECTED', 'EXPIRED'];
    if (!known.includes(status)) return status;
    return i18n.t(`caseManagement.enums.proposalStatus.${status}`);
}

export function getProposalStatusTag(status: string): CaseTagStyle {
    switch (status) {
        case 'PENDING':
            return { variant: 'status', tone: 'warning' };
        case 'ACCEPTED':
            return { variant: 'status', tone: 'success' };
        case 'PARTIAL':
            return { variant: 'category', tone: 'indigo' };
        case 'REJECTED':
            return { variant: 'priority', tone: 'p0' };
        default:
            return { variant: 'status', tone: 'muted' };
    }
}

export function getProposalItemStateLabel(state: string): string {
    const known: string[] = ['PENDING', 'ACCEPTED', 'REJECTED', 'MERGED', 'CONFLICT'];
    if (!known.includes(state)) return state;
    return i18n.t(`caseManagement.enums.proposalItemState.${state}`);
}

export function getProposalItemStateTag(state: string): CaseTagStyle {
    switch (state) {
        case 'ACCEPTED':
        case 'MERGED':
            return { variant: 'status', tone: 'success' };
        case 'CONFLICT':
        case 'REJECTED':
            return { variant: 'priority', tone: 'p0' };
        default:
            return { variant: 'status', tone: 'warning' };
    }
}

export function getCommitConflictKindLabel(kind: string): string {
    const known: string[] = ['MERGE', 'FIELD_VALIDATION', 'NOT_FOUND', 'EXTERNAL_ID', 'TAG_UNKNOWN'];
    if (!known.includes(kind)) return kind;
    return i18n.t(`caseManagement.enums.commitConflictKind.${kind}`);
}

/** 草稿/提案条目的操作类型标签（CREATE/UPDATE/DELETE）。 */
export function getDraftOpLabel(op: string): string {
    const known: string[] = ['CREATE', 'UPDATE', 'DELETE'];
    if (!known.includes(op)) return op;
    return i18n.t(`caseManagement.enums.draftOp.${op}`);
}

/** 变更来源标签（发布确认弹窗的未发布 commits 摘要用）。 */
export function getCommitSourceLabel(source: string): string {
    const known: string[] = ['MANUAL', 'IMPORT', 'AGENT', 'PROPOSAL', 'SYSTEM'];
    if (!known.includes(source)) return source;
    return i18n.t(`caseManagement.enums.commitSource.${source}`);
}
