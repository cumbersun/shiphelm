/**
 * @file src/views/project-space/QueryViewSaveAsDialog.tsx
 * @module query-views
 * @description 另存当前视图快照，只填写新名称并保留原配置与权限。
 * @owner hankin
 */
import { COMPACT_DIALOG_CLASS_NAMES, COMPACT_DIALOG_FOOTER_CLASS_NAME } from '@/ui/compactDialogStyles';
import { useState, type ReactElement } from 'react';
import * as Popover from '@radix-ui/react-popover';
import '@/components/advanced-entity/SaveEntityViewPopover.css';
import { Button, Input, Modal } from '@gate/gate-ui';

export function QueryViewSaveAsDialog({ open, initialName, submitting, onCancel, onSubmit, trigger, onOpenChange }: {
    open: boolean;
    trigger?: ReactElement;
    onOpenChange?: (open: boolean) => void;
    initialName: string;
    submitting: boolean;
    onCancel: () => void;
    onSubmit: (name: string) => void;
}) {
    const [name, setName] = useState(initialName);
    const content = <>
        <form id="query-view-save-as" className={trigger ? "save-view-body text-[12px]" : "flex flex-col gap-2 text-[13px]"} onSubmit={(event) => {
            event.preventDefault();
            if (name.trim() && !submitting) onSubmit(name.trim());
        }}>
            <label htmlFor="query-view-save-as-name">视图名称<span className="text-[var(--color-function-error,var(--app-danger))]"> *</span></label>
            <Input aria-label="视图名称" id="query-view-save-as-name" autoFocus data-autofocus required maxLength={50} disabled={submitting} value={name} onFocus={(event) => event.currentTarget.select()} onChange={(event) => setName(event.currentTarget.value)} />
            <p className="m-0 text-[12px] text-[var(--color-text-text-secondary)]">将复制当前视图的数据源、筛选 / 排序 / 分组、列配置，创建者为你。</p>
        </form>
        <div className={trigger ? "save-view-footer flex items-center justify-end gap-2" : COMPACT_DIALOG_FOOTER_CLASS_NAME}>
            <Button type="secondary" h={32} radius={99} disabled={submitting} onClick={() => { setName(initialName); onCancel(); }}>取消</Button>
            <Button type="primary" h={32} radius={99} htmlType="submit" form="query-view-save-as" loading={submitting} disabled={!name.trim() || submitting}>确定</Button>
        </div>
    </>;
    if (trigger) return <Popover.Root open={open} onOpenChange={(next) => { if (!submitting) onOpenChange?.(next); }}>
        <Popover.Trigger asChild>{trigger}</Popover.Trigger>
        <Popover.Portal><Popover.Content className="advanced-filter-panel save-view-panel" side="bottom" align="end" sideOffset={4} collisionPadding={16}
            aria-label="另存为新视图" aria-busy={submitting || undefined}
            onEscapeKeyDown={event => { if (submitting || event.isComposing) event.preventDefault(); }}
            onPointerDownOutside={event => { if (submitting) event.preventDefault(); }}>
            <div className="advanced-filter-heading">另存为新视图</div>
            {content}
        </Popover.Content></Popover.Portal>
    </Popover.Root>;
    return <Modal opened={open} title="另存为新视图" type="sm" classNames={{ ...COMPACT_DIALOG_CLASS_NAMES, content: `${COMPACT_DIALOG_CLASS_NAMES.content} !w-[480px]` }} onClose={() => { if (!submitting) onCancel(); }} closeOnClickOutside={!submitting} closeOnEscape={!submitting}>{content}</Modal>;
}
