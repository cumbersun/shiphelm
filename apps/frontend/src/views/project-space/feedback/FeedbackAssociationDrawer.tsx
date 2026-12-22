import { useEffect, useState } from 'react';
import { useInfiniteQuery, useQueries } from '@tanstack/react-query';
import { Alert, Avatar, Button, Checkbox, Input, Tabs, Tooltip } from '@gate/gate-ui';
import { Search } from 'lucide-react';
import type { FeedbackDetail } from '@/api/feedbackApi';
import { searchQueryPlatform } from '@/api/queryPlatformApi';
import { useAllUsersQuery } from '@/api/requirementApi';
import { fetchBugDetail } from '@/api/bugApi';
import { RightDrawer } from '@/ui/RightDrawer';
import { EmptyState } from '@/ui/EmptyState';
import { PreviewCloseButton } from '@/ui/PreviewCloseButton';
import { Tag } from '@/ui/Tag';
import { ConcentricRing } from '@/ui/ConcentricRing';
import { resolveBugStatusLabel } from '@/types/bug';
import { BugCreateModal } from '@/views/project-space/bugs/BugCreateModal';
import { CreateRequirementPage } from '@/views/requirement-create/CreateRequirementPage';
import { resolveFeedbackRequirementStatus } from './feedbackRequirementStatus';
import { BUG_STATUS_LABELS } from '@/components/advanced-entity/entityListTagModel';
import styles from './FeedbackAssociationDrawer.module.css';

export type FeedbackLinkChanges = { addIds: string[]; removeIds: string[] };
type AssociationRow = { id: string; number?: string; title: string; status?: string; statusDisplay?: string; assignees: string[] };

export function FeedbackAssociationDrawer({ detail, targetType, currentUserId, disabled, error, pending, hasConflict, onClose, onConfirm, onReviewVersion, onCreated, onRequirementCreated, onReviewCreateVersion }: {
    targetType: 'requirement' | 'bug'; onRequirementCreated: () => void;
    detail: FeedbackDetail; currentUserId: string; disabled: boolean; error: string; pending: boolean; hasConflict: boolean;
    onClose: () => void; onConfirm: (changes: FeedbackLinkChanges, onTargetRejected: (id: string) => void) => Promise<boolean>;
    onReviewVersion: () => void; onCreated: (detail: FeedbackDetail) => void; onReviewCreateVersion: () => Promise<void>;
}) {
    const label = targetType === 'requirement' ? '需求' : 'Bug';
    const [mode, setMode] = useState('existing');
    const [newVisited, setNewVisited] = useState(false);
    const [createBusy, setCreateBusy] = useState(false);
    const [confirming, setConfirming] = useState(false);
    const [search, setSearch] = useState('');
    const [keyword, setKeyword] = useState('');
    // Store only explicit selections, so a version review preserves links changed by another user.
    const [changes, setChanges] = useState<Record<string, boolean>>({});
    const users = useAllUsersQuery({ status: 'ACTIVE', spaceId: detail.spaceId });
    const people = new Map<string, { username: string; avatarUrl?: string }>((users.data ?? []).map((person) => [person.id, person]));
    useEffect(() => { const timer = window.setTimeout(() => setKeyword(search.trim()), 300); return () => window.clearTimeout(timer); }, [search]);
    const candidates = useInfiniteQuery({
        queryKey: ['feedback-association-candidates', currentUserId, detail.id, detail.spaceId, targetType, keyword],
        enabled: mode === 'existing', initialPageParam: { page: 1, cursor: undefined as string | undefined },
        queryFn: ({ pageParam }) => searchQueryPlatform({ entity: targetType, feedbackId: detail.id, spaceId: detail.spaceId, ...(pageParam.cursor ? { cursor: pageParam.cursor } : { page: pageParam.page }), pageSize: 30,
            // The requirement title field searches both title and requirement number.
            filter: keyword ? targetType === 'requirement' ? { field: 'title', operator: 'contains', value: keyword } : { logic: 'or', children: [{ field: 'title', operator: 'contains', value: keyword }, { field: 'bug_no', operator: 'contains', value: keyword }] } : { logic: 'and', children: [] } }),
        getNextPageParam: (last, pages) => last.pagination.hasMore ? { page: (last.pagination.page ?? pages.length) + 1, cursor: last.pagination.nextCursor } : undefined,
        retry: false, gcTime: 0,
    });
    const linked = detail.links.filter((link) => link.targetType === targetType);
    // Linked Bugs can be older than the candidate page. Read their current
    // assignees independently instead of replacing them with an empty roster.
    const readableBugs = linked.filter((link) => targetType === 'bug' && link.canOpen);
    const linkedBugs = useQueries({ queries: readableBugs.map((link) => ({
        queryKey: ['feedback-association-bug', currentUserId, detail.spaceId, link.targetId],
        queryFn: () => fetchBugDetail(link.targetId), enabled: mode === 'existing', retry: false,
    })) });
    const linkedAssignees = new Map(readableBugs.flatMap((link, index) => {
        const target = linkedBugs[index].data;
        return target ? [[link.targetId, target.assignees ?? []] as const] : [];
    }));
    for (const assignees of linkedAssignees.values()) for (const person of assignees) {
        people.set(person.userId, { username: person.userName, avatarUrl: person.avatarUrl });
    }
    const linkedIds = new Set(linked.map((link) => link.targetId));
    const deltas = { addIds: Object.keys(changes).filter((id) => changes[id] && !linkedIds.has(id)), removeIds: Object.keys(changes).filter((id) => !changes[id] && linkedIds.has(id)) };
    const savedRows: AssociationRow[] = [];
    for (const link of linked) {
        if (keyword && (!link.canOpen || !`${link.number ?? ''} ${link.title ?? ''}`.toLowerCase().includes(keyword.toLowerCase()))) continue;
        // Removing this feedback's existing relation does not require opening
        // the target; deleted or inaccessible targets must remain removable.
        savedRows.push({ id: link.targetId, number: link.canOpen ? link.number : undefined, title: link.canOpen ? link.title ?? label : '暂无访问权限', status: link.canOpen ? link.status : undefined, assignees: linkedAssignees.get(link.targetId)?.map((person) => person.userId) ?? [] });
    }
    const rows = new Map<string, AssociationRow>();
    const pages = candidates.isRefetchError ? [] : candidates.data?.pages ?? [];
    for (const page of pages) for (const item of page.items) {
        const id = String(item.id);
        if (linkedIds.has(id)) continue;
        const number = targetType === 'requirement' ? item.requirementNo ?? item.requirement_no : item.bugNo;
        const rawStatus = String(item.status ?? '');
        rows.set(id, { id, number: number ? String(number) : undefined, title: String(item.title ?? label), status: targetType === 'requirement' ? rawStatus : page.dicts?.status?.[rawStatus] ?? resolveBugStatusLabel(rawStatus), statusDisplay: String(item.statusText ?? item.status_text ?? page.dicts?.status?.[rawStatus] ?? ''),
            assignees: Array.isArray(item.assigneeUserIds) ? item.assigneeUserIds.map(String) : [] });
    }
    const locked = confirming || createBusy;
    const renderRow = (row: AssociationRow) => <div key={row.id} className={styles.row}>
        <Checkbox aria-label={`选择${targetType === 'bug' ? ' Bug' : label} ${row.number ?? row.title}`} checked={changes[row.id] ?? linkedIds.has(row.id)} disabled={disabled || locked} onChange={(event) => { const checked = event.currentTarget.checked; setChanges((previous) => ({ ...previous, [row.id]: checked })); }} />
        {row.number ? <Tag tone="muted" variant="status">{row.number}</Tag> : null}<span className={styles.title} title={row.title}>{row.title}</span>
        <span className={styles.people}>{row.assignees.map((id) => <Tooltip key={id} label={people.get(id)?.username ?? id} zIndex={1100}><Avatar rounded size={16} name={people.get(id)?.username ?? id} src={people.get(id)?.avatarUrl || null} /></Tooltip>)}</span>
        {row.status ? <Tag tone={targetType === 'requirement' ? resolveFeedbackRequirementStatus(row.status, row.statusDisplay).tone : Object.values(BUG_STATUS_LABELS).find((item) => item.label === resolveBugStatusLabel(row.status))?.tone ?? 'muted'} variant="status">{targetType === 'requirement' ? resolveFeedbackRequirementStatus(row.status, row.statusDisplay).label : resolveBugStatusLabel(row.status)}</Tag> : null}
    </div>;
    const close = () => { if (!locked) onClose(); };
    const confirm = async () => {
        if (locked || hasConflict || (disabled && !pending)) return;
        setConfirming(true);
        try {
            const saved = await onConfirm(deltas, (id) => {
                setChanges((previous) => {
                    const next = { ...previous };
                    delete next[id];
                    return next;
                });
                void candidates.refetch();
            });
            if (saved) onClose();
        }
        finally { setConfirming(false); }
    };
    return <RightDrawer open onOpenChange={(open) => { if (!open) close(); }} width="min(940px, calc(100vw - 24px))" zIndex={1002} className={styles.drawer} dataNodeId="feedback-association-drawer" closeOnClickOutside={!locked} closeOnEscape={!locked}>
            <div className={styles.surface} aria-labelledby="feedback-association-title">
                <header className={styles.header}><h2 id="feedback-association-title">关联{label}</h2><PreviewCloseButton label={`关闭关联${targetType === 'bug' ? ' Bug' : label}`} disabled={locked} onClick={close} /></header>
                <div className={styles.modes}><Tabs fullWidth type="tabsCard" size="sm" value={mode} onChange={(value) => { if (!value || locked || disabled) return; setMode(value); if (value === 'new') setNewVisited(true); }}><Tabs.List><Tabs.Tab value="existing" disabled={locked || disabled}>关联已有{targetType === 'bug' ? ' Bug' : label}</Tabs.Tab><Tabs.Tab value="new" disabled={locked || disabled}>新建{targetType === 'bug' ? ' Bug' : label}</Tabs.Tab></Tabs.List></Tabs></div>
                {error && hasConflict ? <div className={styles.message}><Alert type="error" title={error}>{hasConflict ? <Button type="secondary" size="xs" onClick={onReviewVersion}>核对最新版本</Button> : null}</Alert></div> : null}
                {mode === 'existing' ? <>
                    <div className={styles.search}><Input size="sm" aria-label={`搜索${targetType === 'bug' ? ' Bug' : label}`} placeholder="Search" value={search} disabled={disabled || locked} leftSection={<Search size={14} />} onChange={(event) => setSearch(event.currentTarget.value)} /></div>
                    <div className={styles.list}>
                        {savedRows.length > 0 && <div className={styles.rowGroup} role="group" aria-label={`已关联${label}`}>
                            <strong>已关联</strong>
                            {savedRows.map(renderRow)}
                        </div>}
                        <div className={styles.rowGroup} role="group" aria-label={`可关联${label}列表`}>
                            {savedRows.length > 0 && rows.size > 0 && <strong>可关联</strong>}
                            {candidates.isLoading && !rows.size ? <div className={styles.loading}><ConcentricRing size={24} label={`正在加载${label}`} /></div> : null}
                            {candidates.isError ? <Alert type="error" title={`${label}候选加载失败`}><Button type="text" size="xs" onClick={() => void candidates.refetch()}>重试加载</Button></Alert> : null}
                            {!candidates.isPending && !candidates.isError && !savedRows.length && !rows.size ? <EmptyState variant="compact" /> : null}
                            {[...rows.values()].map(renderRow)}
                            {candidates.hasNextPage ? <Button type="text" size="xs" disabled={candidates.isFetchingNextPage} onClick={() => void candidates.fetchNextPage()}>加载更多</Button> : null}
                        </div>
                    </div>
                    <footer className={styles.footer}><Button type="secondary" size="sm" disabled={locked} onClick={close}>取消</Button><Button type="primary" size="sm" disabled={locked || hasConflict || (!pending && (disabled || !deltas.addIds.length && !deltas.removeIds.length))} onClick={() => void confirm()}>{pending ? '重试关联' : '确认关联'}</Button></footer>
                </> : null}
                {newVisited ? <div className={styles.create} hidden={mode !== 'new'}>{targetType === 'requirement' ? <CreateRequirementPage embedded withHeader={false} navigateAfterCreated={false} spaceId={detail.spaceId} feedbackId={detail.id} onSubmittingChange={setCreateBusy} onCancel={close} onCreated={onRequirementCreated} /> : <BugCreateModal open embedded spaceId={detail.spaceId} onSubmittingChange={setCreateBusy} feedbackContext={{ id: detail.id, version: detail.version, onLinked: onCreated, onReviewVersion: onReviewCreateVersion }} onClose={onClose} />}</div> : null}
            </div>
    </RightDrawer>;
}
