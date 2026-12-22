import { ListPersonCell } from './ListPeopleCell';
import { ListTitleCell } from './ListTitleCell';
import { RequirementListTimeCell } from './RequirementListCells';
import { IconWorld, IconUser, IconUsers, IconChevronRight, IconFolder, IconFolderOpen, IconPencil, IconCopy, IconTrash, IconFolderPlus, IconFilePlus, IconClipboardCheck, IconMessageReply, IconFileDescription, IconLayoutDashboard, IconBug } from '@/ui/icons';
import { ListRowActions } from '@/ui/ListRowActions';
import { EmptyState } from '@/ui/EmptyState';
/**
 * @file src/components/advanced-entity/ViewManagementTable.tsx
 * @module query-views
 * @description 视图树表，复用管理页表格密度、收藏与权限操作。
 * @owner hankin
 */
import { useMemo, useState, type CSSProperties, type ReactNode } from 'react';
import { Button } from '@gate/gate-ui';

import type { CellContext } from '@tanstack/react-table';
import { FOLDER_TRANSITION_MS } from './useViewFolderDisclosure';
import { RequirementFieldValue } from '@/views/requirement-lifecycle/RequirementFieldValue';
import { CreateButton, DataTable, type DataTableColumnDef } from '@/ui';
import { ViewFavoriteButton } from './ViewFavoriteButton';
import { viewTreeGuides, createFavoriteResolver, UNFILED_FOLDER_ID, type ViewTreeRow } from './viewManagementTree';
import type { ViewFolder, ViewManagementCatalog } from '@/api/queryViewManagementApi';
import { VIEW_MANAGEMENT_DATA_TABLE_CLASS_NAME } from './managementListStyles';
import styles from '@/views/project-space/ProjectSpaceManagementRenewal.module.css';
import type { EntityView } from './advancedEntityTypes';
import pageStyles from './ViewManagementPage.module.css';

const viewEntityIcons: Record<EntityView['entity'], ReactNode> = {
    projects: <IconLayoutDashboard size={16} stroke={1.5} aria-hidden="true" />,
    requirements: <IconFileDescription size={16} stroke={1.5} aria-hidden="true" />,
    tasks: <IconClipboardCheck size={16} stroke={1.5} aria-hidden="true" />,
    bugs: <IconBug size={16} stroke={1.5} aria-hidden="true" />,
    feedbacks: <IconMessageReply size={16} stroke={1.5} aria-hidden="true" />,
};

const meta = { headerClassName: '!px-3', cellClassName: '!px-3' };
type ManagementTableRow = ViewTreeRow | { id: string; kind: 'empty'; depth: number } | { id: string; kind: 'more'; depth: number; folderId: string; folderName: string; remaining: number };
type TreeCellContext = CellContext<ManagementTableRow, unknown>;
type TreeColumn = DataTableColumnDef<ManagementTableRow> & { renderContent: (ctx: TreeCellContext) => ReactNode };

// A stable cell component preserves keyboard focus and lets CSS reverse an in-flight transition.
function TreeCell(ctx: TreeCellContext) {
    const column = ctx.column.columnDef as TreeColumn & { isClosing: (index: number) => boolean };
    const hidden = column.isClosing(ctx.row.index);
    return <div className={pageStyles.cellBody} aria-hidden={hidden || undefined} {...(hidden ? { inert: '' } : {})}>{column.renderContent(ctx)}</div>;
}

const visibilityStyles = {
    private: { label: '仅创建者可见', color: 'var(--codrive-v5-tag-priority-p1)', Icon: IconUser },
    specified: { label: '指定成员', color: 'var(--codrive-v5-tag-priority-p1)', Icon: IconUsers },
    space: { label: '公开', color: 'var(--color-text-text-success)', Icon: IconWorld },
} as const;

export type ViewManagementTableProps = {
    rows: ViewTreeRow[]; catalog: ViewManagementCatalog; collapsed: Set<string>; moving?: ReadonlySet<string>; forceExpand: boolean;
    loading: boolean; busy: boolean; error?: string; emptyLabel?: string;
    onOpen?: (view: EntityView) => void; onToggle: (id: string) => void;
    onFavorite: (row: ViewTreeRow) => void; onEdit: (view: EntityView) => void;
    onEditFolder: (folder: ViewFolder) => void; onCopy: (view: EntityView) => void;
    onDelete: (row: ViewTreeRow) => void; onCreateFolder: (parentId?: string) => void;
    onCreateView?: (folderId: string) => void; onCreateRoot?: () => void; onRetry: () => void; onCreate?: () => void;
};
export function ViewManagementTable(props: ViewManagementTableProps) {
    const { catalog, busy } = props;
    const [viewLimits, setViewLimits] = useState<Record<string, number>>({});
    const resolveFavorite = useMemo(() => createFavoriteResolver(catalog.folders, catalog.favorites), [catalog.folders, catalog.favorites]);
    const columns: TreeColumn[] = [
        { id: 'name', header: '视图名称', renderContent: ({ row }) => {
            const item = row.original;
            const guide = guides[row.index];
            const indent = { '--tree-depth': item.depth } as CSSProperties;
            const lines = <span className={pageStyles.guides} aria-hidden="true">
                {guide.map((continues, level) => <i key={level} style={{ '--tree-level': level } as CSSProperties}
                    className={`${continues ? pageStyles.trunk : ''} ${level === item.depth - 1 ? pageStyles.branch : ''}`} />)}
                {item.kind === 'folder' && (displayRows[row.index + 1]?.depth ?? 0) > item.depth &&
                    <i className={pageStyles.stem} style={{ '--tree-level': item.depth } as CSSProperties} />}
            </span>;
            if (item.kind === 'empty') return <div className={pageStyles.treeName} style={indent}>{lines}<span className="text-[12px] text-[var(--color-text-text-tertiary)]">暂无视图</span></div>;
            if (item.kind === 'more') return <div className={pageStyles.treeName} style={indent}>{lines}<Button type="text" size="xs" aria-label={`加载更多视图：${item.folderName}`} onClick={(event) => {
                event.stopPropagation();
                setViewLimits(current => ({ ...current, [item.folderId]: (current[item.folderId] ?? 20) + 20 }));
            }}>加载更多（剩余 {item.remaining} 个）</Button></div>;
            const isFolder = item.kind === 'folder';
            const name = isFolder ? item.folder.name : item.view.name;
            const id = isFolder ? item.folder.id : item.view.id;
            const expanded = props.forceExpand || !props.collapsed.has(id);
            return <div className={pageStyles.treeName} style={indent}>{lines}
                {isFolder ? <button type="button" className={`inline-flex size-6 cursor-pointer items-center justify-center border-0 bg-transparent p-0 text-[var(--color-text-text-secondary)] ${pageStyles.toggle}`} aria-label={`${expanded ? '折叠' : '展开'}文件夹：${name}`} aria-expanded={expanded} onClick={(e) => { e.stopPropagation(); props.onToggle(id); }}><IconChevronRight size={14} stroke={1.5} aria-hidden="true" /></button> : item.depth === 0 ? <span className="w-6 shrink-0" /> : null}
                <span className="inline-flex size-[16px] shrink-0 items-center justify-center text-[var(--color-text-text-secondary)] [&_svg]:size-[16px]">{isFolder ? expanded ? <IconFolderOpen size={16} stroke={1.5} aria-hidden="true" /> : <IconFolder size={16} stroke={1.5} aria-hidden="true" /> : viewEntityIcons[item.view.entity]}</span>
                <ListTitleCell title={name} actionLabel={isFolder ? `文件夹：${name}` : `打开视图：${name}`}
                    disabled={isFolder && busy} onOpen={() => { if (isFolder) props.onToggle(id); else props.onOpen?.(item.view); }} />
                {!isFolder && item.folderPath ? <span className="min-w-0 truncate text-[12px] text-[var(--color-text-text-secondary)]" title={item.folderPath}>（{item.folderPath}）</span> : null}
                {isFolder ? <span className={pageStyles.count} title={`${item.count} 个视图`}>{item.count}</span> : null}
            </div>;
        }, meta: { ...meta, width: 'auto', minWidth: 300 } },
        { id: 'visibility', header: '可见范围', renderContent: ({ row }) => {
            const item = row.original;
            if (item.kind !== 'view') return null;
            const { Icon, label, color } = visibilityStyles[item.view.visibility] ?? visibilityStyles.space;
            return <RequirementFieldValue icon={<Icon size={16} stroke={1.7} color={color} aria-hidden="true" />} label={label} />;
        }, meta: { ...meta, width: '14%', minWidth: 128 } },
        { id: 'owner', header: '创建者', renderContent: ({ row }) => row.original.kind === 'view' ? <ListPersonCell emptyText="系统预置" name={row.original.view.ownerName || (row.original.view.ownerUserId ? '未知用户' : undefined)} avatarUrl={row.original.view.ownerAvatarUrl} /> : null, meta: { ...meta, width: '24%', minWidth: 220 } },
        { id: 'created', header: '创建时间', renderContent: ({ row }) => row.original.kind === 'view' ? <RequirementListTimeCell value={row.original.view.createdAt} enhanced /> : null, meta: { ...meta, width: '14%', minWidth: 120 } },
        { id: 'favorite', header: '收藏', renderContent: ({ row }) => {
            const item = row.original;
            if (item.kind === 'empty' || item.kind === 'more') return null;
            const id = item.kind === 'folder' ? item.folder.id : item.view.id;
            if (id === UNFILED_FOLDER_ID || (item.kind === 'folder' && item.folder.displayOnly === true)) return null;
            const name = item.kind === 'folder' ? item.folder.name : item.view.name;
            return <ViewFavoriteButton name={name} {...resolveFavorite(item.kind === 'folder' ? 'folder' : 'view', id, item.kind === 'view' ? item.view.management?.folderId : undefined)} loading={busy} onToggle={() => props.onFavorite(item)} />;
        }, meta: { ...meta, cellClassName: `${meta.cellClassName} ${pageStyles.favoriteCell}`, width: 64, align: 'center', headerAlign: 'center', stopRowClick: true } },
        { id: 'actions', header: '操作', renderContent: ({ row }) => {
            const item = row.original;
            if (item.kind === 'empty' || item.kind === 'more') return null;
            if (item.kind === 'folder' && item.folder.id === UNFILED_FOLDER_ID) return null;
            const isFolder = item.kind === 'folder';
            const name = isFolder ? item.folder.name : item.view.name;
            const canEdit = isFolder ? item.folder.canMaintain : item.view.permissions?.canEditInfo ?? item.view.enableWrite === true;
            const canDelete = isFolder ? item.folder.canMaintain : item.view.permissions?.canDelete ?? item.view.enableWrite === true;
            return <ListRowActions variant="inline" name={name} disabled={busy} items={[
                ...(isFolder && !item.folder.parentId && item.folder.canCreateChild ? [{ key: 'child', label: '新建子文件夹', icon: <IconFolderPlus size={14} stroke={1.5} aria-hidden="true" />, onClick: () => props.onCreateFolder(item.folder.id) }] : []),
                ...(isFolder && item.folder.displayOnly !== true && item.folder.id !== UNFILED_FOLDER_ID && props.onCreateView ? [{ key: 'view', label: '新建视图', icon: <IconFilePlus size={14} stroke={1.5} aria-hidden="true" />, onClick: () => props.onCreateView?.(item.folder.id) }] : []),
                ...(!isFolder ? [{ key: 'copy', label: '创建副本', icon: <IconCopy size={14} stroke={1.5} aria-hidden="true" />, disabled: !(item.view.permissions?.canCopy ?? true), onClick: () => props.onCopy(item.view) }] : []),
                { key: 'edit', label: '编辑', icon: <IconPencil size={14} stroke={1.5} aria-hidden="true" />, disabled: !canEdit, onClick: () => isFolder ? props.onEditFolder(item.folder) : props.onEdit(item.view) },
                { key: 'delete', label: '删除', danger: true, icon: <IconTrash size={14} stroke={1.5} aria-hidden="true" />, disabled: !canDelete, onClick: () => props.onDelete(item) },
            ].map(item => ({ ...item, slot: item.key === 'child' ? 1 : item.key === 'edit' ? 3 : item.key === 'delete' ? 4 : 2 }))} />;
        }, meta: { ...meta, cellClassName: `${meta.cellClassName} ${pageStyles.actionCell}`, width: 152, minWidth: 152, align: 'right', headerAlign: 'right', sticky: 'right', stopRowClick: true } },
    ];
    const folderIds = new Set(catalog.folders.map(folder => folder.id));
    const folderFor = (view: EntityView) => folderIds.has(view.management?.folderId ?? '') ? view.management!.folderId : UNFILED_FOLDER_ID;
    const directCounts = new Map<string, number>();
    if (!props.forceExpand) props.rows.forEach(row => {
        if (row.kind === 'view') {
            const id = folderFor(row.view);
            directCounts.set(id, (directCounts.get(id) ?? 0) + 1);
        }
    });
    const seen = new Map<string, number>();
    const displayRows: ManagementTableRow[] = props.rows.flatMap((row, index): ManagementTableRow[] => {
        if (row.kind === 'view' && row.depth > 0 && !props.forceExpand) {
            const id = folderFor(row.view);
            const count = (seen.get(id) ?? 0) + 1;
            seen.set(id, count);
            const limit = viewLimits[id] ?? 20;
            if (count > limit) return [];
            const remaining = (directCounts.get(id) ?? 0) - count;
            if (count === limit && remaining > 0) return [row, { id: `more:${id}`, kind: 'more', depth: row.depth, folderId: id, folderName: catalog.folders.find(folder => folder.id === id)?.name ?? '未归档', remaining }];
        }
        return row.kind === 'folder' && row.count === 0 && row.folder.id !== UNFILED_FOLDER_ID && (props.rows[index + 1]?.depth ?? 0) <= row.depth && (props.forceExpand || !props.collapsed.has(row.folder.id) || props.moving?.has(row.folder.id))
            ? [row, { id: `empty:${row.folder.id}`, kind: 'empty', depth: row.depth + 1 }] : [row];
    });
    const guides = viewTreeGuides(displayRows);
    const ancestors: string[] = [];
    const motion = displayRows.map(item => {
        ancestors.length = item.depth;
        const closing = ancestors.some(id => props.collapsed.has(id));
        const active = ancestors.some(id => props.moving?.has(id));
        if (item.kind === 'folder') ancestors.push(item.folder.id);
        return { active, closing };
    });
    return <div className="flex h-full min-h-0 flex-col" style={{ '--view-fold-duration': `${FOLDER_TRANSITION_MS}ms` } as CSSProperties}>
        <DataTable data={displayRows} columns={columns.map(column => ({ ...column, cell: TreeCell, isClosing: (index: number) => motion[index].closing }))} getRowId={(row) => row.id} loading={props.loading} loadingVariant="skeleton"
        empty={<div className="flex flex-col items-center gap-3 py-12"><EmptyState label={props.error ?? props.emptyLabel ?? '暂无符合条件的视图'} />{props.error ? <Button type="secondary" size="xs" h={32} radius={99} onClick={props.onRetry}>重试</Button> : props.onCreate ? <CreateButton iconSize={14} size="xs" h={32} px={12} radius={99} onClick={props.onCreate}>新建视图</CreateButton> : null}</div>}
        stickyHeader bordered={false} surface={false} hoverable minTableWidth={960}
        rowClassName={(row) => `${styles.listRow} ${(row.original.kind === 'empty' || row.original.kind === 'more') ? pageStyles.emptyRow : pageStyles.dataRow} ${motion[row.index].active ? pageStyles.moving : ''} ${motion[row.index].closing ? pageStyles.closing : ''}`}
        onRowClick={({ row }) => { if (motion[row.index].closing) return; if (row.original.kind === 'folder') props.onToggle(row.original.folder.id); else if (row.original.kind === 'view') props.onOpen?.(row.original.view); }}
        className={`codrive-v5-view-table !flex !h-full !min-h-0 !flex-1 !flex-col !rounded-none !border-0 ${pageStyles.table}`}
        bodyClassName="!min-h-0 !flex-1 !overflow-auto" tableClassName={VIEW_MANAGEMENT_DATA_TABLE_CLASS_NAME} /></div>;
}
