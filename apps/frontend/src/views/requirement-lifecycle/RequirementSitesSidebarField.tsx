import { usePropertySelectionDraft, propertySelectionEqual } from '@/ui/usePropertySelectionDraft';
import { propertyMenuProps } from '@/ui/propertyPresentation';
import { PROPERTY_SEARCH_CLASS } from '@/ui/propertyPresentation';
import { RequirementMultiValueCell } from '@/components/advanced-entity/RequirementMultiValueCell';
import { RequirementMultiValueProperty } from './RequirementMultiValueProperty';
import { PropertySelectionFeedback } from '@/ui/PropertySelectionFooter';
import { useRef, useState } from 'react';
import { PropertyMultiSelect as SearchMultiSelect } from '@/ui/PropertySelect';
import { EmptyState } from '@/ui/EmptyState';
import { useSearchBoxAutoFocusClass } from '@/ui/SidebarUserSelect';
import { notifyRequirementDetailEditStart, useRequirementDetailEditReset } from './requirementDetailEditSession';
import { SidebarFieldTrigger, SIDEBAR_SELECT_OPTION_CLASS } from './requirementDetailSidebarRowLayout';
import { REQUIREMENT_REVIEW_SITES, REQUIREMENT_REVIEW_SITE_LABELS, REQUIREMENT_REVIEW_SITES_TOOLTIP, toggleRequirementInfoReviewSiteSelection } from './work-item-execution-v5/requirementInfoReviewModel';

interface RequirementSitesSidebarFieldProps {
    value?: string[];
    regional?: boolean;
    required?: boolean;
    readOnly?: boolean;
    saving?: boolean;
    onSave: (value: string[]) => Promise<unknown> | unknown;
}

/** Site selection saves independently; historical empty site values remain editable. */
export function RequirementSitesSidebarField({
    value = [], regional = false, required = false, readOnly = false, saving = false, onSave,
}: RequirementSitesSidebarFieldProps) {
    const label = '所属站点';
    const labelNode = required ? <>所属站点<span className="ml-0.5 text-[var(--color-text-danger)]">*</span></> : label;
    const keepOne = !regional || required;
    const options: Array<{ value: string; label: string }> = REQUIREMENT_REVIEW_SITES.filter(site => !regional || site !== 'NONE').map((value) => ({ value, label: REQUIREMENT_REVIEW_SITE_LABELS[value] }));
    const triggerRef = useRef<HTMLButtonElement>(null);
    const [lastSiteError, setLastSiteError] = useState(false);
    const { opened, draft, error, localSaving, draftRef, openedRef, savingRef, open, commit, updateDraft } = usePropertySelectionDraft({
        closeOnCommit: true, value, onSave, equal: propertySelectionEqual, readOnly, saving, triggerRef,
        onOpen: notifyRequirementDetailEditStart,
    });
    const searchFocusClass = useSearchBoxAutoFocusClass(opened);
    useRequirementDetailEditReset(() => { if (openedRef.current) void commit(undefined, false); });
    const selected = opened || localSaving || error ? draft : value;
    const data = [...options];
    for (const item of selected) {
        if (item.trim() && !data.some((option) => option.value === item)) data.push({ value: item, label: item });
    }
    const disabled = readOnly || saving || localSaving;
    const props = {
        data,
        disabled,
        dropdownOpened: opened,
        onDropdownOpen: () => { setLastSiteError(false); open(); },
        onDropdownClose: () => { setLastSiteError(false); if (openedRef.current) void commit(undefined, false); },
        targetComponent: ({ onClick }: { onClick: () => void }) => (
            <SidebarFieldTrigger buttonRef={triggerRef}
                label={<span title={REQUIREMENT_REVIEW_SITES_TOOLTIP}>{labelNode}</span>}
                aria-label={`编辑${label}`}
                readOnly={disabled}
                innerClassName={opened ? 'property-value-editing bg-[var(--color-cmpt-button-soft,#f5f6f7)]' : undefined}
                onClick={onClick}
            >
                <RequirementMultiValueCell compact preview previewDisabled={opened} label={label} tone="neutral" values={selected.filter(Boolean).map(id => ({ id, label: options.find(option => option.value === id)?.label ?? id }))} />
            </SidebarFieldTrigger>
        ),
        withSearchBox: true,
        triggerSearchBoxFocus: true,
        withCloseButton: false,
        searchPlaceholder: `搜索${label}`,
        ...propertyMenuProps(),
        dropdownPosition: 'bottom-start' as const,
        maxDropdownHeight: 300,
        withinPortal: true,
        zIndex: 1300,
        classNames: { option: SIDEBAR_SELECT_OPTION_CLASS, dropdown: `${PROPERTY_SEARCH_CLASS} ${searchFocusClass}` },
        nothingFound: <EmptyState variant="compact" label="无匹配结果" className="justify-center px-2 py-3" />,

    };
    if (!opened && required && !selected.length) return <SidebarFieldTrigger
        buttonRef={triggerRef} label={labelNode} aria-label="编辑所属站点" readOnly={disabled} onClick={open}
    ><span className="text-[var(--color-text-danger)]">待填（必填）</span></SidebarFieldTrigger>;
    if (!opened) return <><RequirementMultiValueProperty label={label} labelContent={labelNode} tone="neutral" values={[...new Set(selected)].filter(Boolean).map(id => ({ id, label: options.find(option => option.value === id)?.label ?? id }))} readOnly={disabled} onEdit={props.onDropdownOpen} buttonRef={triggerRef}
        removeDisabled={keepOne && new Set(selected).size <= 1}
        onRemove={readOnly ? undefined : id => {
            if (disabled || savingRef.current) return;
            const next = selected.filter(item => item !== id);
            if (!next.length && keepOne) return;
            open(); updateDraft(next); void commit(next, false);
        }} /><PropertySelectionFeedback saving={saving || localSaving} error={error} onRetry={() => void commit(undefined, false)} /></>;
    return (
        <div onKeyDownCapture={(event) => {
            if (event.key !== 'Escape' || event.nativeEvent.isComposing) return;
            event.preventDefault();
            event.stopPropagation();
            if (savingRef.current || saving) return;
            void commit();
        }}>
            <SearchMultiSelect {...props} value={draft} onChange={(next) => {
                if (disabled || savingRef.current) return;
                if (next.length === 0 && keepOne) {
                    if (required) setLastSiteError(true);
                    return;
                }
                setLastSiteError(false);
                const added = next.find((site) => !draftRef.current.includes(site));
                updateDraft(added ? toggleRequirementInfoReviewSiteSelection(draftRef.current, added) : next);
            }} />
            {lastSiteError && <span className="text-[12px] text-[var(--color-text-text-error)]" role="alert">所属站点为必填，至少保留 1 个站点</span>}
        </div>
    );
}
