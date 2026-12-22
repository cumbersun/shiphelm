import { type ReactNode } from 'react';
import { useListCollapsedGroups } from './useListCollapsedGroups';
import type { BoardCard, BoardColumn, BoardStatus } from '@/api/workbenchApi';
import type { LifecycleUser } from '@/api/requirementApi';
import { Tooltip } from '@gate/gate-ui';
import { MANAGEMENT_TOOLBAR_BUTTON_CLASS_NAME } from '@/components/advanced-entity/managementListStyles';
import { WorkbenchExpandIcon } from './WorkbenchExpandIcon';
import { IconChevronDown, IconSparkles } from '@/ui/icons';
import { taskProgressStatusLabel, taskProgressTone } from '@/utils/taskProgressPresentation';
import { workbenchCardProgress } from './workbenchProgressPresentation';
import { ListNumberCell } from '@/components/advanced-entity/ListNumberCell';
import { EmptyState } from '@/ui/EmptyState';
import { Tag } from '@/ui/Tag';
import { RequirementDocumentIcon } from '@/views/requirement-lifecycle/RequirementDocumentIcon';
import { SidebarMenuItemIcon } from '@/components/sidebar/SidebarMenuItemIcon';
import { RequirementPriorityValue } from '@/views/requirement-lifecycle/RequirementFieldValue';
import { BOARD_COLUMNS, isWorkbenchCardOverdue } from './boardModel';
import { aiReview, cardKey, itemNumber, today, type SaveSchedule } from './workbenchViewModel';
import { ItemRank, ItemType, OwnerField, ScheduleField, type SaveAssignees } from './WorkbenchViewFields';

function ListAdvice({ card }: { card: BoardCard }) {
    const progress = workbenchCardProgress(card);
    if (!progress) return null;
    const invalid = card.kind === 'bug' && progress.calculationState !== 'VALID';
    const label = invalid ? progress.calculationState === 'DATA_ERROR' ? '判断信息异常' : '正在更新判断' : taskProgressStatusLabel(progress);
    const tone = taskProgressTone(invalid ? 'NONE' : progress.urgency);
    return <span className="wbv-advice" style={{ backgroundColor: tone.stripBackground, color: tone.color }} title={[label, !invalid && progress.actionText, !invalid && progress.reasonText].filter(Boolean).join(' · ')}>
        <span style={{ color: tone.color }}><IconSparkles size={13} /> {label}</span>
        {!invalid && <span className="wbv-advice-detail"> · {progress.actionText || (card.kind === 'task' ? '按计划推进' : '')}</span>}
        {progress.calculationState === 'WAITING_AI_RESULT' && <span> · 更新中</span>}
    </span>;
}

function Fold({ title, status, count, children, onOpen, requirementNo, open, onToggle, icon = <RequirementDocumentIcon /> }: { open: boolean; onToggle: () => void; icon?: ReactNode; requirementNo?: string; title: string; status?: string; count: number; children: ReactNode; onOpen?: () => void }) {
    return <section className={status ? 'wbv-section' : 'wbv-group'}>
        {onOpen ? <div className="wbv-fold-button">
            <button className="wbv-group-toggle" onClick={onToggle} aria-expanded={open} aria-label={`${open ? '收起' : '展开'}${title}`}>
                <IconChevronDown size={13} className={open ? '' : 'wbv-closed-arrow'} />
            </button>
            {icon}
            <button className="wbv-group-title wbv-clip" title={title} onClick={onOpen}>{title}</button>
            {requirementNo && <span className="wbv-requirement-number">
                <ListNumberCell value={requirementNo} entityLabel="需求" />
            </span>}
            <Tag variant="status" tone="muted" className="wbv-group-tag">{count}</Tag>
        </div> : <button className="wbv-fold-button" onClick={onToggle} aria-expanded={open}>
            <IconChevronDown size={13} className={open ? '' : 'wbv-closed-arrow'} />
            {status ? <i className="wbv-dot" data-status={status} /> : icon}
            <span className="wbv-clip">{title}</span><small>{count}</small>{status === 'completed' && <small title="最近 7 天完成的工作项，不代表整个需求已完成">近 7 天</small>}
        </button>}
        <div className="wbv-fold" data-open={open} {...(!open ? { inert: '' } : {})}><div>{children}</div></div>
    </section>;
}

export function WorkbenchListView({ columns, users, userId, onOpen, saveSchedule, saveOwners, busy, onOpenRequirement, toolbar, readOnly = false }: {
    userId?: string;
    toolbar?: ReactNode; readOnly?: boolean;
    columns: BoardColumn[]; users: LifecycleUser[]; onOpen: (card: BoardCard) => void;
    onOpenRequirement: (id: string, title: string, status: BoardStatus) => void;
    saveSchedule: SaveSchedule; saveOwners: SaveAssignees; busy: boolean;
}) {
    const [closed, setClosed] = useListCollapsedGroups(userId);
    const groupKey = (status: BoardStatus, group: BoardColumn['groups'][number]) => `${status}:${group.requirementId || group.kind || group.requirementTitle}`;
    const keys = columns.flatMap(column => [column.status, ...column.groups.map(group => groupKey(column.status, group))]);
    const allClosed = keys.length > 0 && keys.every(key => closed.has(key));
    function toggle(key: string) {
        setClosed(previous => { const next = new Set(previous); if (next.has(key)) next.delete(key); else next.add(key); return next; });
    }
    return <>
        <div className="wbv-view-tools" role="group" aria-label="列表工具栏">
            {toolbar}<div className="wbv-spacer" />
            <Tooltip label={allClosed ? '一键展开' : '一键收起'} position="top" events={{ hover: true, focus: true, touch: false }}>
                <button type="button" className={`${MANAGEMENT_TOOLBAR_BUTTON_CLASS_NAME} workbench-collapse-button`}
                    aria-label={allClosed ? '一键展开' : '一键收起'} aria-expanded={!allClosed} disabled={readOnly}
                    onClick={() => setClosed(previous => {
                        const next = new Set(previous);
                        keys.forEach(key => { if (allClosed) next.delete(key); else next.add(key); });
                        return next;
                    })}>
                    <WorkbenchExpandIcon size={14} collapsed={allClosed} />
                </button>
            </Tooltip>
        </div>
        <div className="wbv-list" aria-label="事项列表" {...(readOnly ? { inert: '' } : {})}>
        <div className="wbv-row wbv-head"><span>标题</span><span>优先级</span><span>负责人</span><span>排期 / 阶段</span><span className="wbv-wide-ai">AI 建议</span><span className="wbv-number-heading">编号</span></div>
        {columns.map(column => <Fold open={!closed.has(column.status)} onToggle={() => toggle(column.status)} key={column.status} title={BOARD_COLUMNS.find(c => c.status === column.status)!.label} status={column.status} count={column.count}>
            {column.groups.map(group => <Fold open={!closed.has(groupKey(column.status, group))} onToggle={() => toggle(groupKey(column.status, group))} key={group.requirementId || group.kind || group.requirementTitle} title={group.requirementTitle || '未关联需求'} count={group.cards.length}
                icon={group.kind === 'production_bug' || group.kind === 'unlinked_bug'
                    ? <span className="wbv-type" data-bug><SidebarMenuItemIcon itemKey="/project-space/bugs" fallback={null} /></span> : <RequirementDocumentIcon />}
                requirementNo={group.cards.find(card => card.parentRequirementId === group.requirementId && card.parentRequirementNo)?.parentRequirementNo}
                onOpen={group.requirementId && group.source !== 'independent' && group.kind !== 'production_bug' && group.kind !== 'unlinked_bug'
                    ? () => onOpenRequirement(group.requirementId!, group.requirementTitle, column.status) : undefined}>
                {group.cards.map(card => {
                    const priority = card.priority;
                    return <div className="wbv-row" key={cardKey(card)} onClick={e => { if (!(e.target as HTMLElement).closest('button,[role="dialog"]')) onOpen(card); }}>
                        <button className="wbv-title" onClick={() => onOpen(card)} title={card.title}>
                            <ItemType card={card} /><ItemRank card={card} />
                            <span className="wbv-title-text"><span className="wbv-clip">{card.title || '未命名工作项'}</span>
                            </span>{!aiReview(card) && isWorkbenchCardOverdue(card, today()) && <small className="wbv-overdue">已超期</small>}
                        </button>
                        {priority === 'P0' || priority === 'P1' || priority === 'P2' || priority === 'P3'
                            ? <RequirementPriorityValue priority={priority} /> : <span className="wbv-number">{priority || '—'}</span>}
                        <OwnerField card={card} users={users} save={saveOwners} disabled={busy} />
                        <ScheduleField card={card} save={saveSchedule} disabled={busy} />
                        <span className="wbv-wide-ai wbv-clip"><ListAdvice card={card} /></span>
                        <div className="wbv-number-cell"><ListNumberCell value={itemNumber(card)} entityLabel="工作项" /></div>
                    </div>;
                })}
            </Fold>)}{!column.groups.length && <EmptyState variant="compact" className="px-6" />}
        </Fold>)}
    </div></>;
}
