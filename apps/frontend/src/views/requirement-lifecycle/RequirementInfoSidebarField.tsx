import { CascaderOptionLabel } from '@/ui/CascaderOptionViews';
import { usePropertySelectionDraft } from '@/ui/usePropertySelectionDraft';
import { propertyMenuProps } from '@/ui/propertyPresentation';
import { propertyCategoryPath, PROPERTY_SEARCH_CLASS } from '@/ui/propertyPresentation';
import { RequirementMultiValueCell } from '@/components/advanced-entity/RequirementMultiValueCell';
import { PropertyEmptyValue } from '@/ui/PropertyEmptyValue';
import { RequirementMultiValueProperty } from './RequirementMultiValueProperty';
import { PropertySelectionFeedback } from '@/ui/PropertySelectionFooter';
import { useEffect, useRef } from 'react';
import { PropertySearchSelect as SearchSelect, PropertyMultiSelect as SearchMultiSelect } from '@/ui/PropertySelect';
import { EmptyState } from '@/ui/EmptyState';
import { useSearchBoxAutoFocusClass } from '@/ui/SidebarUserSelect';
import { notifyRequirementDetailEditStart, useRequirementDetailEditReset } from './requirementDetailEditSession';
import { SidebarFieldTrigger, sidebarFieldValueTextClass, SIDEBAR_SELECT_OPTION_CLASS } from './requirementDetailSidebarRowLayout';
import {
    REQUIREMENT_REVIEW_TYPES, REQUIREMENT_REVIEW_COMPLEXITIES, REQUIREMENT_REVIEW_CLIENT_TYPES,
    formatRequirementInfoReviewComplexity, formatRequirementInfoReviewClientType,
    requirementInfoFieldEqual, type RequirementInfoFieldKey,
} from './work-item-execution-v5/requirementInfoReviewModel';

type FieldValue = string | string[];
interface RequirementInfoSidebarFieldProps {
    field: RequirementInfoFieldKey;
    value: FieldValue;
    readOnly?: boolean;
    saving?: boolean;
    onSave: (value: FieldValue) => Promise<unknown> | unknown;
}

/** Only the three independently editable basic-information properties use this editor. */
export function RequirementInfoSidebarField({ field, value, readOnly = false, saving = false, onSave }: RequirementInfoSidebarFieldProps) {
    const multiple = field === 'clientTypes';
    const label = field === 'requirementType' ? '分类' : field === 'complexity' ? '复杂度' : '所属端';
    const choices = field === 'requirementType' ? REQUIREMENT_REVIEW_TYPES : field === 'complexity' ? REQUIREMENT_REVIEW_COMPLEXITIES : REQUIREMENT_REVIEW_CLIENT_TYPES;
    const format = field === 'complexity' ? formatRequirementInfoReviewComplexity : field === 'clientTypes' ? formatRequirementInfoReviewClientType : (item: string) => propertyCategoryPath(item.trim());
    const triggerRef = useRef<HTMLButtonElement>(null);
    const { opened, draft, error, localSaving, openedRef, savingRef, open, cancel, commit, updateDraft } = usePropertySelectionDraft({
        closeOnCommit: true, value, onSave, equal: requirementInfoFieldEqual, readOnly, saving, triggerRef,
        onOpen: notifyRequirementDetailEditStart,
    });
    const searchFocusClass = useSearchBoxAutoFocusClass(opened && choices.length > 6);
    useRequirementDetailEditReset(() => { if (openedRef.current) { if (multiple) void commit(undefined, false); else cancel(false); } });
    const selected = opened || localSaving || error ? draft : value;
    const selectedItems = Array.isArray(selected) ? selected : [selected];
    const display = selectedItems.map(format).filter(Boolean).join('、');
    const data: Array<{ value: string; label: string; disabled?: boolean }> = choices.map((item) => ({ value: item, label: format(item) }));
    for (const item of selectedItems) {
        if (item.trim() && !data.some((option) => option.value === item)) data.push({ value: item, label: format(item), disabled: !multiple });
    }
    const searchable = data.length > 6;
    useEffect(() => {
        if (!opened || searchable) return;
        let attempts = 0;
        const timer = window.setInterval(() => {
            const menu = document.querySelector(`.${searchFocusClass}`);
            const option = menu?.querySelector<HTMLElement>('[role="option"][aria-selected="true"]:not([data-combobox-disabled])') ?? menu?.querySelector<HTMLElement>('[role="option"]:not([data-combobox-disabled])');
            if (option && option.getClientRects().length) {
                option.tabIndex = -1; option.focus(); window.clearInterval(timer);
            } else if (++attempts >= 40) window.clearInterval(timer);
        }, 50);
        return () => window.clearInterval(timer);
    }, [opened, searchable, searchFocusClass]);
    const disabled = readOnly || saving || localSaving;
    const props = {
        data, disabled, dropdownOpened: opened,
        onDropdownOpen: open,
        onDropdownClose: () => { if (openedRef.current) { if (multiple) void commit(undefined, false); else cancel(false); } },
        targetComponent: ({ onClick }: { onClick: () => void }) => (
            <SidebarFieldTrigger buttonRef={triggerRef} label={label} aria-label={`编辑${label}`} readOnly={disabled} onClick={onClick}
                innerClassName={opened ? 'property-value-editing bg-[var(--color-cmpt-button-soft,#f5f6f7)]' : undefined}>
                {multiple ? <RequirementMultiValueCell compact preview previewDisabled={opened} label={label} emptyLabel={`${readOnly ? '未设置' : '选择'}${label}`} tone="neutral" values={selectedItems.filter(id => format(id).trim()).map(id => ({ id, label: format(id) }))} /> : display ? <CascaderOptionLabel text={display} disabled={opened} zIndex={1400} className={sidebarFieldValueTextClass()}>{display}</CascaderOptionLabel> : <PropertyEmptyValue field={label} readOnly={readOnly} />}
            </SidebarFieldTrigger>
        ),
        withSearchBox: searchable, triggerSearchBoxFocus: searchable, withCloseButton: false,
        searchPlaceholder: `搜索${label}`, ...propertyMenuProps(), dropdownPosition: 'bottom-start' as const,
        maxDropdownHeight: 300, withinPortal: true, zIndex: 1300,
        classNames: { option: SIDEBAR_SELECT_OPTION_CLASS, dropdown: `${PROPERTY_SEARCH_CLASS} ${searchFocusClass}` },
        nothingFound: <EmptyState variant="compact" label="无匹配结果" className="justify-center px-2 py-3" />,
    };
    const onChange = (next: FieldValue) => {
        if (disabled || savingRef.current) return;
        // Review-required properties cannot be cleared once selected.
        if (Array.isArray(next) ? next.length === 0 : !next.trim()) return;
        updateDraft(next);
        if (!multiple) void commit(next);
    };
    if (!opened && multiple) return <><RequirementMultiValueProperty label={label} tone="neutral" values={[...new Set(selectedItems)].filter(id => format(id).trim()).map(id => ({ id, label: format(id) }))} readOnly={disabled} onEdit={props.onDropdownOpen} buttonRef={triggerRef}
        removeDisabled={new Set(selectedItems).size <= 1}
        onRemove={readOnly ? undefined : id => {
            if (disabled || savingRef.current) return;
            const next = selectedItems.filter(item => item !== id);
            if (!next.length) return;
            open(); updateDraft(next); void commit(next, false);
        }} /><PropertySelectionFeedback saving={saving || localSaving} error={error} onRetry={() => void commit(undefined, false)} /></>;
    if (!opened) return <>{props.targetComponent({ onClick: props.onDropdownOpen })}<PropertySelectionFeedback saving={saving || localSaving} error={error} onRetry={() => void commit(undefined, false)} /></>;
    return <div onKeyDownCapture={(event) => {
        if (event.nativeEvent.isComposing) return;
        if (!searchable && ['ArrowDown', 'ArrowUp', 'Home', 'End', 'Enter', ' '].includes(event.key)) {
            const options = Array.from(document.querySelectorAll<HTMLElement>(`.${searchFocusClass} [role="option"]:not([data-combobox-disabled])`));
            const current = options.indexOf(document.activeElement as HTMLElement);
            if (current >= 0) {
                event.preventDefault(); event.stopPropagation();
                if (event.key === 'Enter' || event.key === ' ') options[current].click();
                else {
                    const next = event.key === 'Home' ? 0 : event.key === 'End' ? options.length - 1 : (current + (event.key === 'ArrowDown' ? 1 : -1) + options.length) % options.length;
                    options[next].tabIndex = -1; options[next].focus(); options[next].scrollIntoView({ block: 'nearest' });
                }
            }
            return;
        }
        if (event.key !== 'Escape') return;
        event.preventDefault(); event.stopPropagation();
        if (savingRef.current || saving) return;
        if (multiple) void commit(); else cancel();
    }}>
        {multiple
            ? <SearchMultiSelect {...props} value={draft as string[]} onChange={onChange} />
            : <SearchSelect {...props} allowDeselect={false} value={(draft as string) || null} onChange={(next: string | null) => onChange(next ?? '')} />}
    </div>;
}
