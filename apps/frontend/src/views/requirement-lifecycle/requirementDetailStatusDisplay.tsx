import dayjs from 'dayjs';
import type { Requirement, RequirementWorkflowStatus } from '@/types/requirementWorkflow';
import {
    CARD_STATUS_MAP,
    REQUIREMENT_STATUS_MAP,
} from './constants';

export function getTodayStartMs(): number {
    const today = new Date();
    today.setHours(0, 0, 0, 0);
    return today.getTime();
}

function parseRequirementCreatedAt(value: Requirement['createdAt']) {
    if (value == null || value === '') return null;
    if (typeof value === 'number') {
        const ms = value > 9_999_999_999 ? value : value * 1000;
        const parsed = dayjs(ms);
        return parsed.isValid() ? parsed : null;
    }
    const parsed = dayjs(value);
    return parsed.isValid() ? parsed : null;
}

export function formatRequirementElapsed(createdAt: Requirement['createdAt']): { text: string; title?: string } | null {
    const created = parseRequirementCreatedAt(createdAt);
    if (!created) return null;
    const now = dayjs();
    if (created.isAfter(now)) {
        return { text: '刚刚创建', title: created.format('YYYY-MM-DD HH:mm') };
    }

    const minutes = now.diff(created, 'minute');
    const title = created.format('YYYY-MM-DD HH:mm');
    if (minutes < 1) return { text: '刚刚创建', title };
    if (minutes < 60) return { text: `已进行 ${minutes} 分钟`, title };

    const hours = now.diff(created, 'hour');
    if (hours < 24) return { text: `已进行 ${hours} 小时`, title };

    const days = now.diff(created, 'day');
    return { text: `已进行 ${Math.max(days, 1)} 天`, title };
}

export type FlowPhaseCard = {
    id: string;
    title: string;
    status?: string;
    cardId?: string;
    nodeCode?: string;
};

export type FlowPhaseList = Array<readonly [unknown, { cards: FlowPhaseCard[] }]>;

function resolveFlowCardStatus(
    req: Pick<Requirement, 'cards'>,
    card: FlowPhaseCard,
): string {
    // phases 构建时可能已 merge 了 cardState；若 cards map 的 key 与定义 id 不一致，
    // 仅查 req.cards[card.id] 会误判成 pending。
    const fromCard = typeof card.status === 'string' ? card.status.trim() : '';
    if (fromCard) return fromCard;
    const fromMap = req.cards?.[card.id]?.status
        || (card.cardId ? req.cards?.[card.cardId]?.status : undefined)
        || (card.nodeCode ? req.cards?.[card.nodeCode]?.status : undefined);
    return fromMap || 'pending';
}

/**
 * 需求详情状态文案：已完成/已终止用生命周期状态；
 * 其余优先展示服务端 statusText，与需求列表使用同一状态口径。
 * 旧接口未提供状态文本时，才使用节点名称或生命周期兜底。
 */
export function resolveRequirementDetailStatusLabel(
    req: Pick<Requirement, 'status' | 'statusText'> & { cards?: Requirement['cards'] },
    options?: { currentNodeTitle?: string; phases?: FlowPhaseList },
): string {
    if (areAllVisibleFlowCardsDone(options?.phases, req.cards)) {
        return REQUIREMENT_STATUS_MAP.completed.label;
    }
    if (req.status === 'completed' || req.status === 'terminated' || req.status === 'suspended') {
        return REQUIREMENT_STATUS_MAP[req.status as RequirementWorkflowStatus].label;
    }
    if (req.statusText?.trim()) {
        return req.statusText.trim();
    }
    if (options?.currentNodeTitle?.trim()) {
        return options.currentNodeTitle.trim();
    }
    // 没有未完成普通节点时仍以需求真实状态为准；质量审查等虚拟节点可能仍在进行。
    if (hasVisibleFlowCards(options?.phases)) {
        return REQUIREMENT_STATUS_MAP[req.status as RequirementWorkflowStatus]?.label
            || CARD_STATUS_MAP.pending.label;
    }
    return CARD_STATUS_MAP.pending.label;
}

function hasVisibleFlowCards(phases: FlowPhaseList | undefined): boolean {
    if (!phases || phases.length === 0) return false;
    for (const [, phase] of phases) {
        if (phase.cards.length > 0) return true;
    }
    return false;
}

export function areAllVisibleFlowCardsDone(
    phases: FlowPhaseList | undefined,
    cards: Requirement['cards'] = {},
): boolean {
    if (!hasVisibleFlowCards(phases)) return false;
    return phases!.every(([, phase]) => phase.cards.every((card) => resolveFlowCardStatus({ cards }, card) === 'done'));
}

/**
 * 取流程中第一个未完成节点（未 done / skipped / terminated）。
 * 全部节点已完成时返回 undefined，由调用方展示「已完成」。
 */
export function resolveRequirementActiveNodeTitle(
    req: Pick<Requirement, 'status' | 'cards'>,
    phases: FlowPhaseList,
): string | undefined {
    for (const [, phase] of phases) {
        for (const card of phase.cards) {
            const status = resolveFlowCardStatus(req, card);
            if (status !== 'done' && status !== 'skipped' && status !== 'terminated') {
                return card.title?.trim() || undefined;
            }
        }
    }

    return undefined;
}

interface RequirementDetailStatusMetaProps {
    req: Requirement;
    currentNodeTitle?: string;
    className?: string;
}

/** 需求详情页头部状态：进行中展示节点状态文案，已完成/已终止展示生命周期状态。 */
export function RequirementDetailStatusMeta({
    req,
    currentNodeTitle,
    className = '',
}: RequirementDetailStatusMetaProps) {
    const elapsed = formatRequirementElapsed(req.createdAt);
    const isFrozen = req.status === 'completed' || req.status === 'terminated';
    const lifecycleStatusMeta = isFrozen
        ? REQUIREMENT_STATUS_MAP[req.status as RequirementWorkflowStatus]
        : undefined;
    const nodeStatusText = !isFrozen
        ? resolveRequirementDetailStatusLabel(req, { currentNodeTitle })
        : undefined;

    if (!lifecycleStatusMeta && !nodeStatusText && !elapsed) return null;

    return (
        <div className={`flex min-w-0 shrink-0 items-center gap-1.5 text-[12px] leading-none ${className}`}>
            {lifecycleStatusMeta ? (
                <span
                    className={`inline-flex h-6 shrink-0 items-center rounded-md border border-solid px-2 font-medium ${lifecycleStatusMeta.className}`}
                    title={lifecycleStatusMeta.label}
                >
                    <span className="truncate">{lifecycleStatusMeta.label}</span>
                </span>
            ) : null}
            {nodeStatusText ? (
                <span
                    className="inline-flex h-6 max-w-[160px] shrink-0 items-center rounded-md bg-[color-mix(in_srgb,var(--app-warning)_14%,var(--app-surface))] px-2 font-medium text-[var(--app-warning)]"
                    title={nodeStatusText}
                >
                    <span className="truncate">{nodeStatusText}</span>
                </span>
            ) : null}
            {elapsed ? (
                <span className="inline-flex h-6 shrink-0 items-center whitespace-nowrap text-[var(--app-text-muted)]" title={elapsed.title}>
                    {elapsed.text}
                </span>
            ) : null}
        </div>
    );
}
