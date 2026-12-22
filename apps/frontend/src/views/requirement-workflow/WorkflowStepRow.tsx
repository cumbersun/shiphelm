import type { StepActivity } from './workflowActivity';
import { useEffect, useRef, useState } from 'react';
import { PopupMenu } from '@/ui';
import { IconDotsVertical, IconRefresh, IconPlus, IconStack2 } from '@/ui/icons';
import { Tooltip } from '@gate/gate-ui';
import { APP_OVERLAY_Z_INDEX } from '@/ui/overlayZIndex';
import type { RuntimeNode, RuntimeStep } from './runtimeApi';

export function WorkflowStepRow({ node, status, allowLockedPreview, selected, onSelect, onReprocess, busy, onCreate, onConversations, conversationCount, onRestart, onHistory, activity }: { activity?: StepActivity; node: RuntimeNode; status: RuntimeStep['status']; allowLockedPreview?: boolean; selected: boolean; onSelect: () => void; onReprocess?: () => void; busy?: boolean; onCreate?: () => void; onConversations?: () => void; conversationCount?: number; onRestart?: () => void; onHistory?: () => void }) {
    const [menu, setMenu] = useState(false);
    const [preview, setPreview] = useState(false);
    const timer = useRef<ReturnType<typeof setTimeout>>();
    const clearTimer = () => { clearTimeout(timer.current); timer.current = undefined; };
    const close = () => { clearTimer(); setPreview(false); };
    const open = () => { clearTimer(); if (menu) return; timer.current = setTimeout(() => setPreview(true), 400); };
    const leave = () => { clearTimer(); timer.current = setTimeout(() => setPreview(false), 120); };
    useEffect(() => () => clearTimer(), []);
    useEffect(() => {
        if (!preview) return;
        const escape = (event: KeyboardEvent) => { if (event.key === 'Escape') { event.stopPropagation(); close(); } };
        window.addEventListener('keydown', escape, true);
        window.addEventListener('scroll', close, true);
        return () => { window.removeEventListener('keydown', escape, true); window.removeEventListener('scroll', close, true); };
    }, [preview]);
    const hasMenu = !!(onReprocess || onRestart || onHistory || onConversations);
    const actionCount = Number(hasMenu) + Number(!!onCreate);
    const locked = status === 'LOCKED' && !allowLockedPreview;
    const statusLabel = status === 'CONFIRMED' ? '已完成' : status === 'READY' ? '待确认' : '未开始';
    const category = node.type === 'competitive-research' ? '竞品调研' : node.type === 'human-check' ? '人工确认' : node.type === 'condition' ? '条件判断' : node.nodeCategory === 'REVIEW' ? '表单检查' : node.nodeCategory === 'EXECUTION' ? '业务执行' : undefined;
    const outputs = node.outputs?.map(output => output.name).filter(Boolean).join('、');
    return <div className="wf-step-row" data-sidebar-glide-row data-menu-open={menu || undefined} data-has-menu={hasMenu || undefined} style={{ '--wf-node-actions-width': `${actionCount * 28 + 4}px` } as import('react').CSSProperties}><Tooltip opened={preview && !menu} position="right-start" offset={8} floatingStrategy="fixed" withinPortal withArrow={false} withClose={false}
        events={{ hover: false, focus: false, touch: false }} zIndex={APP_OVERLAY_Z_INDEX.globalNavigation}
        classNames={{ tooltip: 'cli-conversation-preview wf-step-preview-card' }} onMouseEnterTooltip={clearTimer} onMouseLeaveTooltip={leave}
        label={<><strong className="cli-conversation-preview-title">{node.name}</strong>
            <div className="cli-conversation-preview-line">状态：{statusLabel}</div>
            {activity?.unread && !selected && <div className="wf-step-preview-hint">有新结果，点击节点查看</div>}
            {activity?.summary && <div className="cli-conversation-preview-line">会话：{activity.summary}</div>}
            {category && <div className="cli-conversation-preview-line">类型：{category}</div>}
            {node.description?.trim() && <p className="wf-step-preview-description">{node.description}</p>}
            {outputs && <div className="cli-conversation-preview-line">产物：{outputs}</div>}
            {locked && <div className="wf-step-preview-hint">完成前序节点后可进入</div>}
        </>}>
        <span className="wf-step-preview" tabIndex={locked ? 0 : undefined} aria-label={locked ? `${node.name}，未开始` : undefined}
            onMouseEnter={open} onMouseLeave={leave} onFocus={open} onBlur={close}>
            <button className="wf-step" type="button" disabled={locked} aria-current={selected ? 'step' : undefined} onClick={() => { close(); onSelect(); }}>
                <span className="wf-step-dot" data-executing={activity?.running || undefined} data-status={status === 'CONFIRMED' ? 'confirmed' : status === 'READY' ? 'waiting' : 'idle'} role="img" aria-label={[statusLabel, activity?.summary].filter(Boolean).join('，')} />
                <span className="wf-step-label">{node.name}</span>
                {activity?.unread && !selected && <span className="wf-step-unread" role="img" aria-label="有新结果" />}
            </button>
        </span>
    </Tooltip>
        <div className="wf-step-actions" onMouseEnter={close} onFocus={close}>
        {onCreate && <Tooltip label="新建会话" position="right" withinPortal withClose={false} zIndex={APP_OVERLAY_Z_INDEX.globalNavigation}><button type="button" className="wf-step-create" aria-label={`${node.name}新建会话`} disabled={busy} onClick={onCreate}><IconPlus size={14} /></button></Tooltip>}
        {hasMenu && <PopupMenu open={menu} onOpenChange={value => { close(); setMenu(value); }}>
            <PopupMenu.Trigger><button type="button" className={`wf-step-more${onConversations ? ' wf-step-count' : ''}`} aria-label={`${node.name}的更多操作`} disabled={busy} onMouseEnter={close} onFocus={close}>{onConversations && <span>{conversationCount}</span>}<IconDotsVertical size={14} stroke={1.5} aria-hidden /></button></PopupMenu.Trigger>
            <PopupMenu.Content side="right" align="start" size="sm" aria-label="节点操作" styles={{ content: { zIndex: APP_OVERLAY_Z_INDEX.globalNavigation } }} menu={[
                ...(onReprocess ? [{ key: 'reprocess', label: '重新处理此节点', icon: <IconRefresh size={14} />, disabled: busy, onClick: onReprocess }] : []),
                ...(onRestart ? [{ key: 'restart', label: '从头开始', icon: <IconRefresh size={14} />, disabled: busy, onClick: onRestart }] : []),
                ...((onConversations || onHistory) ? [{ key: 'history', label: '会话记录', icon: <IconStack2 size={14} />, onClick: onConversations || onHistory }] : []),
            ]} />
        </PopupMenu>}
        </div>
    </div>;
}
