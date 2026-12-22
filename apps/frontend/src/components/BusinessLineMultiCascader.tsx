/**
 * @file src/components/BusinessLineMultiCascader.tsx
 * @module components
 * @description 业务线多选 Cascader；项目详情侧栏协作业务线等场景复用。
 * @owner miquel-fe
 */
import { MultiCascaderSelect, type CascaderOption, type MultiCascaderSelectProps } from '@/ui';
import type { CSSProperties, ReactNode } from 'react';
import { normalizeBusinessLineSelectionIds, type BusinessLineCascaderOption } from '@/api/parentBusinessApi';

export interface BusinessLineMultiCascaderProps {
    footerSection?: ReactNode;
    showSelected?: boolean;
    value?: string[];
    options: BusinessLineCascaderOption[];
    placeholder?: string;
    loading?: boolean;
    disabled?: boolean;
    allowClear?: boolean;
    className?: string;
    dropdownClassName?: string;
    dropdownPosition?: MultiCascaderSelectProps['position'];
    popoverWidth?: number | string;
    popoverMaxWidth?: number | string;
    matchTriggerWidth?: boolean;
    defaultDropdownOpened?: boolean;
    dropdownOpened?: boolean;
    variant?: string;
    optionClassName?: string;
    pillStyle?: CSSProperties;
    renderOption?: (props: { option: CascaderOption | string; checked: boolean }) => ReactNode;
    targetComponent?: (props: { onClick: (event?: React.MouseEvent<HTMLElement>) => void; onRemove: (value: string) => void; dropdownOpened?: boolean; disabled?: boolean; value: string[]; selectedOptions: CascaderOption[] }) => ReactNode;
    size?: 'small' | 'sm' | 'middle' | 'md' | 'large' | 'lg';
    zIndex?: number;
    withinPortal?: boolean;
    maxCount?: number;
    searchable?: boolean;
    searchPlaceholder?: string;
    flatSearch?: boolean;
    recentValues?: string[];
    searchInputHeight?: number;
    optionHeight?: number;
    selectProps?: MultiCascaderSelectProps['selectProps'];
    selectParentChildren?: boolean;
    selectionCheckboxes?: boolean;
    selectParentAsValue?: boolean;
    onChange?: (value?: string[]) => void;
    onBlur?: () => void;
    onDropdownClose?: () => void;
    onOpenChange?: (open: boolean) => void;
    captureEscape?: boolean;
}

function mapOptions(options: BusinessLineCascaderOption[]): CascaderOption[] {
    return options.map((option) => ({
        value: option.value,
        label: option.label,
        disabled: option.disabled,
        nonSelectable: option.nonSelectable,
        isLeaf: !option.children?.length,
        children: option.children?.length ? mapOptions(option.children) : undefined,
    }));
}

export function BusinessLineMultiCascader({
    value,
    footerSection,
    showSelected,
    options,
    placeholder,
    loading,
    disabled,
    allowClear = true,
    className,
    dropdownClassName,
    dropdownPosition,
    popoverWidth,
    popoverMaxWidth,
    optionClassName,
    matchTriggerWidth,
    size,
    targetComponent,
    zIndex,
    withinPortal,
    maxCount,
    searchable,
    searchPlaceholder,
    flatSearch,
    recentValues,
    searchInputHeight,
    optionHeight,
    renderOption,
    onChange,
    onBlur,
    onDropdownClose,
    onOpenChange,
    captureEscape,
    defaultDropdownOpened,
    dropdownOpened,
    selectParentChildren = false,
    selectionCheckboxes = !selectParentChildren,
    selectParentAsValue = true,
    selectProps,
}: BusinessLineMultiCascaderProps) {
    const normalizedValue = normalizeBusinessLineSelectionIds(options, value);
    const gateSize = size === 'small' || size === 'sm' ? 'sm' : size === 'large' || size === 'lg' ? 'lg' : 'md';
    return (
        <MultiCascaderSelect
            captureEscape={captureEscape}
            options={mapOptions(options)}
            footerSection={footerSection}
            showSelected={showSelected}
            value={normalizedValue}
            placeholder={placeholder}
            loading={loading}
            disabled={disabled}
            allowClear={allowClear}
            searchable={searchable}
            searchPlaceholder={searchPlaceholder}
            flatSearch={flatSearch}
            autoExpandSearch
            recentValues={recentValues}
            searchDivider={false}
            searchInputHeight={searchInputHeight}
            optionHeight={optionHeight}
            maxValues={maxCount}
            // 与单选保持一致，并为选中标记预留文字空间。
            columnWidth={240}
            maxWidth={popoverMaxWidth ?? popoverWidth ?? 'calc(100vw - 32px)'}
            position={dropdownPosition}
            matchTriggerWidth={matchTriggerWidth}
            defaultOpened={defaultDropdownOpened}
            opened={dropdownOpened}
            zIndex={zIndex}
            className={className}
            dropdownClassName={dropdownClassName}
            optionClassName={optionClassName}
            targetComponent={targetComponent}
            renderOption={renderOption
                ? (option, context) => renderOption({ option, checked: context.selected })
                : undefined}
            onChange={(nextValue) => onChange?.(nextValue)}
            onBlur={onBlur}
            onDropdownClose={onDropdownClose}
            onOpenChange={onOpenChange}
            selectProps={selectProps}
            size={gateSize}
            selectParentChildren={selectParentChildren}
            selectionCheckboxes={selectionCheckboxes}
            selectParentAsValue={selectParentAsValue}
            withinPortal={withinPortal}
        />
    );
}

BusinessLineMultiCascader.displayName = 'BusinessLineMultiCascader';
