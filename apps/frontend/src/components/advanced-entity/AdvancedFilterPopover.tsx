import { useEffect, useId, useRef, useState, type Ref } from 'react';
import { InlineLoading } from '@/ui/InlineLoading';
import * as Popover from '@radix-ui/react-popover';
import { AdvancedFilterBuilder, type AdvancedFilterBuilderProps } from './AdvancedFilterBuilder';
import { countFilterConditions } from './advancedEntityModel';
import { hasInvalidFilterValues } from './filterEditing';
import { useFilterPopoverLayers } from './useFilterPopoverLayers';
import { FilterEditingContext } from './FilterEditingContext';
import { ManagementFilterIcon } from './ManagementToolbarIcons';
import { MANAGEMENT_TOOLBAR_BUTTON_CLASS_NAME } from './managementListStyles';
import type { FilterGroup } from './advancedEntityTypes';
import './AdvancedFilterPopover.css';

type AdvancedFilterPopoverProps = Omit<AdvancedFilterBuilderProps, 'readOnly'> & {
    open: boolean;
    conditionCountOverride?: number;
    appliedValue?: FilterGroup;
    onOpenChange: (open: boolean) => void;
    onClear: () => void;
    onCancel: () => void;
    onApply: () => void;
    disabled?: boolean;
    triggerRef?: Ref<HTMLButtonElement>;
    editTarget?: { path: number[]; trigger: HTMLButtonElement };
    /** Query feedback for requirement lists while results update in the background. */
    queryFeedback?: { pending: boolean; failed: boolean; total?: number; unitLabel?: string; visible: boolean; onRetry: () => void };
    /** Selected quick filter shown beside the editable conditions; edited only from quick filters. */
    readOnlySection?: {
        title: string;
        description?: string;
        value?: FilterGroup;
    };
};

export function AdvancedFilterPopover({ conditionCountOverride, open, appliedValue, onOpenChange, onClear, onCancel,
    onApply, disabled = false, fields, value, queryFeedback, editTarget, triggerRef, readOnlySection, ...builderProps }: AdvancedFilterPopoverProps) {
    const count = conditionCountOverride ?? countFilterConditions(appliedValue);
    const updating = Boolean(queryFeedback?.visible && queryFeedback.pending);
    const dirty = JSON.stringify(value ?? null) !== JSON.stringify(appliedValue ?? null);
    const invalid = dirty && hasInvalidFilterValues(value, fields);
    const [showErrors, setShowErrors] = useState(false);
    const panelRef = useRef<HTMLDivElement>(null);
    const { nested, escapeFromNested, setNestedOpen } = useFilterPopoverLayers(open);
    const titleId = useId();
    useEffect(() => { if (!open) setShowErrors(false); }, [open]);

    useEffect(() => {
        if (!showErrors) return;
        panelRef.current?.querySelector<HTMLElement>('[data-filter-invalid="true"] input, [data-filter-invalid="true"] button')?.focus();
    }, [showErrors]);

    const apply = () => {
        if (!dirty) { onOpenChange(false); return; }
        if (queryFeedback?.pending) return;
        if (hasInvalidFilterValues(value, fields)) {
            setShowErrors(true);
            // Also works on subsequent submissions after correcting a different row.
            requestAnimationFrame(() => panelRef.current?.querySelector<HTMLElement>(
                '[data-filter-invalid="true"] input, [data-filter-invalid="true"] button',
            )?.focus());
            return;
        }
        setShowErrors(false);
        onApply();
        onOpenChange(false);
    };

    return (
        <Popover.Root open={open} onOpenChange={(next) => {
            // Do not preventDefault on the native Escape: nested Radix calendars
            // need that same event to dismiss themselves.
            if (!next && escapeFromNested.current) return;
            onOpenChange(next);
        }}>
            <Popover.Trigger asChild>
                <button ref={triggerRef} type="button"
                    disabled={disabled} aria-busy={updating || undefined}
                    className={`${MANAGEMENT_TOOLBAR_BUTTON_CLASS_NAME} advanced-filter-button advanced-filter-trigger`}
                    data-with-left-section="true"
                    data-filter-active={count > 0 || undefined}>
                    {updating ? <InlineLoading size={14} label="正在更新筛选" aria-hidden="true" /> : <ManagementFilterIcon />}
                    {count ? `筛选 (${count})` : '筛选'}
                </button>
            </Popover.Trigger>
            <Popover.Portal>
                <Popover.Content ref={panelRef} side="bottom" align="start" sideOffset={4} collisionPadding={16}
                    className={`advanced-filter-panel${queryFeedback ? " advanced-filter-panel-persistent" : ""}`} data-testid="advanced-filter-panel" aria-labelledby={titleId}
                    onOpenAutoFocus={(event) => {
                        event.preventDefault();
                        const target = editTarget && panelRef.current?.querySelector<HTMLElement>(
                            `[data-filter-node-path="${editTarget.path.join('.')}"]`,
                        );
                        if (!target) { panelRef.current?.focus(); return; }
                        target.scrollIntoView?.({ block: 'nearest' });
                        target.classList.add('filter-edit-target');
                        const control = (target.matches('.filter-group')
                            ? target.querySelector<HTMLElement>('.filter-logic-toggle')
                            : target.querySelector<HTMLElement>('.filter-value input, .filter-value button'))
                            ?? target.querySelector<HTMLElement>('input, button');
                        control?.focus({ preventScroll: true });
                    }}
                    onCloseAutoFocus={(event) => {
                        const trigger = editTarget?.trigger.isConnected ? editTarget.trigger : editTarget
                            ? document.querySelector<HTMLElement>(`.applied-filter-summary [data-summary-path="${editTarget.path.join('.')}"]`) : null;
                        if (trigger) {
                            event.preventDefault();
                            trigger.focus({ preventScroll: true });
                        }
                    }}
                    onFocusOutside={(event) => event.preventDefault()}
                    onPointerDownOutside={(event) => {
                        if (nested.current.size > 0) event.preventDefault();
                    }}>
                    <div className="advanced-filter-heading">
                        <span id={titleId}>设置筛选条件</span>
                        <div className="advanced-filter-heading-status">
                            {dirty && <span className="advanced-filter-dirty" role="status">未应用修改</span>}
                            {queryFeedback?.visible && (!dirty || queryFeedback.pending || queryFeedback.failed) && (
                                <div className="advanced-filter-query-feedback" role="status" aria-live="polite">
                                    {queryFeedback.pending ? '更新中…' : queryFeedback.failed ? '更新失败，当前列表尚未更新' :
                                        queryFeedback.total === undefined ? '已应用 · 分组已更新' : `已应用 · 共 ${queryFeedback.total} ${queryFeedback.unitLabel ?? '条需求'}`}
                                    {queryFeedback.failed && !queryFeedback.pending && <button type="button" className="advanced-filter-button advanced-filter-text-button"
                                        aria-label="重试筛选查询" onClick={queryFeedback.onRetry}>重试</button>}
                                </div>
                            )}
                        </div>
                    </div>
                    <div className="advanced-filter-body">
                        <FilterEditingContext.Provider value={{ showErrors, setNestedOpen }}>
                            <AdvancedFilterBuilder {...builderProps} fields={fields} value={value} />
                        </FilterEditingContext.Provider>
                        {readOnlySection ? (
                            <section
                                className="mt-3 rounded-[8px] border border-solid border-[var(--color-line-divider-strong,var(--app-border))] bg-[var(--color-bg-primary,var(--app-surface))] p-3"
                                aria-label={`快捷筛选：${readOnlySection.title}`}
                                data-testid="quick-filter-read-only-section"
                            >
                                <div className="flex min-w-0 items-center justify-between gap-3">
                                    <div className="min-w-0 truncate text-[14px] font-semibold leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">
                                        {readOnlySection.title}
                                    </div>
                                    <span className="shrink-0 rounded-[4px] bg-[var(--color-bg-tertiary,var(--app-surface-alt))] px-2 py-1 text-[12px] leading-[1.3] text-[var(--color-text-text-secondary,var(--app-text-muted))]">
                                        快捷筛选 · 只读
                                    </span>
                                </div>
                                <div className="mt-1 text-[12px] leading-[1.3] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">
                                    {readOnlySection.description ?? '快捷筛选条件仅支持在快捷筛选中编辑'}
                                </div>
                                <div className="mt-3">
                                    {readOnlySection.value ? (
                                        <AdvancedFilterBuilder
                                            readOnly
                                            fields={fields}
                                            value={readOnlySection.value}
                                            onChange={() => undefined}
                                            searchUserOptions={builderProps.searchUserOptions}
                                            resolveUserOptions={builderProps.resolveUserOptions}
                                            loadFieldOptions={builderProps.loadFieldOptions}
                                        />
                                    ) : (
                                        <div className="text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">
                                            暂无有效筛选条件
                                        </div>
                                    )}
                                </div>
                            </section>
                        ) : null}
                    </div>
                    <div className="advanced-filter-footer">
                        {countFilterConditions(value) > 0 ? <button type="button"
                            className="advanced-filter-button advanced-filter-text-button advanced-filter-clear" onClick={() => { setShowErrors(false); onClear();
                                requestAnimationFrame(() => panelRef.current?.querySelector<HTMLElement>('[data-filter-group-actions] button')?.focus()); }}>
                            清空全部条件
                        </button> : <span />}
                        <div className="flex items-center gap-2">
                            <button type="button" className="advanced-filter-button" onClick={onCancel}>{queryFeedback && !dirty ? '关闭' : '取消'}</button>
                            <button type="button" className="advanced-filter-button advanced-filter-apply" aria-disabled={invalid || (dirty && queryFeedback?.pending) || undefined}
                                onClick={apply}>{dirty && queryFeedback?.pending ? '更新中…' : '应用'}</button>
                        </div>
                    </div>
                </Popover.Content>
            </Popover.Portal>
        </Popover.Root>
    );
}
