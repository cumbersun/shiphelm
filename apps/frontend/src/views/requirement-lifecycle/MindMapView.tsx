import { useMemo } from 'react';
import { Tooltip } from '@gate/gate-ui';
import { IconAlertTriangle } from '@/ui/icons';
import type { CardLifecycleStatus, WorkflowCardRole, WorkflowCardState } from '@/types/requirementWorkflow';
import { CARD_STATUS_MAP } from './constants';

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
}

interface PhaseData {
    title: string;
    cards: CardItem[];
    phaseOrder: number;
}

interface MindMapViewProps {
    phases: Array<[string, PhaseData]>;
    cardStates: Record<string, WorkflowCardState>;
    onCardClick?: (card: CardItem) => void;
    selectedCardId?: string;
    noBorder?: boolean;
    /** Scale applied to the innermost content div (.min-w-max) so the chart fits without scrolling. */
    contentScale?: number;
    /** Extra padding around the diagram (e.g. in drawer/embedded mode). */
    loose?: boolean;
    /** Compact pill flow used by the template preview. */
    appearance?: 'default' | 'template-preview';
}

/** Layout constants — change here for global spacing */
const MIN_NODE_W = 100; // minimum card node width (px)
const MAX_NODE_W = 200; // maximum card node width (px)
const NODE_H    = 28;  // card node height (px)
const NODE_GAP  = 8;   // vertical gap between stacked cards (px)
const BRANCH_W  = 10;  // horizontal stub width on each side of the trunk (px)
const GAP_W     = 8;   // horizontal connector width between phase groups (px)

// ─── Width calculation ────────────────────────────────────────────────────────

let _canvas: HTMLCanvasElement | null = null;
function measureTextWidth(text: string, fontSize: number): number {
    try {
        _canvas ??= document.createElement('canvas');
        const ctx = _canvas.getContext('2d');
        if (!ctx) return 0;
        ctx.font = `500 ${fontSize}px ui-sans-serif, system-ui, sans-serif`;
        // CJK characters render wider in browser fonts than canvas estimates; apply 1.2× buffer
        return ctx.measureText(text).width * 1.1;
    } catch {
        return 0;
    }
}

function calcNodeWidth(cards: CardItem[], appearance: MindMapViewProps['appearance']): number {
    const padding = appearance === 'template-preview' ? 34 : 32;
    const minWidth = appearance === 'template-preview' ? 0 : MIN_NODE_W;
    const maxWidth = appearance === 'template-preview' ? Number.POSITIVE_INFINITY : MAX_NODE_W;
    let maxRowW = 0;
    for (const card of cards) {
        maxRowW = Math.max(maxRowW, padding + measureTextWidth(card.title, 12));
    }
    return Math.round(Math.min(maxWidth, Math.max(minWidth, maxRowW)));
}

// ─── Card node ────────────────────────────────────────────────────────────────

function cardBg(status: CardLifecycleStatus): string {
    switch (status) {
        case 'done':    return 'bg-[var(--app-status-done-bg)]';
        case 'active':  return 'bg-[var(--app-status-active-bg)]';
        case 'skipped': return 'bg-[var(--app-surface-alt)]';
        default:        return 'bg-[var(--app-surface)]';
    }
}

function CardNode({
    title,
    status,
    rollbackWarning,
    onClick,
    selected,
    nodeWidth,
    appearance = 'default',
}: {
    title: string;
    status: CardLifecycleStatus;
    rollbackWarning?: boolean;
    onClick?: () => void;
    selected?: boolean;
    nodeWidth: number;
    appearance?: MindMapViewProps['appearance'];
}) {
    const meta = CARD_STATUS_MAP[status] ?? CARD_STATUS_MAP.pending;
    const clickable = Boolean(onClick);
    const isSkipped = status === 'skipped';
    const isTemplatePreview = appearance === 'template-preview';
    return (
        <div className="relative flex-shrink-0" style={{ width: nodeWidth, height: NODE_H }}>

            <Tooltip
                label={title}
                position="top"
                enterDelay={500}
                disabled={Boolean(rollbackWarning)}
            >
                <div
                    role={clickable ? 'button' : undefined}
                    tabIndex={clickable ? 0 : undefined}
                    className={`relative flex h-full w-full flex-col justify-center overflow-hidden border border-solid px-2.5 py-1.5 select-none outline-none transition-all focus-visible:border-[var(--app-accent)] focus-visible:shadow-[0_0_0_3px_color-mix(in_srgb,var(--app-accent)_15%,transparent)] ${isTemplatePreview ? 'rounded-full border-[color-mix(in_srgb,var(--codrive-v5-tag-icon-requirement)_10%,transparent)] bg-[color-mix(in_srgb,var(--codrive-v5-tag-icon-requirement)_10%,transparent)]' : `rounded-xl ${rollbackWarning ? 'bg-[color-mix(in_srgb,var(--app-warning)_8%,var(--app-surface))]' : cardBg(status)}`} ${
                        selected
                            ? 'border-2 border-solid border-[var(--app-accent)] shadow-[0_0_0_3px_color-mix(in_srgb,var(--app-accent)_15%,transparent)]'
                            : rollbackWarning
                              ? 'border-[var(--app-warning)]'
                              : isSkipped
                                ? 'border-dashed border-[var(--app-border)]'
                                : isTemplatePreview
                                  ? ''
                                  : 'border-[var(--app-border)]'
                    } ${clickable ? 'cursor-pointer hover:border-[var(--app-accent)] hover:shadow-[0_2px_8px_var(--app-shadow-soft)]' : 'cursor-default'}`}
                    onClick={onClick}
                    onKeyDown={onClick ? (e) => { if (e.key === 'Enter' || e.key === ' ') onClick(); } : undefined}
                >
                    <div className={`flex items-center min-w-0 ${isTemplatePreview ? 'gap-1' : 'gap-1.5'}`}>
                        <span className={`h-1.5 w-1.5 shrink-0 rounded-full ${isTemplatePreview ? 'bg-[var(--codrive-v5-tag-icon-requirement)]' : meta.dotClass}`} />
                        <span
                            className={`line-clamp-1 flex-1 text-[12px] font-medium leading-[1.3] min-w-0 ${
                                isTemplatePreview
                                    ? 'text-[var(--codrive-v5-tag-icon-requirement)]'
                                    : isSkipped
                                      ? 'text-[var(--app-text-muted)] line-through'
                                      : rollbackWarning
                                        ? 'text-[var(--app-warning)]'
                                        : 'text-[var(--app-text)]'
                            }`}
                        >
                            {title}
                        </span>
                        {rollbackWarning ? (
                            <IconAlertTriangle size={10} stroke={1.5} className="shrink-0 text-[var(--app-warning)]" aria-hidden />
                        ) : null}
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
                    : `rounded-xl px-4 ${
                        completed
                            ? 'border-[var(--app-success)] bg-[color-mix(in_srgb,var(--app-success)_12%,var(--app-surface))] text-[var(--app-success)]'
                            : 'border-[var(--app-border)] bg-[var(--app-surface-alt)] text-[var(--app-text-muted)]'
                    }`
            }`}
            style={{ height: NODE_H, minWidth: isTemplatePreview ? undefined : 56 }}
        >
            <span className={isTemplatePreview ? 'h-1.5 w-1.5 shrink-0 rounded-full bg-[var(--codrive-v5-tag-priority-p3)]' : 'hidden'} />
            {label}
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
            title={card.title}
            status={status}
            rollbackWarning={rollbackWarning}
            selected={card.id === selectedCardId}
            onClick={onCardClick ? () => onCardClick(card) : undefined}
            nodeWidth={nodeWidth}
            appearance={appearance}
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
    const branchWidth = appearance === 'template-preview' ? 16 : BRANCH_W;
    const totalH   = cards.length * NODE_H + (cards.length - 1) * NODE_GAP;
    const firstCtr = NODE_H / 2;              // y of first card center = connector alignment
    const lastCtr  = totalH - NODE_H / 2;    // y of last card center

    function Trunk({ side }: { side: 'left' | 'right' }) {
        const isLeft = side === 'left';
        return (
            <div className="relative flex-shrink-0" style={{ width: branchWidth * 2 + 1, height: totalH }}>
                {/* Entry/exit stub: outer edge → trunk, at first card center */}
                <div
                    className="absolute h-px bg-[var(--app-border)]"
                    style={{
                        top: firstCtr,
                        left: isLeft ? 0 : branchWidth + 1,
                        width: branchWidth,
                    }}
                />
                {/* Vertical trunk: first card center → last card center */}
                <div
                    className="absolute w-px bg-[var(--app-border)]"
                    style={{ left: branchWidth, top: firstCtr, height: lastCtr - firstCtr }}
                />
                {/* Per-card stubs: trunk → each card (ALL cards including i=0) */}
                {cards.map((_, i) => (
                    <div
                        key={i}
                        className="absolute h-px bg-[var(--app-border)]"
                        style={{
                            top: i * (NODE_H + NODE_GAP) + NODE_H / 2,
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
            <div className="flex flex-col flex-shrink-0" style={{ gap: NODE_GAP }}>
                {cards.map((card) => {
                    const status = cardStates[card.id]?.status ?? 'pending';
                    const rollbackWarning = cardStates[card.id]?.rollbackMarkType === 'DEPENDENCY_CHANGED' && (cardStates[card.id]?.status ?? 'pending') !== 'done';
                    return (
                        <CardNode
                            key={card.id}
                            title={card.title}
                            status={status}
                            rollbackWarning={rollbackWarning}
                            selected={card.id === selectedCardId}
                            onClick={onCardClick ? () => onCardClick(card) : undefined}
                            nodeWidth={nodeWidth}
                            appearance={appearance}
                        />
                    );
                })}
            </div>
            <Trunk side="right" />
        </div>
    );
}

// ─── Main view ────────────────────────────────────────────────────────────────

export function MindMapView({
    phases,
    cardStates,
    onCardClick,
    selectedCardId,
    noBorder,
    contentScale = 1,
    loose = false,
    appearance = 'default',
}: MindMapViewProps) {
    const phaseWidths = useMemo(
        () => new Map(phases.map(([key, phase]) => [key, calcNodeWidth(phase.cards, appearance)])),
        [appearance, phases]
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
    const connectorWidth = appearance === 'template-preview' ? 16 : GAP_W;
    const Connector = () => (
        <div
            className="flex-shrink-0 self-start h-px bg-[var(--app-border)]"
            style={{ width: connectorWidth, marginTop: NODE_H / 2 }}
        />
    );

    const TerminalWrapper = ({ label, completed }: { label: string; completed?: boolean }) => (
        <div className="flex flex-col items-center flex-shrink-0">
            <TerminalNode label={label} completed={completed} appearance={appearance} />
        </div>
    );

    return (
        <div className={`${contentScale < 1 ? 'overflow-hidden' : 'overflow-x-auto'} ${appearance === 'template-preview' ? 'py-2' : loose ? 'py-12' : 'py-4'}${noBorder ? '' : ' rounded-3xl border border-solid border-[var(--app-border)] bg-[var(--app-surface)] shadow-[0_10px_24px_var(--app-shadow-soft)]'}`}>
            <div className="flex">
                <div
                    className={`flex items-start min-w-max mx-auto ${appearance === 'template-preview' ? 'px-0' : loose ? 'px-12' : 'px-5'}`}
                    style={contentScale < 1 ? { zoom: contentScale } as React.CSSProperties : undefined}
                >
                    {phases.map(([key, phase], idx) => (
                        <div key={key} className="flex items-start">
                            {idx > 0 && <Connector />}
                            <PhaseGroup
                                phase={phase}
                                cardStates={cardStates}
                                onCardClick={onCardClick}
                                selectedCardId={selectedCardId}
                                nodeWidth={phaseWidths.get(key) ?? MIN_NODE_W}
                                hasIncoming={idx > 0}
                                appearance={appearance}
                            />
                        </div>
                    ))}

                    <Connector />
                    <TerminalWrapper label="完成" completed={flowCompleted} />
                </div>
            </div>
        </div>
    );
}
