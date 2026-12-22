import { IconDots, IconRefresh, IconRotate, IconDeviceFloppy } from '@/ui/icons';
/**
 * @file src/views/project-space/QueryViewToolbarActions.tsx
 * @module query-views
 * @description 视图详情右侧刷新、保存、分享及更多操作区。
 * @owner hankin
 */
import { Fragment, type ComponentProps, type ReactNode } from 'react';
import { Button, Tooltip } from '@gate/gate-ui';

import { InlineLoading, PopupMenu, Tag } from '@/ui';
import { MANAGEMENT_TOOLBAR_BUTTON_CLASS_NAME } from '@/components/advanced-entity/managementListStyles';
import { QueryViewSharePopover } from './QueryViewSharePopover';
export function QueryViewToolbarActions({ viewId, spaceId, visibility, spaces, dirty, canWrite, canCopy = true, saving, refreshing, deleting, onRefresh, onSaveAs, onSave, onReset, menu, columns, saveAsAction }: {
    viewId: string; spaceId: string; visibility: string; spaces: string; dirty: boolean; canWrite: boolean; canCopy?: boolean; saving: boolean; refreshing: boolean; deleting: boolean;
    onRefresh: () => void; onSaveAs: () => void; onSave: () => void; onReset: () => void;
    menu: ComponentProps<typeof PopupMenu.Content>['menu']; columns?: ReactNode; saveAsAction?: ReactNode;
}) {
    return <div className="ms-auto flex flex-wrap items-center gap-1" aria-label="视图操作">
        {dirty ? <><Tag variant="mono" tone="brand">配置未保存</Tag><Button type="secondary" size="xs" h={32} radius={99} className={MANAGEMENT_TOOLBAR_BUTTON_CLASS_NAME} disabled={saving} leftSection={<IconRotate size={14} stroke={1.5} aria-hidden="true" />} onClick={onReset}>重置</Button>
            {canWrite ? <Button type="primary" size="xs" h={32} radius={99} loading={saving} leftSection={<IconDeviceFloppy size={14} stroke={1.5} aria-hidden="true" />} onClick={onSave}>保存配置</Button> : null}</> : null}
        <Tooltip label="刷新" events={{ hover: true, focus: true, touch: true }}><span className="inline-flex"><Button type="text" size="xs" h={32} w={32} p={0} radius={99} className={MANAGEMENT_TOOLBAR_BUTTON_CLASS_NAME} aria-label="刷新" disabled={refreshing || saving} onClick={onRefresh}>{refreshing ? <InlineLoading size={14} /> : <IconRefresh size={14} stroke={1.5} aria-hidden="true" />}</Button></span></Tooltip>
        <Tooltip label={canCopy ? '另存为' : '无创建副本权限'} events={{ hover: true, focus: true, touch: true }}><span className="inline-flex">{saveAsAction ?? <Button type="text" size="xs" h={32} w={32} p={0} radius={99} className={MANAGEMENT_TOOLBAR_BUTTON_CLASS_NAME} aria-label="另存为" disabled={saving || !canCopy} onClick={onSaveAs}><IconDeviceFloppy size={14} stroke={1.5} aria-hidden="true" /></Button>}</span></Tooltip>
        <QueryViewSharePopover viewId={viewId} spaceId={spaceId} visibility={visibility} spaces={spaces} />
        <Fragment key="columns">{columns}</Fragment>
        <Tooltip label="更多操作" events={{ hover: true, focus: true, touch: true }}><span className="inline-flex"><PopupMenu><PopupMenu.Trigger><Button type="text" size="xs" h={32} w={32} p={0} radius={99} className={MANAGEMENT_TOOLBAR_BUTTON_CLASS_NAME} disabled={deleting} aria-label="更多视图操作"><IconDots size={14} stroke={1.5} aria-hidden="true" /></Button></PopupMenu.Trigger><PopupMenu.Content align="end" menu={menu} /></PopupMenu></span></Tooltip>
    </div>;
}
