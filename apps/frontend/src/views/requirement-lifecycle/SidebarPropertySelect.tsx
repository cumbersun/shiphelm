import { useEffect, useRef, useState, type ReactNode } from 'react';
import { Avatar, SearchSelect, SearchMultiSelect, Checkbox } from '@gate/gate-ui';
import { useUserPickerOrder, pickAddedUserIds } from '@/ui/useUserPickerOrder';
import { InlineLoading } from '@/ui/InlineLoading';
import { EmptyState } from '@/ui/EmptyState';
import { useSearchBoxAutoFocusClass, SidebarUserOptionRow } from '@/ui/SidebarUserSelect';
import { notifyRequirementDetailEditStart, useRequirementDetailEditReset } from './requirementDetailEditSession';
import { SidebarFieldRow, SidebarFieldTrigger, SIDEBAR_FIELD_LABEL_CLASS, sidebarFieldValueTextClass, SIDEBAR_SELECT_OPTION_CLASS } from './requirementDetailSidebarRowLayout';
type FieldValue = string | string[];

/** Shared property selector: stable display row, searchable menu, save on selection/close. */
export function SidebarPropertySelect({ label, name, value, options, multiple = false, userOptions = false, readOnly = false, saving = false, closeWhileSaving = false, onSave, onDraftChange, normalize, onEditingChange }: {
    label: ReactNode; name: string; value: FieldValue;
    options: Array<{ value: string; label: string; avatarUrl?: string; disabled?: boolean }>;
    multiple?: boolean; userOptions?: boolean; readOnly?: boolean; saving?: boolean; closeWhileSaving?: boolean;
    onSave: (value: FieldValue) => Promise<unknown> | unknown;
    onEditingChange?: (editing: boolean) => void;
    onDraftChange?: (value: FieldValue) => void;
    normalize?: (next: FieldValue, previous: FieldValue) => FieldValue;
}) {
    const [opened, updateOpened] = useState(false);
    const setOpened = (next: boolean) => { onEditingChange?.(next); updateOpened(next); };
    const [draft, setDraft] = useState(value);
    const [search, setSearch] = useState('');
    const { orderOptions, rememberPicks, recentOptions } = useUserPickerOrder();
    const [error, setError] = useState('');
    const [localSaving, setLocalSaving] = useState(false);
    const searchFocusClass = useSearchBoxAutoFocusClass(opened);
    const draftRef = useRef(value);
    const baselineRef = useRef(value);
    const openedRef = useRef(false);
    const savingRef = useRef(false);
    const cancelledRef = useRef(false);
    const mountedRef = useRef(true);
    useEffect(() => { mountedRef.current = true; return () => { mountedRef.current = false; }; }, []);
    useEffect(() => {
        if (openedRef.current || savingRef.current) return;
        draftRef.current = value;
        baselineRef.current = value;
        setDraft(value);
    }, [value]);
    const updateDraft = (next: FieldValue) => { draftRef.current = next; setDraft(next); onDraftChange?.(next); setError(''); };
    const close = () => { openedRef.current = false; setOpened(false); setError(''); };
    const commit = async (next = draftRef.current) => {
        if (savingRef.current || saving) return;
        if (readOnly || cancelledRef.current) { close(); return; }
        if (JSON.stringify(Array.isArray(next) ? [...next].sort() : next) === JSON.stringify(Array.isArray(baselineRef.current) ? [...baselineRef.current].sort() : baselineRef.current)) { close(); return; }
        savingRef.current = true;
        setLocalSaving(true);
        if (closeWhileSaving) close();
        try {
            await onSave(next);
            if (!mountedRef.current) return;
            baselineRef.current = next;
            close();
        } catch {
            if (!mountedRef.current) return;
            setError('保存失败，请重试');
            if (!closeWhileSaving) { openedRef.current = true; setOpened(true); }
        } finally {
            savingRef.current = false;
            if (mountedRef.current) setLocalSaving(false);
        }
    };
    useRequirementDetailEditReset(() => { if (openedRef.current) void commit(); });
    useEffect(() => { if (readOnly) { openedRef.current = false; setOpened(false); } }, [readOnly]);
    const selected = opened ? draft : value;
    const selectedItems = Array.isArray(selected) ? selected : [selected];
    let data = [...options];
    for (const item of selectedItems) {
        if (item.trim() && !data.some(option => option.value === item)) {
            const recent = userOptions ? recentOptions.find(option => option.value === item) : undefined;
            data.push({ ...recent, value: item, label: recent?.label || item, disabled: !multiple });
        }
    }
    if (userOptions) data = orderOptions(data, { selectedIds: selectedItems, searching: Boolean(search.trim()) });
    const display = selectedItems.map(item => data.find(option => option.value === item)?.label || item).filter(Boolean).join('、');
    const disabled = readOnly || saving || localSaving;
    const props = {
        data, disabled, dropdownOpened: opened,
        ...(userOptions ? {
            noDefaultCheckIcon: true,
            onSearchChange: setSearch,
            renderOption: ({ option }: { option: string | { value: string; label?: string } }) => {
                const id = typeof option === 'string' ? option : option.value;
                const user = data.find(item => item.value === id);
                return <SidebarUserOptionRow avatarUrl={user?.avatarUrl} label={user?.label || id}
                    trailing={<Checkbox size={16} checked={selectedItems.includes(id)} readOnly className="pointer-events-none ml-auto shrink-0" />} />;
            },
        } : {}),
        onDropdownOpen: () => {
            if (disabled || savingRef.current) return;
            notifyRequirementDetailEditStart();
            cancelledRef.current = false;
            setSearch('');
            baselineRef.current = value;
            updateDraft(value);
            openedRef.current = true;
            setOpened(true);
        },
        onDropdownClose: () => { if (openedRef.current) void commit(); },
        targetComponent: ({ onClick }: { onClick: () => void }) => (
            <SidebarFieldTrigger aria-label={`编辑${name}`} readOnly={disabled} onClick={onClick}
                innerClassName={opened ? 'bg-[var(--color-cmpt-button-soft,#f5f6f7)]' : undefined}>
                {userOptions && display ? <span className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1">
                    {selectedItems.filter(Boolean).map(id => {
                        const user = data.find(item => item.value === id);
                        const name = user?.label || id;
                        return <span key={id} title={name} className="inline-flex min-w-0 items-center gap-1">
                            <span aria-hidden="true" className="inline-flex shrink-0"><Avatar size={16} src={user?.avatarUrl || null} name={name} rounded autoContrast>
                                {!user?.avatarUrl && name.slice(0, 1)}
                            </Avatar></span>
                            <span className={sidebarFieldValueTextClass(false)}>{name}</span>
                        </span>;
                    })}
                </span> : <span title={display || undefined} className={sidebarFieldValueTextClass(!display)}>{display || '—'}</span>}
            </SidebarFieldTrigger>
        ),
        withSearchBox: true, triggerSearchBoxFocus: true, withCloseButton: false,
        searchPlaceholder: `搜索${name}`, popoverWidth: 'target', dropdownPosition: 'bottom-start' as const,
        maxDropdownHeight: 300, withinPortal: true, zIndex: 1300,
        classNames: { option: SIDEBAR_SELECT_OPTION_CLASS, dropdown: searchFocusClass },
        nothingFound: <EmptyState variant="compact" />,
        footerSection: error ? <span role="alert" className="block px-2 py-1 text-[12px] text-[var(--function-error)]">{error}</span> : undefined,
    };
    const onChange = (next: FieldValue) => {
        if (disabled || savingRef.current) return;
        next = normalize?.(next, draftRef.current) ?? next;
        if (userOptions) {
            const previous = draftRef.current;
            rememberPicks(pickAddedUserIds(Array.isArray(previous) ? previous : [previous], Array.isArray(next) ? next : [next]), data);
        }
        updateDraft(next);
        if (!multiple) void commit(next);
    };
    return <SidebarFieldRow className="sidebar-property-select">
        <span data-sidebar-field-label="" className={SIDEBAR_FIELD_LABEL_CLASS}>{label}</span>
        <div className="min-w-0 flex-1" onKeyDownCapture={(event) => {
            if (event.key !== 'Escape') return;
            event.preventDefault(); event.stopPropagation();
            if (savingRef.current || saving) return;
            cancelledRef.current = true;
            updateDraft(baselineRef.current);
            close();
        }}>
            {!opened ? props.targetComponent({ onClick: props.onDropdownOpen }) : multiple
                ? <SearchMultiSelect {...props} value={draft as string[]} onChange={onChange} />
                : <SearchSelect {...props} value={(draft as string) || null} onChange={(next: string | null) => onChange(next ?? '')} />}
            {closeWhileSaving && error && <span role="status" className="text-[var(--function-error)]">{error}<button type="button" onClick={() => void commit()}>重试</button></span>}
        </div>
        {closeWhileSaving && localSaving && <span role="status" aria-label={`${name}保存中`} className="ml-auto inline-flex shrink-0 items-center"><InlineLoading /></span>}
    </SidebarFieldRow>;
}
