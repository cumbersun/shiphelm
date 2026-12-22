import type { CardLifecycleStatus, Priority, RequirementWorkflowStatus } from '@/types/requirementWorkflow';

// ==========================================
// 需求级别状态映射 (Requirement Status)
// ==========================================
export const REQUIREMENT_STATUS_MAP: Record<RequirementWorkflowStatus, { label: string; badgeClass: string; className: string }> = {
    in_progress: {
        label: '进行中',
        badgeClass:
            'border border-solid border-[var(--app-status-inprogress-border)] bg-[var(--app-status-inprogress-bg)] text-[var(--app-status-inprogress-text)]',
        className: 'bg-[var(--app-status-inprogress-bg)] text-[var(--app-status-inprogress-text)] border-[var(--app-status-inprogress-border)]',
    },
    completed: {
        label: '已完成',
        badgeClass:
            'border border-solid border-[var(--app-status-completed-border)] bg-[var(--app-status-completed-bg)] text-[var(--app-status-completed-text)]',
        className: 'bg-[var(--app-status-completed-bg)] text-[var(--app-status-completed-text)] border-[var(--app-status-completed-border)]',
    },
    suspended: {
        label: '挂起',
        badgeClass: 'border border-solid border-[var(--color-text-text-warning)] text-[var(--color-text-text-warning)]',
        className: 'text-[var(--color-text-text-warning)]',
    },
    terminated: {
        label: '已终止',
        badgeClass:
            'border border-solid border-[var(--app-status-terminated-border)] bg-[var(--app-status-terminated-bg)] text-[var(--app-status-terminated-text)]',
        className: 'bg-[var(--app-status-terminated-bg)] text-[var(--app-status-terminated-text)] border-[var(--app-status-terminated-border)]',
    },
};

/** 提出日（proposedAt）自然日 0 点毫秒时间戳 */
function proposedAtDayStartMs(proposedAt: number | null | undefined): number | null {
    if (proposedAt == null || proposedAt === 0) return null;
    const ms = proposedAt > 9_999_999_999 ? proposedAt : proposedAt * 1000;
    const d = new Date(ms);
    if (Number.isNaN(d.getTime())) return null;
    d.setHours(0, 0, 0, 0);
    return d.getTime();
}

/** 进行中且当前自然日早于提出日 → 待启动 */
export function isRequirementPendingStart(
    req: { status: RequirementWorkflowStatus | string; proposedAt?: number | null },
    todayStartMs: number,
): boolean {
    if (req.status !== 'in_progress') return false;
    const proposedDayStart = proposedAtDayStartMs(req.proposedAt);
    if (proposedDayStart === null) return false;
    return todayStartMs < proposedDayStart;
}

const REQUIREMENT_PENDING_START_DISPLAY = {
    label: '待启动',
    badgeClass:
        'border border-solid border-[var(--app-border)] bg-[var(--app-status-pending-bg)] text-[var(--app-status-pending-text)]',
    className:
        'bg-[var(--app-status-pending-bg)] text-[var(--app-status-pending-text)] border-[var(--app-border)]',
};

/** 需求列表状态展示：提出日前显示待启动，否则按 workflow 状态映射 */
export function resolveRequirementStatusDisplay(
    req: { status: RequirementWorkflowStatus | string; proposedAt?: number | null },
    todayStartMs: number,
): { label: string; badgeClass: string; className: string } {
    if (isRequirementPendingStart(req, todayStartMs)) {
        return REQUIREMENT_PENDING_START_DISPLAY;
    }
    const meta = REQUIREMENT_STATUS_MAP[req.status as RequirementWorkflowStatus];
    if (meta) return meta;
    return {
        label: '未知状态',
        badgeClass: 'border border-solid border-[var(--app-border)] bg-[var(--app-surface-alt)] text-[var(--app-text-secondary)]',
        className: 'bg-[var(--app-surface-alt)] text-[var(--app-text-secondary)] border-[var(--app-border)]',
    };
}

// ==========================================
// 卡片级别状态映射 (Card Status)
// ==========================================
export const CARD_STATUS_MAP: Record<CardLifecycleStatus, { label: string; dotClass: string; badgeClass: string }> = {
    pending: {
        label: '待启动',
        dotClass: 'bg-[var(--app-status-pending-dot)]',
        badgeClass: 'bg-[var(--app-status-pending-bg)] text-[var(--app-status-pending-text)]',
    },
    active: {
        label: '进行中',
        dotClass: 'bg-[var(--app-status-active-dot)]',
        badgeClass: 'bg-[var(--app-status-active-bg)] text-[var(--app-status-active-text)]',
    },
    done: {
        label: '已完成',
        dotClass: 'bg-[var(--app-status-done-dot)]',
        badgeClass: 'bg-[var(--app-status-done-bg)] text-[var(--app-status-done-text)]',
    },
    skipped: {
        label: '已跳过',
        dotClass: 'bg-[var(--app-status-skipped-dot)]',
        badgeClass: 'bg-[var(--app-status-skipped-bg)] text-[var(--app-text-secondary)]',
    },
    terminated: {
        label: '已终止',
        dotClass: 'bg-[var(--app-status-terminated-text)]',
        badgeClass: 'bg-[var(--app-status-terminated-bg)] text-[var(--app-status-terminated-text)]',
    },
};

// ==========================================
// 优先级映射 (Priority)
// ==========================================
export const PRIORITY_MAP: Record<Priority, { label: string; dotClass: string; className: string }> = {
    P0: {
        label: 'P0',
        dotClass: 'bg-[var(--app-priority-p0-dot)]',
        className: 'bg-[var(--app-priority-p0-bg)] text-[var(--app-priority-p0-text)] border-[var(--app-priority-p0-border)]',
    },
    P1: {
        label: 'P1',
        dotClass: 'bg-[var(--app-priority-p1-dot)]',
        className: 'bg-[var(--app-priority-p1-bg)] text-[var(--app-priority-p1-text)] border-[var(--app-priority-p1-border)]',
    },
    P2: {
        label: 'P2',
        dotClass: 'bg-[var(--app-priority-p2-dot)]',
        className: 'bg-[var(--app-priority-p2-bg)] text-[var(--app-priority-p2-text)] border-[var(--app-priority-p2-border)]',
    },
    P3: {
        label: 'P3',
        dotClass: 'bg-[var(--app-priority-p3-dot)]',
        className: 'bg-[var(--app-priority-p3-bg)] text-[var(--app-priority-p3-text)] border-[var(--app-priority-p3-border)]',
    },
};

/** 终止并创建关联需求：菜单 / 弹窗标题 */
export const TERMINATE_AND_CREATE_REQUIREMENT_LABEL = '终止并创建关联需求';

/** 终止并创建关联需求：弹窗确认按钮 */
export const TERMINATE_AND_CREATE_REQUIREMENT_CONFIRM_LABEL = '确认终止并创建关联需求';

// ==========================================
// 无产物节点白名单 (Nodes Without Artifacts)
// ==========================================
/**
 * 这些节点按流程本身不产出文档产物（验收 / 发布 / 测试类），任务完成时不再弹
 * 「当前任务无任何产物，是否确认直接完成？」二次确认，直接走完成流程。
 *
 * 仅免除「完全没有产物」这一种确认；节点若实际上传了产物但未标最终稿，
 * 仍走原有「默认以最新产出作为最终稿」的确认弹窗。
 *
 * nodeCode 别名与后端 `internal/handler/metrics_handler.go` 的 `nodeDwellStages` 对齐。
 * 后端若后续下发节点级 requiresArtifact 字段，应改为读该字段并删除本白名单。
 */
const NO_ARTIFACT_NODE_TITLES = ['需求验收', '需求发布', '线上验收', '需求测试'];

const NO_ARTIFACT_NODE_CODES = ['implement_1', 'acceptance_1', 'release_1', 'design_3', 'P7', 'D3'];

/** 判定任务所属节点是否属于「无产物节点」，nodeTitle 优先、nodeCode 兜底。 */
export function isNoArtifactNode(item: { nodeTitle?: string; nodeCode?: string }): boolean {
    const title = (item.nodeTitle ?? '').trim();
    if (title && NO_ARTIFACT_NODE_TITLES.some((name) => title.includes(name))) return true;
    const code = (item.nodeCode ?? '').trim().toLowerCase();
    return code !== '' && NO_ARTIFACT_NODE_CODES.some((alias) => alias.toLowerCase() === code);
}
