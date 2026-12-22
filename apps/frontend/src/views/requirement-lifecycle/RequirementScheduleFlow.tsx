import { useLayoutEffect, useMemo, useRef, useState, type ComponentProps } from 'react';
import type { RequirementWorkflowStatus } from '@/types/requirementWorkflow';
import { MindMapViewV5 } from './MindMapViewV5';
import './requirementDetailSchedule.css';
import { Tooltip } from '@gate/gate-ui';

type Props = Omit<ComponentProps<typeof MindMapViewV5>, 'contentScale' | 'schedule' | 'scheduleTerminalStatus'> & {
    showAll?: boolean;
    regionalStatus?: RequirementWorkflowStatus;
};

/** Preserve the product's node renderer and graph; only the viewport and selection link are new. */
export function RequirementScheduleFlow({ showAll = false, regionalStatus, ...props }: Props) {
    const root = useRef<HTMLDivElement>(null);
    const viewport = useRef<HTMLDivElement>(null);
    const [edges, setEdges] = useState({ before: false, after: false });
    const [pointer, setPointer] = useState({ x: 0, visible: false, animate: false, color: 'var(--color-text-text-tertiary)' });
    const terminated = regionalStatus === 'terminated';
    const cardStates = useMemo(() => terminated
        ? Object.fromEntries(Object.entries(props.cardStates).map(([id, card]) => [id,
            card.status === 'active' || card.status === 'terminated' ? { ...card, status: 'pending' as const } : card,
        ]))
        : props.cardStates, [terminated, props.cardStates]);
    const flowCompleted = props.phases.some(([, phase]) => phase.cards.length > 0)
        && props.phases.every(([, phase]) => phase.cards.every(card => ['done', 'skipped'].includes(cardStates[card.id]?.status)));
    const terminalStatus = regionalStatus === 'completed' ? 'done'
        : regionalStatus && !terminated ? 'pending' : undefined;

    useLayoutEffect(() => {
        const clip = viewport.current;
        const container = root.current;
        if (!clip || !container) return;
        const measure = (animate = true) => {
            setEdges({ before: Math.abs(clip.scrollLeft) > 1, after: Math.abs(clip.scrollLeft) + clip.clientWidth < clip.scrollWidth - 1 });
            const node = clip.querySelector<HTMLElement>('[aria-pressed="true"]');
            if (!node || showAll) {
                setPointer(previous => ({ ...previous, visible: false }));
                return;
            }
            const box = node.getBoundingClientRect();
            const bounds = clip.getBoundingClientRect();
            const center = box.left + box.width / 2;
            const dot = node.querySelector<HTMLElement>('[data-flow-status-dot]');
            // The node renderer also exposes the underlying status color for AI review icons.
            const color = dot ? getComputedStyle(dot).backgroundColor : 'var(--color-brand-primary, #1e5efe)';
            setPointer(previous => ({ x: center - container.getBoundingClientRect().left, color, animate: previous.visible && animate,
                visible: box.width > 0 && center >= bounds.left && center <= bounds.right }));
        };
        measure();
        const observer = new ResizeObserver(() => measure());
        // A fitted flow moves when its container widens, even if the viewport size stays the same.
        observer.observe(container);
        observer.observe(clip);
        if (clip.firstElementChild) observer.observe(clip.firstElementChild);
        const onScroll = () => measure(false);
        clip.addEventListener('scroll', onScroll, { passive: true });
        return () => { observer.disconnect(); clip.removeEventListener('scroll', onScroll); };
    }, [props.phases, cardStates, props.selectedCardId, showAll]);

    useLayoutEffect(() => {
        const clip = viewport.current;
        const node = clip?.querySelector<HTMLElement>('[aria-pressed="true"]');
        if (!clip || !node || showAll) return;
        const box = node.getBoundingClientRect();
        const bounds = clip.getBoundingClientRect();
        if (box.left < bounds.left || box.right > bounds.right) {
            clip.scrollTo({ left: clip.scrollLeft + box.left - bounds.left - (bounds.width - box.width) / 2,
                behavior: window.matchMedia('(prefers-reduced-motion: reduce)').matches ? 'auto' : 'smooth' });
        }
    }, [props.selectedCardId, showAll]);

    const scroll = (direction: number) => {
        const clip = viewport.current;
        if (!clip) return;
        const writingDirection = getComputedStyle(clip).direction === 'rtl' ? -1 : 1;
        const bounds = clip.getBoundingClientRect();
        const current = Math.abs(clip.scrollLeft);
        const max = Math.max(0, clip.scrollWidth - clip.clientWidth);
        const desired = current + direction * Math.max(160, clip.clientWidth * .7);
        const anchors = Array.from(clip.querySelectorAll<HTMLElement>('[data-flow-node-id]')).map(node => {
            const box = node.getBoundingClientRect();
            const offset = writingDirection === 1 ? box.left - bounds.left : bounds.right - box.right;
            return Math.max(0, Math.min(max, current + offset));
        }).concat([0, max]).filter(offset => direction * (offset - current) > 1);
        const target = anchors.sort((a, b) => Math.abs(a - desired) - Math.abs(b - desired))[0];
        if (target == null) return;
        clip.scrollTo({ left: writingDirection * target,
            behavior: window.matchMedia('(prefers-reduced-motion: reduce)').matches ? 'auto' : 'smooth' });
    };
    return (
        <div ref={root} className="requirement-schedule-flow" data-regional-suspended={regionalStatus === 'suspended'}>
            <div className="requirement-schedule-track">
                <div className="requirement-flow-edge" data-hidden={edges.before} data-flow-reached={terminalStatus ? true : undefined}>
                    <span className="requirement-flow-endpoint" role="img" aria-label="开始" title="开始" />
                    {edges.before && <Tooltip label="向前浏览流程"><button type="button" aria-label="向前浏览流程" onClick={() => scroll(-1)}>
                        <svg width="16" height="16" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="m10.5 3-5 5 5 5" stroke="currentColor" strokeWidth="1.75" strokeLinecap="round" strokeLinejoin="round" /></svg>
                    </button></Tooltip>}
                </div>
                <div ref={viewport} className="requirement-flow-viewport" tabIndex={0} role="region" aria-label="需求流程，可左右浏览">
                    {/* Keep the compact size of the previous fitted flow, including parallel connectors. */}
                    <MindMapViewV5 {...props} cardStates={cardStates} noBorder schedule scheduleTerminalStatus={terminalStatus} contentScale={0.9} />
                </div>
                <div className="requirement-flow-edge requirement-flow-edge-end" data-hidden={edges.after} data-regional-terminal={Boolean(terminalStatus)}>
                    {!terminalStatus && <span className="requirement-flow-endpoint" data-completed={flowCompleted} role="img" aria-label="结束" title={flowCompleted ? '流程已完成' : '结束'} />}
                    {edges.after && <Tooltip label="向后浏览流程"><button type="button" aria-label="向后浏览流程" onClick={() => scroll(1)}>
                        <svg width="16" height="16" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="m5.5 3 5 5-5 5" stroke="currentColor" strokeWidth="1.75" strokeLinecap="round" strokeLinejoin="round" /></svg>
                    </button></Tooltip>}
                </div>
            </div>
            <div className="requirement-flow-divider" aria-hidden="true">
                <svg className="requirement-flow-pointer" width="10" height="20" viewBox="0 0 10 20"
                    style={{ left: pointer.x, color: pointer.color, opacity: pointer.visible ? 1 : 0, transition: pointer.animate ? undefined : 'none' }}>
                    <path d="M5 20V5" /><circle cx="5" cy="3.5" r="2.5" />
                </svg>
            </div>
        </div>
    );
}
