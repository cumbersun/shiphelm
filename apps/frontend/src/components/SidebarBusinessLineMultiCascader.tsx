import { useRecentBusinessLines } from './useRecentBusinessLines';
import { SIDEBAR_BUSINESS_OPTION_HEIGHT, SIDEBAR_BUSINESS_SEARCH_HEIGHT, SIDEBAR_BUSINESS_PANEL_CLASS } from './sidebarBusinessLinePresentation';
import { PropertyOptionCheck } from '@/ui/PropertyIcons';
import { BusinessLineMultiCascader, type BusinessLineMultiCascaderProps } from './BusinessLineMultiCascader';
import { OverflowTooltipText } from '@/ui/OverflowTooltipText';

// 详情页协作业务线使用紧凑级联菜单，触发器及草稿保存仍由各页面负责。

export function SidebarBusinessLineMultiCascader(props: BusinessLineMultiCascaderProps) {
    const { recentValues, remember } = useRecentBusinessLines();
    return (
        <BusinessLineMultiCascader
            {...props}
            size="sm"
            defaultDropdownOpened
            searchable
            showSelected={false}
            recentValues={recentValues}
            onChange={next => {
                const added = (next ?? []).filter(id => !props.value?.includes(id));
                if (added.length && !props.footerSection) remember(added);
                props.onChange?.(next);
            }}
            searchPlaceholder={props.searchPlaceholder ?? '搜索业务线'}
            searchInputHeight={SIDEBAR_BUSINESS_SEARCH_HEIGHT}
            optionHeight={SIDEBAR_BUSINESS_OPTION_HEIGHT}
            dropdownPosition="bottom-end"
            popoverMaxWidth="calc(100vw - 32px)"
            withinPortal
            dropdownClassName={SIDEBAR_BUSINESS_PANEL_CLASS}
            renderOption={({ option, checked }) => {
                const normalized = typeof option === 'string' ? { value: option, label: option } : option;
                const optionLabel = String(normalized.label ?? normalized.value);
                return (
                    <span className="flex min-w-0 w-full flex-1 items-center gap-2 pr-2">
                        <OverflowTooltipText className="min-w-0 flex-1 truncate">{optionLabel}</OverflowTooltipText>
                        <span className="inline-flex size-4 shrink-0 items-center justify-center text-[var(--color-text-text-primary,#303236)]">
                            <PropertyOptionCheck checked={checked} />
                        </span>
                    </span>
                );
            }}
        />
    );
}
