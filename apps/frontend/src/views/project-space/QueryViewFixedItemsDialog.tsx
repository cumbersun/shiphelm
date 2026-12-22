/**
 * @file src/views/project-space/QueryViewFixedItemsDialog.tsx
 * @module query-views
 * @description 从现有查询数据源中检索并添加固定清单工作项。
 * @owner hankin
 */
import { COMPACT_DIALOG_CLASS_NAMES, COMPACT_DIALOG_FOOTER_CLASS_NAME } from '@/ui/compactDialogStyles';
import { useId, useState } from 'react';
import { buildFixedViewCandidateFilter } from './queryViewManagementModel';
import { useQuery } from '@tanstack/react-query';
import { useDebounce } from 'ahooks';
import { Button, Checkbox, Modal } from '@gate/gate-ui';
import { EmptyState } from '@/ui/EmptyState';
import { SearchInput, SectionLoading } from '@/ui';
import { Tag } from '@/ui/Tag';
import { getViewRowColorLegends } from './queryViewRowColors';
import { searchQueryPlatform } from '@/api/queryPlatformApi';
import type { QueryViewSettings } from '@/api/queryViewManagementApi';
export function QueryViewFixedItemsDialog({ entity, spaceIds, settings, saving, onClose, onAdd }: {
    entity: string; spaceIds: string[]; settings: QueryViewSettings; saving: boolean; onClose: () => void; onAdd: (ids: string[]) => void;
}) {
    const fieldId = useId();
    const [keyword, setKeyword] = useState('');
    const [selected, setSelected] = useState<string[]>([]);
    const [page, setPage] = useState(1);
    const query = useDebounce(keyword, { wait: 300 });
    const result = useQuery({ queryKey: ['fixed-view-candidates', entity, spaceIds, query, page], queryFn: () => searchQueryPlatform({ entity, spaceIds, filter: buildFixedViewCandidateFilter(entity, query), page, pageSize: 20 }) });
    const rows = (result.data?.items ?? []).filter((item) => !settings.itemIds.includes(String(item.id)));
    const toggle = (id: string, checked: boolean) => {
        if (!saving) setSelected((ids) => checked ? [...new Set([...ids, id])] : ids.filter((value) => value !== id));
    };
    return <Modal opened title="添加工作项到固定视图" type="md" onClose={() => { if (!saving) onClose(); }} closeOnClickOutside={!saving} closeOnEscape={!saving}
        styles={{ content: { width: 580, maxWidth: 'calc(100vw - 32px)' } }}
        classNames={{ ...COMPACT_DIALOG_CLASS_NAMES, content: `${COMPACT_DIALOG_CLASS_NAMES.content} !w-[580px]` }}>
        <div className="flex min-w-0 flex-col gap-3">
            <SearchInput aria-label="搜索待添加工作项" placeholder="搜索工作项名称或编号" h={40} value={keyword} disabled={saving} onChange={(e) => { setKeyword(e.target.value); setPage(1); }} onClear={() => { setKeyword(''); setPage(1); }} />
            <div role="region" aria-label="可添加的工作项" aria-busy={result.isFetching} className="h-[320px] overflow-y-auto overflow-x-hidden rounded-[6px] border border-solid border-[var(--color-line-divider-strong)]">
                {result.isPending ? <SectionLoading /> : result.isError ? <div className="flex h-full flex-col items-center justify-center gap-2 text-[13px]">候选工作项加载失败<Button type="text" disabled={saving} onClick={() => void result.refetch()}>重试</Button></div> : rows.length === 0 ? <div className="flex h-full items-center justify-center"><EmptyState label="当前页暂无可添加的工作项" /></div> : rows.map((item) => {
                    const id = String(item.id);
                    const text = (...keys: string[]) => keys.map((key) => String(item[key] ?? '').trim()).find(Boolean) ?? '';
                    const number = text('requirementNo', 'requirement_no', 'missionNo', 'mission_no', 'bugNo', 'bug_no', 'feedbackNo', 'feedback_no', 'projectNo', 'project_no', 'taskNo', 'task_no', 'number', 'display_id');
                    const name = text('title', 'name', 'summary') || '未命名工作项';
                    const rawStatus = text('status');
                    const status = text('statusText', 'status_text', 'current_visible_node') || result.data?.dicts?.status?.[rawStatus] || rawStatus;
                    const statusMeta = getViewRowColorLegends(entity).status.find((entry) => entry.label === status || entry.values.includes(status.toLowerCase()));
                    const statusLabel = statusMeta?.label ?? status;
                    const inputId = `${fieldId}-${id}`;
                    return <div key={id} className="box-border flex h-[44px] min-w-0 items-center gap-2 border-x-0 border-t-0 border-b border-solid border-[var(--color-line-divider-strong)] px-3 last:border-b-0 hover:bg-[var(--color-bg-secondary)]">
                        <Checkbox id={inputId} size={14} aria-label={`${number} ${name}`.trim()} checked={selected.includes(id)} disabled={saving} onChange={(event) => toggle(id, event.currentTarget.checked)} />
                        <label htmlFor={inputId} className={`grid min-w-0 flex-1 grid-cols-[74px_minmax(0,1fr)_auto] items-center gap-2 text-[13px] ${saving ? 'cursor-not-allowed' : 'cursor-pointer'}`}>
                            <span className="truncate text-[11px] text-[var(--color-text-text-tertiary)]" title={number}>{number || '-'}</span>
                            <span className="truncate text-[var(--color-text-text-primary)]" title={name}>{name}</span>
                            <span className="max-w-[90px] overflow-hidden">{statusLabel ? statusLabel === '已完成' ? <Tag variant="status" tone="success">{statusLabel}</Tag> : ['开发中', '发布中'].includes(statusLabel) ? <Tag variant="priority" tone="p2">{statusLabel}</Tag> : statusLabel === '待评审' ? <Tag variant="priority" tone="p0">{statusLabel}</Tag> : statusLabel === '测试中' ? <Tag variant="category" tone="cyan">{statusLabel}</Tag> : statusLabel === '排期中' ? <Tag variant="category" tone="purple">{statusLabel}</Tag> : statusLabel === '设计中' ? <Tag variant="status" tone="warning">{statusLabel}</Tag> : <Tag variant="status" tone="muted">{statusLabel}</Tag> : null}</span>
                        </label>
                    </div>;
                })}
            {result.data?.pagination.hasMore || page > 1 ? <div className="flex h-7 items-center justify-end gap-2 text-[12px] text-[var(--color-text-text-secondary)]"><Button type="text" size="xs" disabled={saving || page === 1 || result.isFetching} onClick={() => setPage((p) => p - 1)}>上一页</Button><span>第 {page} 页</span><Button type="text" size="xs" disabled={saving || !result.data?.pagination.hasMore || result.isFetching} onClick={() => setPage((p) => p + 1)}>下一页</Button></div> : null}
            </div>
        </div>
        <Modal.Footer className={COMPACT_DIALOG_FOOTER_CLASS_NAME}>
            <span aria-live="polite" className="me-auto text-[12px] text-[var(--color-text-text-tertiary)]">{selected.length ? `已选 ${selected.length} 项` : ''}</span>
            <Button type="secondary" h={32} radius={99} disabled={saving} onClick={onClose}>取消</Button><Button type="primary" h={32} radius={99} loading={saving} disabled={saving || !selected.length} onClick={() => { if (!saving && selected.length) onAdd(selected); }}>添加</Button>
        </Modal.Footer>
    </Modal>;
}
