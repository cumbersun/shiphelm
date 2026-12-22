import { useRef, useState } from 'react';
import { SidebarGlide } from '@/components/sidebar/SidebarGlide';
import { SearchInput } from '@/ui';
import { EmptyState } from '@/ui/EmptyState';
import { IconArrowLeft, IconPlus, IconSearch, IconX } from '@/ui/icons';
import { MANAGEMENT_LIST_SEARCH_INPUT_STYLES } from '@/components/advanced-entity/managementListStyles';
import { ConversationListLoading } from './ConversationLoading';
import { ConversationListRow } from './ConversationListRow';
import type { Conversation } from './api';

/** The execution page and Workflow share the same search, rows and archive interaction. */
export function ConversationHistoryPanel({ title = '会话记录', rows, selected, loading, disabled = false, archived, onArchiveView, onBack, onCreate, onSelect, onChanged, running, workflowActions }: {
    title?: string; rows: Conversation[]; selected: string; loading: boolean; disabled?: boolean; archived: boolean;
    onArchiveView: (value: boolean) => void; onBack?: () => void; onCreate?: () => void;
    onSelect: (id: string) => void; onChanged: (row: Conversation) => Promise<void>;
    running?: (row: Conversation) => boolean; workflowActions?: (row: Conversation) => { onRestart?: () => void; restoreBlocked?: string };
}) {
    const [search, setSearch] = useState('');
    const [searchOpen, setSearchOpen] = useState(false);
    const toggle = useRef<HTMLButtonElement>(null);
    const close = () => { setSearch(''); setSearchOpen(false); toggle.current?.focus(); };
    const filtered = rows.filter(row => (row.status === 'archived') === archived && row.title.toLocaleLowerCase().includes(search.toLocaleLowerCase()));
    return <div className="cli-history-content">
        <div className="cli-history-heading" data-searching={searchOpen || undefined}>
            {searchOpen ? <SearchInput autoFocus size="xs" h={32} iconVariant="management-list" styles={MANAGEMENT_LIST_SEARCH_INPUT_STYLES} className="advanced-entity-list-search cli-history-search" aria-label="搜索会话标题" placeholder="搜索会话" value={search} onChange={e => setSearch(e.target.value)} onKeyDown={e => { if (e.key === 'Escape') { e.stopPropagation(); close(); } }} /> : (onBack || archived) ? <button type="button" className="cli-history-back" aria-label={archived ? '归档记录，返回会话记录' : '返回流程列表'} onClick={archived ? () => onArchiveView(false) : onBack}><IconArrowLeft size={14} aria-hidden /><strong>{archived ? (onBack ? `${title} · 已归档` : '归档记录') : title}</strong></button> : <strong>{title}</strong>}
            <button ref={toggle} type="button" aria-label={searchOpen ? '关闭会话搜索' : '搜索会话'} aria-expanded={searchOpen} onClick={() => searchOpen ? close() : setSearchOpen(true)}>{searchOpen ? <IconX size={14} /> : <IconSearch size={14} />}</button>
            {!searchOpen && !archived && onCreate && <button type="button" aria-label="新建会话" disabled={disabled} onClick={onCreate}><IconPlus size={14} /></button>}
        </div>
        <SidebarGlide key={`${archived}:${search}`} className="cli-history-list" disabled={loading}>
            {loading ? <ConversationListLoading /> : filtered.map(row => <ConversationListRow key={row.id} row={row} selected={row.id === selected} running={running?.(row) ?? !!row.pending_count} disabled={disabled} onSelect={() => onSelect(row.id)} onChanged={onChanged} workflowActions={workflowActions?.(row)} />)}
            {!loading && !filtered.length && <EmptyState variant="compact" />}
        </SidebarGlide>
        {!archived && rows.some(row => row.status === 'archived') && <button className="cli-archive-toggle" onClick={() => onArchiveView(true)}>已归档会话</button>}
    </div>;
}
