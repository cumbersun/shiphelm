import { useLayoutEffect, useMemo, useRef, useState } from 'react';
import { Tooltip } from '@gate/gate-ui';
import type { CardLifecycleStatus, WorkflowCardRole, WorkflowCardState } from '@/types/requirementWorkflow';
import { IconCircleXFilled } from '@/ui/icons';
import { RequirementReviewAiIcon } from './RequirementReviewAiIcon';

interface CardItem {
    id: string;
    cardId?: string;
    nodeId?: string;
    nodeCode?: string;
    requirementNodeId?: string;
    title: string;
    series?: string;
    roleKey?: string;
    roles?: WorkflowCardRole[];
    isReview?: boolean;
    reviewType?: string;
}

interface PhaseData {
    title: string;
    cards: CardItem[];
    phaseOrder: number;
}

type ScheduleTerminalStatus = 'pending' | 'done' | 'terminated';

interface MindMapViewProps {
    phases: Array<[string, PhaseData]>;
    cardStates: Record<string, WorkflowCardState>;
    onCardClick?: (card: CardItem) => void;
    selectedCardId?: string;
    noBorder?: boolean;
    /** The compact schedule viewport supplies its start and scroll controls. */
    schedule?: boolean;
    scheduleTerminalStatus?: ScheduleTerminalStatus;
    /** Scale applied to the innermost content div (.min-w-max) so the chart fits without scrolling. */
    contentScale?: number;
    /** Extra padding around the diagram (e.g. in drawer/embedded mode). */
    loose?: boolean;
    /** Compact pill flow used by the template preview. */
    appearance?: 'default' | 'template-preview' | 'schedule';
}

/** Layout constants — change here for global spacing */
const NODE_H    = 28;  // card node height (px)
const NODE_GAP  = 8;   // vertical gap between stacked cards (px)
const BRANCH_W  = 10;  // horizontal stub width on each side of the trunk (px)
const GAP_W     = 6;   // horizontal connector width between phase groups (px)
/** dot + gap + px-3 + border */
const NODE_CHROME_W = 38;
const REVIEW_ICON_EXTRA_W = 10;
const ROLLBACK_ICON_W = 14;
/** 流程图最小缩放；避免在窄容器里缩得过小 */
const MINDMAP_MIN_SCALE = 0.88;
/** 在严格 fit 基础上略微放大，提升可读性 */
const MINDMAP_SCALE_BOOST = 1.1;

function mindMapHorizontalPadding(
    loose?: boolean,
    appearance?: MindMapViewProps['appearance'],
    noBorder?: boolean,
): number {
    if (noBorder || appearance === 'template-preview') return 0;
    return loose ? 48 : 24;
}

function cardNodeTone(status: CardLifecycleStatus, review?: boolean) {
    if (status === 'skipped') return 'skipped';
    if (review && status === 'active') return 'review';
    return status;
}

// ─── Width calculation ────────────────────────────────────────────────────────

let _canvas: HTMLCanvasElement | null = null;
function measureTextWidth(text: string, fontSize: number): number {
    try {
        _canvas ??= document.createElement('canvas');
        const ctx = _canvas.getContext('2d');
        if (!ctx) return 0;
        ctx.font = `500 ${fontSize}px Gate_Sans, PingFang SC, Hiragino Sans GB, Microsoft YaHei, Arial, sans-serif`;
        return ctx.measureText(text).width;
    } catch {
        return 0;
    }
}

function calcPhaseNodeWidth(
    cards: CardItem[],
    cardStates: Record<string, WorkflowCardState>,
    appearance: MindMapViewProps['appearance'] = 'default',
): number {
    const chrome = appearance === 'template-preview' ? 34 : NODE_CHROME_W;
    let maxRowW = 0;
    for (const card of cards) {
        const status = cardStates[card.id]?.status ?? 'pending';
        const rollbackWarning = cardStates[card.id]?.rollbackMarkType === 'DEPENDENCY_CHANGED' && status !== 'done';
        const extra = (rollbackWarning ? ROLLBACK_ICON_W : 0) + (card.isReview ? REVIEW_ICON_EXTRA_W : appearance === 'schedule' && (status === 'pending' || status === 'done' || status === 'active') ? 8 : status === 'terminated' && appearance !== 'template-preview' ? 6 : 0);
        maxRowW = Math.max(maxRowW, chrome + extra + measureTextWidth(card.title, 12));
    }
    return Math.ceil(maxRowW);
}

// ─── Card node ────────────────────────────────────────────────────────────────

function ScheduleNodeStatusIcon({ status }: { status: 'pending' | 'active' | 'done' }) {
    return (
        <span className="mindmap-v5-node-status-icon" data-status={status}>
            <svg width="14" height="14" viewBox="0 0 16 16" fill="none" aria-hidden="true">
                {status === 'done' ? <>
                    <circle cx="8" cy="8" r="7" fill="currentColor" />
                    <path d="m4.5 8 2.25 2.25 4.75-4.75" className="mindmap-v5-node-check" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" />
                </> : <circle cx="8" cy="8" r="6.5" fill="none" stroke="currentColor" strokeWidth="1.5"
                    pathLength={status === 'active' ? 40 : undefined}
                    strokeDasharray={status === 'active' ? '2 3' : undefined}
                    strokeLinecap={status === 'active' ? 'round' : undefined}
                />}
            </svg>
            <span hidden data-flow-status-dot className="mindmap-v5-node-dot" />
        </span>
    );
}

function CardNode({
    nodeId,
    title,
    status,
    rollbackWarning,
    hasPostCompletionTasks,
    onClick,
    selected,
    nodeWidth,
    appearance = 'default',
    review = false,
}: {
    nodeId: string;
    title: string;
    status: CardLifecycleStatus;
    rollbackWarning?: boolean;
    hasPostCompletionTasks?: boolean;
    onClick?: () => void;
    selected?: boolean;
    nodeWidth: number;
    appearance?: MindMapViewProps['appearance'];
    review?: boolean;
}) {
    const clickable = Boolean(onClick);
    const isTemplatePreview = appearance === 'template-preview';
    const tone = cardNodeTone(status, review);
    const taskWarning = appearance === 'schedule' && status === 'done' && !review && hasPostCompletionTasks
        ? '节点完成后新增任务，尚有任务未完成' : undefined;
    // Selection changes the fill strength, never the node's lifecycle color.
    const visuallySelected = Boolean(selected);
    return (
        <div className="relative flex-shrink-0" style={{ width: nodeWidth, height: NODE_H }}>

            <Tooltip
                label={taskWarning ? `${title} · ${taskWarning}` : title}
                position="top"
                enterDelay={500}
                disabled={Boolean(rollbackWarning) || !taskWarning}
            >
                <div
                    role={clickable ? 'button' : undefined}
                    tabIndex={clickable ? 0 : undefined}
                    aria-pressed={clickable ? visuallySelected : undefined}
                    data-node-tone={isTemplatePreview ? undefined : tone}
                    data-node-status={status}
                    data-flow-node-id={nodeId}
                    data-post-completion-tasks={taskWarning ? 'true' : undefined}
                    aria-description={taskWarning}
                    className={`relative flex h-full w-full flex-col justify-center px-3 py-1.5 select-none transition-colors ${
                        isTemplatePreview
                            ? 'border border-solid rounded-full border-[color-mix(in_srgb,var(--codrive-v5-tag-icon-requirement)_10%,transparent)] bg-[color-mix(in_srgb,var(--codrive-v5-tag-icon-requirement)_10%,transparent)]'
                            : `mindmap-v5-node rounded-full ${clickable ? 'cursor-pointer' : 'cursor-default'}`
                    }`}
                    onClick={onClick}
                    onKeyDownCapture={onClick ? (e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); onClick(); } } : undefined}
                >
                    <div className={`flex items-center ${isTemplatePreview ? 'gap-1' : 'gap-1.5'}`}>
                        {status === 'terminated' && !isTemplatePreview ? (
                            <span className="mindmap-v5-node-stop">
                                <svg width="12" height="12" viewBox="0 0 12 12" fill="none" role="img" aria-label="已终止">
                                    <circle cx="6" cy="6" r="5" stroke="currentColor" />
                                    <rect x="4" y="4" width="4" height="4" rx=".5" fill="currentColor" />
                                </svg>
                                <span hidden data-flow-status-dot className="mindmap-v5-node-dot" />
                            </span>
                        ) : review ? (
                            <span className="flex size-4 shrink-0 items-center justify-center">
                                <RequirementReviewAiIcon />
                                <span hidden data-flow-status-dot className="mindmap-v5-node-dot" />
                            </span>
                        ) : appearance === 'schedule' && (status === 'pending' || status === 'done' || status === 'active') ? (
                            <ScheduleNodeStatusIcon status={status} />
                        ) : (
                            <span data-flow-status-dot className={`h-1.5 w-1.5 shrink-0 rounded-full ${isTemplatePreview ? 'bg-[var(--codrive-v5-tag-icon-requirement)]' : 'mindmap-v5-node-dot'}`} />
                        )}
                        <span
                            className={`whitespace-nowrap text-[12px] font-medium leading-[1.3] ${
                                isTemplatePreview
                                    ? 'text-[var(--codrive-v5-tag-icon-requirement)]'
                                    : 'mindmap-v5-node-title'
                            }`}
                        >
                            {title}
                        </span>
                    </div>
                </div>
            </Tooltip>
        </div>
    );
}

// ─── Terminal node ─────────────────────────────────────────────────────────────

function TerminalNode({ label, completed, appearance = 'default' }: { label: string; completed?: boolean; appearance?: MindMapViewProps['appearance'] }) {
    const isTemplatePreview = appearance === 'template-preview';
    return (
        <div
            className={`flex items-center justify-center gap-1 whitespace-nowrap flex-shrink-0 border border-solid text-[12px] font-medium leading-[1.3] ${
                isTemplatePreview
                    ? 'rounded-full border-[color-mix(in_srgb,var(--codrive-v5-tag-priority-p3)_10%,transparent)] bg-[color-mix(in_srgb,var(--codrive-v5-tag-priority-p3)_10%,transparent)] px-3 text-[var(--codrive-v5-tag-priority-p3)]'
                    : `rounded-full px-2 ${
                        completed
                            ? 'border-[var(--app-status-done-dot)] bg-[var(--app-status-completed-bg)] text-[var(--app-status-completed-text)]'
                            : 'border-[var(--app-border)] bg-[var(--app-surface)] text-[var(--app-text-muted)]'
                    }`
            }`}
            style={{ height: NODE_H, width: isTemplatePreview ? undefined : calcPhaseNodeWidth([{ id: '__terminal__', title: label }], {}, appearance) }}
        >
            <span className={isTemplatePreview ? 'h-1.5 w-1.5 shrink-0 rounded-full bg-[var(--codrive-v5-tag-priority-p3)]' : completed ? 'h-1.5 w-1.5 shrink-0 rounded-full bg-[var(--app-status-done-dot)]' : 'hidden'} />
            {label}
        </div>
    );
}

function ScheduleTerminalNode({ status }: { status: ScheduleTerminalStatus }) {
    const label = status === 'terminated' ? '已终止' : '已完成';
    return (
        <div
            className="mindmap-v5-node requirement-flow-terminal flex shrink-0 items-center gap-1.5 whitespace-nowrap rounded-full px-3"
            data-node-tone={status}
            data-node-status={status}
            role="img"
            aria-label={`流程终点：${status === 'pending' ? '未到达' : label}`}
            style={{ height: NODE_H }}
        >
            {status === 'terminated'
                ? <IconCircleXFilled size={14} className="shrink-0" aria-hidden="true" />
                : <ScheduleNodeStatusIcon status={status} />}
            <span className="mindmap-v5-node-title text-[12px] font-medium leading-[1.3]">{label}</span>
        </div>
    );
}

// ─── Phase group ──────────────────────────────────────────────────────────────

function PhaseGroup({
    phase,
    cardStates,
    onCardClick,
    selectedCardId,
    nodeWidth,
    hasIncoming,
    appearance,
}: {
    phase: PhaseData;
    cardStates: Record<string, WorkflowCardState>;
    onCardClick?: (card: CardItem) => void;
    selectedCardId?: string;
    nodeWidth: number;
    hasIncoming: boolean;
    appearance?: MindMapViewProps['appearance'];
}) {
    const { cards } = phase;

    return (
        <div className="flex flex-col items-center flex-shrink-0">
            {cards.length > 1 ? (
                <MultiBranch
                    cards={cards}
                    cardStates={cardStates}
                    onCardClick={onCardClick}
                    selectedCardId={selectedCardId}
                    nodeWidth={nodeWidth}
                    hasIncoming={hasIncoming}
                    appearance={appearance}
                />
            ) : cards.length === 1 ? (
                <SingleNode
                    card={cards[0]}
                    cardStates={cardStates}
                    onCardClick={onCardClick}
                    selectedCardId={selectedCardId}
                    nodeWidth={nodeWidth}
                    appearance={appearance}
                />
            ) : null}
        </div>
    );
}

// ─── Single-card phase ────────────────────────────────────────────────────────

function SingleNode({
    card,
    cardStates,
    onCardClick,
    selectedCardId,
    nodeWidth,
    appearance,
}: {
    card: CardItem;
    cardStates: Record<string, WorkflowCardState>;
    onCardClick?: (card: CardItem) => void;
    selectedCardId?: string;
    nodeWidth: number;
    appearance?: MindMapViewProps['appearance'];
}) {
    const status = cardStates[card.id]?.status ?? 'pending';
    const rollbackWarning = cardStates[card.id]?.rollbackMarkType === 'DEPENDENCY_CHANGED' && (cardStates[card.id]?.status ?? 'pending') !== 'done';
    return (
        <CardNode
            nodeId={card.id}
            title={card.title}
            status={status}
            rollbackWarning={rollbackWarning}
            hasPostCompletionTasks={cardStates[card.id]?.hasPostCompletionTasks}
            selected={card.id === selectedCardId}
            onClick={onCardClick ? () => onCardClick(card) : undefined}
            nodeWidth={nodeWidth}
            appearance={appearance}
            review={card.isReview}
        />
    );
}

// ─── Multi-card phase
//
// Connections enter/exit at the FIRST card's center line (firstCtr = NODE_H/2).
// The vertical trunk runs from firstCtr down to the last card's center.
// Every card (including the first) gets a horizontal stub from the trunk to the card.
// The outer horizontal connector also aligns at firstCtr via marginTop on the Connector.
//
//  incoming ── [entry stub] ─[trunk]─ [card stub i=0] ─ [card 0]
//                             │      ─ [card stub i=1] ─ [card 1]
//                             └──── ─ [card stub i=N] ─ [card N] ─ [right side mirror] ── outgoing
// ──────────────────────────────────────────────────────────────────────────────

function MultiBranch({
    cards,
    cardStates,
    onCardClick,
    selectedCardId,
    nodeWidth,
    hasIncoming,
    appearance,
}: {
    cards: CardItem[];
    cardStates: Record<string, WorkflowCardState>;
    onCardClick?: (card: CardItem) => void;
    selectedCardId?: string;
    nodeWidth: number;
    hasIncoming: boolean;
    appearance?: MindMapViewProps['appearance'];
}) {
    const branchWidth = appearance === 'default' || !appearance ? BRANCH_W : 16;
    const nodeGap = appearance === 'schedule' ? 12 : NODE_GAP;
    const totalH   = cards.length * NODE_H + (cards.length - 1) * nodeGap;
    const firstCtr = NODE_H / 2;              // y of first card center = connector alignment
    const lastCtr  = totalH - NODE_H / 2;    // y of last card center

    function Trunk({ side }: { side: 'left' | 'right' }) {
        const isLeft = side === 'left';
        if (appearance === 'schedule') {
            const width = branchWidth * 2 + 1;
            const trunkX = width / 2;
            const radius = 6;
            // Match the center of the existing 1.5px horizontal connectors.
            const top = firstCtr + .75;
            const bottom = lastCtr + .75;
            return (
                <svg className="mindmap-connector-branch" width={width} height={totalH} viewBox={`0 0 ${width} ${totalH}`} aria-hidden="true">
                    <g transform={isLeft ? undefined : `translate(${width} 0) scale(-1 1)`}>
                        <path d={`M0 ${top} H${width} M0 ${top} H${trunkX - radius} Q${trunkX} ${top} ${trunkX} ${top + radius} V${bottom - radius} Q${trunkX} ${bottom} ${trunkX + radius} ${bottom} H${width}`} />
                        {cards.slice(1, -1).map((card, index) => {
                            const y = (index + 1) * (NODE_H + nodeGap) + top;
                            return <path key={card.id} d={`M${trunkX} ${y - radius} Q${trunkX} ${y} ${trunkX + radius} ${y} H${width}`} />;
                        })}
                    </g>
                </svg>
            );
        }
        return (
            <div className="relative flex-shrink-0" style={{ width: branchWidth * 2 + 1, height: totalH }}>
                {/* Entry/exit stub: outer edge → trunk, at first card center */}
                <div
                    className="mindmap-connector-horizontal absolute h-px bg-[var(--app-border)]"
                    style={{
                        top: firstCtr,
                        left: isLeft ? 0 : branchWidth + 1,
                        width: branchWidth,
                    }}
                />
                {/* Vertical trunk: first card center → last card center */}
                <div
                    className="mindmap-connector-vertical absolute w-px bg-[var(--app-border)]"
                    style={{ left: branchWidth, top: firstCtr, height: lastCtr - firstCtr }}
                />
                {/* Per-card stubs: trunk → each card (ALL cards including i=0) */}
                {cards.map((_, i) => (
                    <div
                        key={i}
                        className="mindmap-connector-horizontal absolute h-px bg-[var(--app-border)]"
                        style={{
                            top: i * (NODE_H + nodeGap) + NODE_H / 2,
                            left: isLeft ? branchWidth + 1 : 0,
                            width: branchWidth,
                        }}
                    />
                ))}
            </div>
        );
    }

    return (
        <div className="flex items-start flex-shrink-0" style={{ height: totalH }}>
            {hasIncoming ? <Trunk side="left" /> : null}
            <div className="flex flex-col flex-shrink-0" style={{ gap: nodeGap }}>
                {cards.map((card) => {
                    const status = cardStates[card.id]?.status ?? 'pending';
                    const rollbackWarning = cardStates[card.id]?.rollbackMarkType === 'DEPENDENCY_CHANGED' && (cardStates[card.id]?.status ?? 'pending') !== 'done';
                    return (
                        <CardNode
                            nodeId={card.id}
                            key={card.id}
                            title={card.title}
                            status={status}
                            rollbackWarning={rollbackWarning}
                            hasPostCompletionTasks={cardStates[card.id]?.hasPostCompletionTasks}
                            selected={card.id === selectedCardId}
                            onClick={onCardClick ? () => onCardClick(card) : undefined}
                            nodeWidth={nodeWidth}
                            appearance={appearance}
                            review={card.isReview}
                        />
                    );
                })}
            </div>
            <Trunk side="right" />
        </div>
    );
}

// ─── Main view ────────────────────────────────────────────────────────────────

export function MindMapViewV5({
    phases,
    cardStates,
    onCardClick,
    selectedCardId,
    noBorder,
    schedule = false,
    scheduleTerminalStatus,
    contentScale = 1,
    loose = false,
    appearance = 'default',
}: MindMapViewProps) {
    const nodeAppearance = schedule ? 'schedule' : appearance;
    const phaseWidths = useMemo(
        () => new Map(phases.map(([key, phase]) => [key, calcPhaseNodeWidth(phase.cards, cardStates, nodeAppearance)])),
        [nodeAppearance, cardStates, phases],
    );
    const flowCompleted = useMemo(
        () => phases.some(([, phase]) => phase.cards.length > 0)
            && phases.every(([, phase]) => phase.cards.every((card) => {
                const status = cardStates[card.id]?.status ?? 'pending';
                return status === 'done' || status === 'skipped';
            })),
        [cardStates, phases],
    );

    if (phases.length === 0) {
        return (
            <div className={`flex h-32 items-center justify-center text-[var(--app-text-muted)] text-sm${noBorder ? '' : ' rounded-3xl border border-solid border-[var(--app-border)] bg-[var(--app-surface)]'}`}>
                暂无流程数据
            </div>
        );
    }

    /**
     * Horizontal connector between groups.
     * marginTop aligns the horizontal connector to each node's vertical center.
     */
    const connectorWidth = nodeAppearance === 'default' ? GAP_W : 16;
    const regionalSchedule = schedule && scheduleTerminalStatus !== undefined;
    const Connector = ({ reached = false }: { reached?: boolean }) => (
        <div
            className="mindmap-connector-horizontal flex-shrink-0 self-start h-px bg-[var(--app-border)]"
            data-flow-reached={reached || undefined}
            style={{ width: connectorWidth, marginTop: NODE_H / 2 }}
        />
    );

    const TerminalWrapper = ({ label, completed }: { label: string; completed?: boolean }) => (
        <div className="flex flex-col items-center flex-shrink-0">
            <TerminalNode label={label} completed={completed} appearance={appearance} />
        </div>
    );

    return (
        <div className={`min-w-0 overflow-visible ${appearance === 'template-preview' ? 'py-2' : 'py-0'}${noBorder ? '' : ' rounded-3xl border border-solid border-[var(--app-border)] bg-[var(--app-surface)] shadow-[0_10px_24px_var(--app-shadow-soft)]'}`}>
            <div className={schedule ? "flex w-max" : "flex w-max min-w-full justify-center"}>
                <div
                    className={`mindmap-v5-flow-content flex min-w-max items-start ${
                        appearance === 'template-preview' || noBorder ? 'px-0' : loose ? 'px-6' : 'px-3'
                    }`}
                    style={contentScale < 1 ? { zoom: contentScale } as React.CSSProperties : undefined}
                >
                    {phases.map(([key, phase], idx) => (
                        <div key={key} className="flex items-start">
                            {idx > 0 && <Connector reached={regionalSchedule && phase.cards.some(card => {
                                const status = cardStates[card.id]?.status;
                                return status === 'done' || status === 'active';
                            })} />}
                            <PhaseGroup
                                phase={phase}
                                cardStates={cardStates}
                                onCardClick={onCardClick}
                                selectedCardId={selectedCardId}
                                nodeWidth={phaseWidths.get(key) ?? NODE_CHROME_W}
                                hasIncoming={schedule || idx > 0}
                                appearance={nodeAppearance}
                            />
                        </div>
                    ))}

                    {!schedule && <><Connector /><TerminalWrapper label="完成" completed={flowCompleted} /></>}
                    {schedule && scheduleTerminalStatus && (
                        <><Connector reached={scheduleTerminalStatus === 'done'} /><ScheduleTerminalNode status={scheduleTerminalStatus} /></>
                    )}
                </div>
            </div>
        </div>
    );
}

export function ScaledMindMapViewV5(props: Omit<MindMapViewProps, 'contentScale'>) {
    const containerRef = useRef<HTMLDivElement>(null);
    const naturalWidthRef = useRef(0);
    const [contentScale, setContentScale] = useState(1);
    const [shouldMeasure, setShouldMeasure] = useState(true);
    const phaseSignature = useMemo(
        () => props.phases.map(([key, phase]) => `${key}:${phase.cards.map((card) => card.id).join(',')}`).join('|'),
        [props.phases],
    );

    const computeScale = (containerWidth: number, naturalWidth: number) => {
        const padding = mindMapHorizontalPadding(props.loose, props.appearance, props.noBorder);
        const available = containerWidth - padding;
        if (available <= 0 || naturalWidth <= 0) return 1;
        if (naturalWidth <= available) return 1;
        const fitScale = available / naturalWidth;
        const boostedScale = Math.min(1, fitScale * MINDMAP_SCALE_BOOST);
        return Math.max(MINDMAP_MIN_SCALE, boostedScale);
    };

    const applyScaleFromNaturalWidth = (naturalWidth: number) => {
        const container = containerRef.current;
        if (!container || naturalWidth <= 0) return;
        naturalWidthRef.current = naturalWidth;
        const nextScale = computeScale(container.clientWidth, naturalWidth);
        setContentScale((current) => (Math.abs(current - nextScale) < 0.001 ? current : nextScale));
    };

    useLayoutEffect(() => {
        naturalWidthRef.current = 0;
        setContentScale(1);
        setShouldMeasure(true);
    }, [phaseSignature, props.appearance, props.loose]);

    useLayoutEffect(() => {
        if (!shouldMeasure || !containerRef.current) return;
        setShouldMeasure(false);
        const content = containerRef.current.querySelector('.mindmap-v5-flow-content') as HTMLElement | null;
        if (!content) return;
        applyScaleFromNaturalWidth(content.offsetWidth);
    }, [shouldMeasure, props.appearance, props.loose]);

    useLayoutEffect(() => {
        const container = containerRef.current;
        if (!container) return undefined;

        const handleResize = () => {
            if (naturalWidthRef.current <= 0) {
                setShouldMeasure(true);
                return;
            }
            const nextScale = computeScale(container.clientWidth, naturalWidthRef.current);
            setContentScale((current) => (Math.abs(current - nextScale) < 0.001 ? current : nextScale));
        };

        const observer = new ResizeObserver(handleResize);
        observer.observe(container);
        return () => observer.disconnect();
    }, [phaseSignature, props.appearance, props.loose]);

    return (
        <div ref={containerRef} className="w-full min-w-0 overflow-x-auto overflow-y-hidden pb-2">
            <MindMapViewV5 {...props} contentScale={contentScale} />
        </div>
    );
}
