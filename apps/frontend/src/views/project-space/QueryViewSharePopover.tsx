import { IconShare } from '@/ui/icons';
/**
 * @file src/views/project-space/QueryViewSharePopover.tsx
 * @module query-views
 * @description 分享视图链接，不改变视图可见性与成员权限。
 * @owner hankin
 */
import { useState } from 'react';
import { MANAGEMENT_TOOLBAR_BUTTON_CLASS_NAME } from '@/components/advanced-entity/managementListStyles';
import { Popover } from '@gate/popover';
import { Button, Input, Tooltip, showNotification } from '@gate/gate-ui';

export function buildViewShareUrl(origin: string, id: string, spaceId: string) {
    const url = new URL(`/project-space/view-management/${encodeURIComponent(id)}`, origin);
    if (spaceId) url.searchParams.set('spaceId', spaceId);
    return url.toString();
}
export function QueryViewSharePopover({ viewId, spaceId, visibility, spaces }: { viewId: string; spaceId: string; visibility: string; spaces: string }) {
    const [open, setOpen] = useState(false);
    const [copying, setCopying] = useState(false);
    const url = buildViewShareUrl(window.location.origin, viewId, spaceId);
    return <Popover opened={open} onOpenChange={setOpen} mode="click" position="bottom-end" withinPortal zIndex={1400} content={
        <div className="flex w-[min(360px,calc(100vw-32px))] flex-col gap-3 rounded-[8px] border border-solid border-[var(--color-line-divider-strong)] bg-[var(--color-bg-primary)] p-4 shadow-md">
            <span className="font-medium">分享视图</span>
            <Input aria-label="视图链接" value={url} readOnly onFocus={(e) => e.currentTarget.select()} />
            <span className="text-[12px] text-[var(--color-text-text-secondary)]">可见范围：{visibility}。可见空间：{spaces || '当前空间'}。接收者仍需具有访问权限。</span>
            <Button type="primary" size="xs" radius={99} loading={copying} onClick={async () => { setCopying(true); try { await navigator.clipboard.writeText(url); showNotification({ type: 'success', message: '链接已复制' }); } catch { showNotification({ type: 'error', message: '复制失败，请选中链接手动复制' }); } finally { setCopying(false); } }}>复制链接</Button>
        </div>
    }><span className="inline-flex"><Tooltip label="分享" events={{ hover: true, focus: true, touch: true }}><Button type="text" size="xs" h={32} w={32} p={0} radius={99} className={MANAGEMENT_TOOLBAR_BUTTON_CLASS_NAME} aria-label="分享" aria-expanded={open}><IconShare size={14} stroke={1.5} aria-hidden="true" /></Button></Tooltip></span></Popover>;
}
