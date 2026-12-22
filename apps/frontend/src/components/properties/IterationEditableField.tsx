import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { PropertyEmptyValue } from '@/ui/PropertyEmptyValue';
import { PropertySelect } from '@/ui/PropertySelect';
import { PropertyMenuFeedback as SidebarSelectNothingFound } from '@/ui/PropertyMenuFeedback';
import { CascaderOptionLabel } from '@/ui/CascaderOptionViews';
import { PropertyOptionCheck } from '@/ui/PropertyIcons';
import { usePropertyEditFocus } from '@/ui/usePropertyEditFocus';
import { useSidebarFieldPointerDismiss, SidebarFieldClearButton } from '@/ui/PropertyFieldDismiss';
import { RequirementIterationIcon } from '@/views/requirement-lifecycle/RequirementIterationIcon';
import { resolveRequirementIterationIconState } from '@/views/requirement-lifecycle/resolveRequirementIterationIcon';
import { notifyRequirementDetailEditStart, useRequirementDetailEditReset } from '@/views/requirement-lifecycle/requirementDetailEditSession';
import { SIDEBAR_FIELD_LEADING_CLASS, SIDEBAR_SELECT_SEARCH_DROPDOWN_CLASS, SIDEBAR_SELECT_TRANSPARENT_INPUT_CLASS, SidebarFieldEditor, SidebarFieldSelectSlot, SidebarFieldTrigger, sidebarFieldValueTextClass } from '@/views/requirement-lifecycle/requirementDetailSidebarRowLayout';

export interface PropertyIterationOption {
    value: string;
    label: string;
    startDate?: string;
    endDate?: string;
}

export function IterationEditableField({
    value,
    displayValue,
    emptyDisplay,
    options,
    loading,
    error,
    onRetry,
    disabled,
    editable,
    iterationEnabled,
    placeholder,
    onChange,
    label = '所属迭代',
}: {
    value?: string;
    displayValue: string;
    emptyDisplay: string;
    options: PropertyIterationOption[];
    loading?: boolean;
    error?: boolean;
    onRetry?: () => void;
    disabled?: boolean;
    editable?: boolean;
    iterationEnabled?: boolean;
    placeholder: string;
    onChange?: (iterationId: string) => void;
    label?: string;
}) {
    const [editing, setEditing] = useState(false);
    const triggerRef = usePropertyEditFocus(editing);
    const [searchValue, setSearchValue] = useState('');
    const editorRef = useRef<HTMLDivElement>(null);
    const selectedOption = options.find((option) => option.value === value);
    const selectedIconState = resolveRequirementIterationIconState({
        enabled: iterationEnabled,
        startDate: selectedOption?.startDate,
        endDate: selectedOption?.endDate,
    });
    const displayedOptions = useMemo(() => {
        const keyword = searchValue.trim().toLowerCase();
        if (!keyword) return options;
        return options.filter((option) => option.label.toLowerCase().includes(keyword));
    }, [options, searchValue]);

    const closeEditing = useCallback(() => {
        setSearchValue('');
        setEditing(false);
    }, []);

    useRequirementDetailEditReset(closeEditing);
    useEffect(() => {
        if (!editable || disabled) closeEditing();
    }, [editable, disabled, loading, closeEditing]);

    const clearSelection = useCallback(() => {
        if (editable && !disabled && value) onChange?.('');
        closeEditing();
    }, [closeEditing, disabled, editable, onChange, value]);

    useSidebarFieldPointerDismiss({
        editing,
        containerRef: editorRef,
        onClear: clearSelection,
        onDismiss: closeEditing,
    });
    const emptyHint = loading ? '正在加载迭代…' : error ? '迭代加载失败，请重试' : !editable || disabled ? emptyDisplay : '选择迭代';
    const leadingIcon = (
        <span className={SIDEBAR_FIELD_LEADING_CLASS}>
            <RequirementIterationIcon state={selectedIconState} />
        </span>
    );

    if (editing) {
        const canClear = Boolean(value);
        return (
            <SidebarFieldEditor onCancel={closeEditing} ref={editorRef} withClear={canClear} label={label}>
                <SidebarFieldSelectSlot
                    leading={leadingIcon}
                    label={value ? displayValue : '选择迭代'}
                    labelClassName={sidebarFieldValueTextClass(!value)}
                >
                    <PropertySelect
                        menuKind="iteration"
                        dropdownPosition="bottom-end"
                        value={value || null}
                        data={error ? [] : displayedOptions}
                        loading={loading}
                        disabled={disabled}
                        allowDeselect
                        defaultDropdownOpened
                        className="h-full w-full"
                        classNames={{
                            dropdown: SIDEBAR_SELECT_SEARCH_DROPDOWN_CLASS,
                            input: SIDEBAR_SELECT_TRANSPARENT_INPUT_CLASS,
                            section: '!hidden',
                        }}
                        search={{ value: searchValue, onChange: setSearchValue, placeholder: "搜索迭代" }}
                        renderOption={({ option, checked }) => {
                            const optionValue = typeof option === 'string' ? option : option.value;
                            const optionLabel = typeof option === 'string' ? option : option.label ?? option.value;
                            const matched = options.find((item) => item.value === optionValue);
                            return (
                                <span className="flex w-full min-w-0 items-center gap-2">
                                    <RequirementIterationIcon
                                        state={resolveRequirementIterationIconState({
                                            enabled: true,
                                            startDate: matched?.startDate,
                                            endDate: matched?.endDate,
                                        })}
                                    />
                                    <CascaderOptionLabel text={optionLabel} zIndex={1700}>{optionLabel}</CascaderOptionLabel>
                                    <span className="inline-flex size-4 shrink-0 items-center justify-center text-[var(--color-text-text-primary,#303236)]">
                                        <PropertyOptionCheck checked={checked} />
                                    </span>
                                </span>
                            );
                        }}
                        placeholder={value ? placeholder : '选择迭代'}
                        nothingFound={<SidebarSelectNothingFound loading={loading} error={error} onRetry={onRetry} label={searchValue ? '无匹配结果' : '暂无可用迭代'} />}
                        onChange={(iterationId: string | null) => {
                            if (!editable || disabled) return;
                            onChange?.(iterationId || '');
                            closeEditing();
                        }}
                        onDropdownClose={closeEditing}
                    />
                </SidebarFieldSelectSlot>
                {canClear ? <SidebarFieldClearButton ariaLabel="清除迭代" onClear={clearSelection} /> : null}
            </SidebarFieldEditor>
        );
    }

    return (
        <SidebarFieldTrigger buttonRef={triggerRef}
            label={label}
            editable={Boolean(editable && !disabled && !loading)}
            onClick={() => {
                if (!editable || disabled || loading) return;
                notifyRequirementDetailEditStart();
                setSearchValue('');
                setEditing(true);
            }}
            aria-label="选择迭代"
            hint={!value ? loading ? '正在加载迭代…' : error ? '加载失败，点击重试' : disabled ? emptyDisplay : undefined : undefined}
        >
            {leadingIcon}
            <span className={sidebarFieldValueTextClass(!value)}>
                {value ? displayValue : <PropertyEmptyValue label={emptyHint} />}
            </span>
        </SidebarFieldTrigger>
    );
}
