import type { SelectProps } from '@gate/gate-ui';
import {
    type BusinessLineCascaderOption,
    resolveBusinessLineCascaderPath,
} from '@/api/parentBusinessApi';
import { CascaderSelect, type CascaderOption, type CascaderSelectProps } from '@/ui';

export interface BusinessLineCascaderProps {
    value?: string;
    options: BusinessLineCascaderOption[];
    placeholder?: string;
    loading?: boolean;
    disabled?: boolean;
    allowClear?: boolean;
    defaultOpened?: boolean;
    searchable?: boolean;
    searchPlaceholder?: string;
    flatSearch?: boolean;
    recentValues?: string[];
    searchInputHeight?: number;
    optionHeight?: number;
    withinPortal?: boolean;
    className?: string;
    panelClassName?: CascaderSelectProps['panelClassName'];
    variant?: string;
    type?: SelectProps['type'];
    size?: SelectProps['size'];
    selectProps?: Partial<SelectProps>;
    maxWidth?: number | string;
    matchTriggerWidth?: boolean;
    zIndex?: number;
    testId?: string;
    position?: CascaderSelectProps['position'];
    renderValue?: CascaderSelectProps['renderValue'];
    onChange?: (value?: string) => void;
    onDropdownClose?: () => void;
    /** 下拉开合都会回调；只关心关闭用 onDropdownClose 即可 */
    onOpenChange?: (opened: boolean) => void;
}

function mapBusinessLineOptions(options: BusinessLineCascaderOption[]): CascaderOption[] {
    return options.map((option) => ({
        value: option.value,
        label: option.label,
        disabled: option.disabled,
        nonSelectable: option.nonSelectable,
        children: option.children?.length ? mapBusinessLineOptions(option.children) : undefined,
        isLeaf: !option.children?.length,
    }));
}

export function BusinessLineCascader({
    value,
    options,
    placeholder,
    loading = false,
    disabled = false,
    allowClear = true,
    defaultOpened,
    searchable,
    searchPlaceholder,
    flatSearch,
    recentValues,
    searchInputHeight,
    optionHeight,
    withinPortal,
    className,
    panelClassName,
    type = 'secondary',
    size = 'md',
    selectProps,
    maxWidth = 'calc(100vw - 32px)',
    matchTriggerWidth,
    zIndex = 1200,
    testId,
    position,
    renderValue,
    onChange,
    onDropdownClose,
    onOpenChange,
}: BusinessLineCascaderProps) {
    const cascaderValue = resolveBusinessLineCascaderPath(options, value) ?? [];

    return (
        <CascaderSelect
            value={cascaderValue}
            options={mapBusinessLineOptions(options)}
            placeholder={placeholder}
            disabled={disabled || loading}
            defaultOpened={defaultOpened}
            searchable={searchable}
            searchPlaceholder={searchPlaceholder}
            flatSearch={flatSearch}
            autoExpandSearch
            recentValues={recentValues}
            searchDivider={false}
            searchInputHeight={searchInputHeight}
            optionHeight={optionHeight}
            className={className}
            panelClassName={panelClassName}
            emptyText={loading ? '加载中...' : '暂无可用业务线'}
            withinPortal={withinPortal}
            // 二、三级名称需要为共同前缀后的区分信息留出空间。
            columnWidth={240}
            maxWidth={maxWidth}
            matchTriggerWidth={matchTriggerWidth}
            zIndex={zIndex}
            position={position}
            data-testid={testId}
            renderValue={renderValue}
            selectProps={{
                ...selectProps,
                type,
                size,
                clearable: allowClear,
            }}
            onChange={(path) => onChange?.(path[path.length - 1])}
            onOpenChange={(open) => {
                onOpenChange?.(open);
                if (!open) onDropdownClose?.();
            }}
        />
    );
}
