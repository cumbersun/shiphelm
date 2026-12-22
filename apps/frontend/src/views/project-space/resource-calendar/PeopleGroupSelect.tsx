/**
 * @file src/views/project-space/resource-calendar/PeopleGroupSelect.tsx
 * @module project-space/resource-calendar（资源日历）
 * @description 成员/群组多选器：支持搜索、已选/可选分组、filterTag 与 input 两种触发形态，被 ViewFormModal.tsx 与 ResourceCalendarBoard.tsx 引用。
 * @owner miquel-fe
 */
import { useDeferredValue, useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { Input, Popover, type InputRef } from 'antd';
import { Avatar } from '@gate/gate-ui';
import { IconSearch, IconX, IconChevronDown, IconCheck } from '@/ui/icons';
import { MANAGEMENT_TOOLBAR_BUTTON_CLASS_NAME } from '@/components/advanced-entity/managementListStyles';
import { PROPERTY_SEARCH_CLASS } from '@/ui/propertyPresentation';
import type { Dayjs } from 'dayjs';
import { useUsersQuery } from '@/api/requirementApi';
import { useUserGroupsQuery } from '@/api/userGroupApi';
import { InlineLoading } from '@/ui';
import { isInspectionUserLabel } from '@/ui/userPickerOrder';
import { useUserPickerOrder } from '@/ui/useUserPickerOrder';
import { useDropdownEscape } from '@/hooks/useDropdownEscape';
import {
    type PeopleGroupOption,
    type SelectOptionKind,
    type SelectTabKey,
} from './types';
import {
    encodeUserValue,
    getAvatarText,
    groupToOption,
    userToOption,
} from './utils';

function PeopleTagCloseIcon() {
    return <IconX size={12} stroke={1.5} aria-hidden />;
}

function PeopleSelectDownIcon({ className }: { className?: string }) {
    return <IconChevronDown size={14} stroke={1.5} className={className} aria-hidden />;
}

function PeopleOptionCheckIcon() {
    return <IconCheck size={16} stroke={1.5} className="resource-calendar-people-option-check" aria-hidden />;
}

function SelectedPeopleTag({
    option,
    measure = false,
    onRemove,
}: {
    option: PeopleGroupOption;
    measure?: boolean;
    onRemove?: (value: string) => void;
}) {
    return (
        <span
            data-measure-people-tag={measure ? '' : undefined}
            className="resource-calendar-people-tag"
            onMouseDown={measure ? undefined : (event) => {
                event.preventDefault();
                event.stopPropagation();
            }}
        >
            <Avatar
                size={18}
                src={option.avatarUrl || null}
                rounded
                bg={option.kind === 'group' ? 'var(--color-function-green, #12b76a)' : option.avatarUrl ? undefined : 'var(--color-cmpt-button-soft, #f5f6f7)'}
                className={option.kind === 'group' ? 'resource-calendar-people-avatar justify-center !text-white' : 'resource-calendar-people-avatar justify-center'}
            >
                {!option.avatarUrl && getAvatarText(option.label)}
            </Avatar>
            <span className="resource-calendar-people-tag-label">{option.label}</span>
            {measure ? (
                <span className="resource-calendar-people-tag-close">
                    <PeopleTagCloseIcon />
                </span>
            ) : (
                <button
                    type="button"
                    className="resource-calendar-people-tag-close"
                    aria-label={`移除 ${option.label}`}
                    onMouseDown={(event) => {
                        event.preventDefault();
                        event.stopPropagation();
                    }}
                    onClick={(event) => {
                        event.preventDefault();
                        event.stopPropagation();
                        onRemove?.(option.value);
                    }}
                >
                    <PeopleTagCloseIcon />
                </button>
            )}
        </span>
    );
}

function SelectedPeopleTagOverflow({
    options,
    onRemove,
}: {
    options: PeopleGroupOption[];
    onRemove: (value: string) => void;
}) {
    const containerRef = useRef<HTMLSpanElement>(null);
    const measureRef = useRef<HTMLSpanElement>(null);
    const [visibleCount, setVisibleCount] = useState(options.length);

    useEffect(() => {
        const container = containerRef.current;
        const measure = measureRef.current;
        if (!container || !measure) return undefined;

        const calculate = () => {
            const containerWidth = container.getBoundingClientRect().width;
            const pills = Array.from(measure.querySelectorAll<HTMLElement>('[data-measure-people-tag]'));
            const plus = measure.querySelector<HTMLElement>('[data-measure-people-plus]');
            const gap = Number.parseFloat(getComputedStyle(measure).columnGap) || 0;
            const outerWidth = (element: HTMLElement) => {
                const styles = getComputedStyle(element);
                return element.offsetWidth
                    + (Number.parseFloat(styles.marginInlineStart) || 0)
                    + (Number.parseFloat(styles.marginInlineEnd) || 0);
            };
            let used = 0;
            let count = 0;

            for (const pill of pills) {
                const nextWidth = outerWidth(pill) + (count > 0 ? gap : 0);
                const remainingCount = options.length - count - 1;
                const reserveWidth = remainingCount > 0 && plus ? outerWidth(plus) + gap : 0;
                if (used + nextWidth + reserveWidth > containerWidth) break;
                used += nextWidth;
                count += 1;
            }
            setVisibleCount(Math.max(0, count));
        };

        calculate();
        if (typeof ResizeObserver === 'undefined') return undefined;
        const observer = new ResizeObserver(calculate);
        observer.observe(container);
        return () => observer.disconnect();
    }, [options]);

    const visibleOptions = options.slice(0, visibleCount);
    const hiddenCount = options.length - visibleCount;

    return (
        <span ref={containerRef} className="resource-calendar-people-trigger-content">
            {visibleOptions.map((option) => (
                <SelectedPeopleTag key={option.value} option={option} onRemove={onRemove} />
            ))}
            {hiddenCount > 0 ? (
                <span className="resource-calendar-people-tag-overflow">{hiddenCount}+</span>
            ) : null}
            <span ref={measureRef} className="resource-calendar-people-tag-measure" aria-hidden="true">
                {options.map((option) => (
                    <SelectedPeopleTag key={option.value} option={option} measure />
                ))}
                <span data-measure-people-plus="" className="resource-calendar-people-tag-overflow">
                    {options.length}+
                </span>
            </span>
        </span>
    );
}

interface PeopleGroupSelectProps {
    value: string[];
    placeholder: string;
    spaceId?: string;
    initialOptions?: PeopleGroupOption[];
    pinnedOptions?: PeopleGroupOption[];
    scheduledDateRange?: [Dayjs, Dayjs] | null;
    triggerVariant?: 'input' | 'filterTag' | 'summary';
    triggerIcon?: ReactNode;
    showOptionGroups?: boolean;
    allowOptionDeselect?: boolean;
    onChange: (value: string[]) => void;
    onSelectedOptionsChange?: (options: PeopleGroupOption[]) => void;
    onDropdownOpenChange?: (open: boolean) => void;
}

export function PeopleGroupSelect({
    value,
    placeholder,
    spaceId,
    initialOptions = [],
    pinnedOptions = [],
    scheduledDateRange,
    triggerVariant = 'input',
    triggerIcon,
    showOptionGroups = false,
    allowOptionDeselect = true,
    onChange,
    onSelectedOptionsChange,
    onDropdownOpenChange,
}: PeopleGroupSelectProps) {
    const [open, setOpen] = useState(false);
    const [summaryExpanded, setSummaryExpanded] = useState(false);
    useEffect(() => {
        if (value.length <= 3) setSummaryExpanded(false);
    }, [value.length]);
    const openChangeRef = useRef(onDropdownOpenChange);
    openChangeRef.current = onDropdownOpenChange;
    useEffect(() => () => openChangeRef.current?.(false), []);
    const [activeTab, setActiveTab] = useState<SelectTabKey>('users');
    const [searchText, setSearchText] = useState('');
    const [cacheVersion, setCacheVersion] = useState(0);
    const [popupWidth, setPopupWidth] = useState<number>();
    const triggerRef = useRef<HTMLButtonElement>(null);
    const searchInputRef = useRef<InputRef>(null);
    const optionCacheRef = useRef<Map<string, PeopleGroupOption>>(new Map());
    const deferredSearchText = useDeferredValue(searchText.trim());
    const usersQuery = useUsersQuery({
        status: 'ACTIVE',
        spaceId,
        type: scheduledDateRange ? 'has_scheduled' : undefined,
        startDate: scheduledDateRange?.[0]?.format('YYYY-MM-DD'),
        endDate: scheduledDateRange?.[1]?.format('YYYY-MM-DD'),
        keyword: deferredSearchText,
        page: 1,
        pageSize: 30,
    }, { enabled: open });
    // Popover 内容关闭后不卸载，Input 的 autoFocus 只在首次生效；每次展开都手动聚焦搜索框
    useEffect(() => {
        if (!open) return undefined;
        const timer = window.setTimeout(() => searchInputRef.current?.focus(), 0);
        return () => window.clearTimeout(timer);
    }, [open]);
    const groupsQuery = useUserGroupsQuery({
        spaceId,
        page: 1,
        pageSize: 50,
    }, { enabled: open });

    useEffect(() => {
        const seedOptions = [...initialOptions, ...pinnedOptions];
        if (seedOptions.length === 0) return;
        let changed = false;
        seedOptions.forEach((option) => {
            const prev = optionCacheRef.current.get(option.value);
            optionCacheRef.current.set(option.value, option);
            if (!prev || prev.label !== option.label || prev.description !== option.description || prev.avatarUrl !== option.avatarUrl) {
                changed = true;
            }
        });
        if (changed) setCacheVersion((current) => current + 1);
    }, [initialOptions, pinnedOptions]);

    const { recentOptions, rememberPicks } = useUserPickerOrder();
    const userOptions = useMemo(() => {
        // 统一选人规则：屏蔽接口巡检账号；无搜索词时把最近选过的人排在前面
        const fromApi = (usersQuery.data?.list ?? [])
            .map((user) => userToOption(user))
            .filter((option) => !isInspectionUserLabel(option.label) || value.includes(option.value));
        // 按排期范围筛人时候选受限，不补本地记录
        if (deferredSearchText || scheduledDateRange) return fromApi;
        const byValue = new Map(fromApi.map((option) => [option.value, option]));
        const recent = recentOptions
            .filter((item) => !isInspectionUserLabel(item.label))
            .map((item): PeopleGroupOption => byValue.get(encodeUserValue(item.value)) ?? {
                value: encodeUserValue(item.value),
                label: item.label,
                kind: 'user',
                avatarUrl: item.avatarUrl,
            });
        const recentValues = new Set(recent.map((option) => option.value));
        return [...recent, ...fromApi.filter((option) => !recentValues.has(option.value))];
    }, [deferredSearchText, recentOptions, scheduledDateRange, usersQuery.data?.list, value]);

    const groupOptions = useMemo(() => {
        const keyword = deferredSearchText.toLowerCase();
        return (groupsQuery.data?.list ?? [])
            .filter((group) => !keyword || `${group.name} ${group.description ?? ''}`.toLowerCase().includes(keyword))
            .map((group) => groupToOption(group));
    }, [deferredSearchText, groupsQuery.data?.list]);

    useEffect(() => {
        let changed = false;
        [...userOptions, ...groupOptions].forEach((option) => {
            const prev = optionCacheRef.current.get(option.value);
            optionCacheRef.current.set(option.value, option);
            if (!prev || prev.label !== option.label || prev.description !== option.description || prev.avatarUrl !== option.avatarUrl) {
                changed = true;
            }
        });
        if (changed) setCacheVersion((current) => current + 1);
    }, [groupOptions, userOptions]);

    const allOptions = useMemo(() => {
        const map = new Map<string, PeopleGroupOption>(optionCacheRef.current);
        [...userOptions, ...groupOptions].forEach((option) => map.set(option.value, option));
        value.forEach((item) => {
            if (!map.has(item)) {
                map.set(item, {
                    value: item,
                    label: item.replace(/^(user|group):/, ''),
                    kind: item.startsWith('group:') ? 'group' : 'user',
                });
            }
        });
        return Array.from(map.values());
    }, [cacheVersion, groupOptions, userOptions, value]);
    const optionMatchesSearch = (option: PeopleGroupOption) => {
        const keyword = deferredSearchText.toLowerCase();
        if (!keyword) return true;
        return `${option.label} ${option.description ?? ''}`.toLowerCase().includes(keyword);
    };

    const visibleOptions = useMemo(() => {
        const sourceOptions = activeTab === 'users' ? userOptions : groupOptions;
        const optionKind: SelectOptionKind = activeTab === 'users' ? 'user' : 'group';
        const map = new Map<string, PeopleGroupOption>();
        pinnedOptions
            .filter((option) => option.kind === optionKind && optionMatchesSearch(option))
            .forEach((option) => map.set(option.value, option));
        sourceOptions
            .filter(optionMatchesSearch)
            .forEach((option) => map.set(option.value, option));
        const options = Array.from(map.values());
        // 已选的排在最前（分组模式下「已选」单独成组，这里不影响）
        return [
            ...options.filter((option) => value.includes(option.value)),
            ...options.filter((option) => !value.includes(option.value)),
        ];
    }, [activeTab, deferredSearchText, groupOptions, pinnedOptions, userOptions, value]);
    const loading = activeTab === 'users' ? usersQuery.isFetching : groupsQuery.isFetching;
    const selectedOptions: PeopleGroupOption[] = value.map((item) => allOptions.find((option) => option.value === item) ?? {
        value: item,
        label: item.replace(/^(user|group):/, ''),
        kind: item.startsWith('group:') ? 'group' : 'user',
    });
    const selectedSignature = JSON.stringify(selectedOptions);
    useEffect(() => {
        onSelectedOptionsChange?.(JSON.parse(selectedSignature) as PeopleGroupOption[]);
    }, [selectedSignature, onSelectedOptionsChange]);
    const selectedVisibleOptions = useMemo(() => {
        const optionKind: SelectOptionKind = activeTab === 'users' ? 'user' : 'group';
        const selectedMap = new Map<string, PeopleGroupOption>();
        pinnedOptions
            .filter((option) => option.kind === optionKind && value.includes(option.value))
            .forEach((option) => selectedMap.set(option.value, option));
        visibleOptions
            .filter((option) => option.kind === optionKind && value.includes(option.value))
            .forEach((option) => {
                if (!selectedMap.has(option.value)) selectedMap.set(option.value, option);
            });
        selectedOptions
            .filter((option) => option.kind === optionKind && !selectedMap.has(option.value))
            .forEach((option) => selectedMap.set(option.value, option));
        return Array.from(selectedMap.values());
    }, [activeTab, pinnedOptions, selectedOptions, value, visibleOptions]);
    const availableVisibleOptions = useMemo(() => {
        if (!showOptionGroups) return visibleOptions;
        return visibleOptions.filter((option) => !value.includes(option.value));
    }, [showOptionGroups, value, visibleOptions]);
    const hasOptionSearchText = deferredSearchText.length > 0;

    const toggleOption = (option: PeopleGroupOption) => {
        optionCacheRef.current.set(option.value, option);
        setCacheVersion((current) => current + 1);
        if (value.includes(option.value)) {
            if (allowOptionDeselect) {
                onChange(value.filter((item) => item !== option.value));
            }
            return;
        }
        if (option.kind === 'user') {
            const userId = option.value.replace(/^user:/, '');
            rememberPicks([userId], [{ value: userId, label: option.label, avatarUrl: option.avatarUrl }]);
        }
        onChange([...value, option.value]);
    };

    const renderOption = (option: PeopleGroupOption) => {
        const selected = value.includes(option.value);
        return (
            <button
                key={option.value}
                type="button"
                onMouseDown={(event) => {
                    event.preventDefault();
                }}
                onClick={() => toggleOption(option)}
                className={`resource-calendar-people-option flex items-center gap-2 text-left transition-colors ${
                    selected ? 'resource-calendar-people-option-selected' : ''
                }`}
            >
                <Avatar
                    size={26}
                    src={option.avatarUrl || null}
                    rounded
                    bg={option.kind === 'group' ? 'var(--color-function-green, #12b76a)' : option.avatarUrl ? undefined : 'var(--color-cmpt-button-soft, #f5f6f7)'}
                    className={option.kind === 'group' ? 'justify-center !text-white' : 'justify-center'}
                >
                    {!option.avatarUrl && getAvatarText(option.label)}
                </Avatar>
                <span className="min-w-0 flex flex-1 flex-col gap-1">
                    <span className="block truncate text-[13px] font-normal leading-[18px] text-[var(--color-text-text-primary,var(--app-text))]">{option.label}</span>
                    {option.description ? (
                        <span className="block truncate text-[12px] leading-[16px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">{option.description}</span>
                    ) : null}
                </span>
                {selected ? (
                    <PeopleOptionCheckIcon />
                ) : null}
            </button>
        );
    };

    const handleOpenChange = (nextOpen: boolean) => {
        if (nextOpen) {
            setPopupWidth(triggerVariant === 'input' ? triggerRef.current?.offsetWidth : 380);
        } else {
            setSearchText('');
        }
        setOpen(nextOpen);
        onDropdownOpenChange?.(nextOpen);
    };

    useDropdownEscape(open, () => {
        handleOpenChange(false);
        triggerRef.current?.focus();
    });

    const dropdownContent = (
        <div className="resource-calendar-people-popup-shell">
            <div className="resource-calendar-people-search-wrap">
                <Input
                    ref={searchInputRef}
                    allowClear
                    autoFocus
                    className={`${PROPERTY_SEARCH_CLASS} resource-calendar-people-search-input`}
                    prefix={<IconSearch size={14} stroke={2} aria-hidden className="text-[var(--color-text-text-secondary,var(--app-text-secondary))]" />}
                    value={searchText}
                    placeholder="搜索成员或群组"
                    onChange={(event) => setSearchText(event.target.value)}
                />
            </div>
            <div className="resource-calendar-people-tabs">
                {[
                    { key: 'users' as const, label: '成员' },
                    { key: 'groups' as const, label: '群组' },
                ].map((tab) => (
                    <button
                        key={tab.key}
                        type="button"
                        onClick={() => setActiveTab(tab.key)}
                        className={`mr-4 h-[28px] border-b-2 [border-bottom-style:solid] text-[13px] font-semibold ${
                            activeTab === tab.key
                                ? 'border-[var(--color-text-text-primary,var(--app-text))] text-[var(--color-text-text-primary,var(--app-text))]'
                                : 'border-transparent text-[var(--color-text-text-secondary,var(--app-text-secondary))]'
                        }`}
                    >
                        {tab.label}
                    </button>
                ))}
            </div>
            <div className="resource-calendar-people-options">
                <div className="resource-calendar-people-options-body">
                {loading ? (
                    <div className="flex items-center justify-center px-4 py-6">
                        <InlineLoading />
                    </div>
                ) : visibleOptions.length === 0 && selectedVisibleOptions.length === 0 ? (
                    <div className="px-4 py-6 text-center text-[13px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">暂无匹配结果</div>
                ) : showOptionGroups ? (
                    <>
                        {hasOptionSearchText ? (
                            <div className="resource-calendar-people-option-group">
                                <div className="resource-calendar-people-option-group-title">可选</div>
                                {availableVisibleOptions.length > 0 ? (
                                    availableVisibleOptions.map(renderOption)
                                ) : (
                                    <div className="px-4 py-3 text-[13px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">暂无搜索结果</div>
                                )}
                            </div>
                        ) : null}
                        {selectedVisibleOptions.length > 0 ? (
                            <div className="resource-calendar-people-option-group">
                                <div className="resource-calendar-people-option-group-title">已选</div>
                                {selectedVisibleOptions.map(renderOption)}
                            </div>
                        ) : null}
                        {!hasOptionSearchText ? (
                            <div className="resource-calendar-people-option-group">
                            <div className="resource-calendar-people-option-group-title">可选</div>
                            {availableVisibleOptions.length > 0 ? (
                                availableVisibleOptions.map(renderOption)
                            ) : (
                                <div className="px-4 py-3 text-[13px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">暂无可选项</div>
                            )}
                            </div>
                        ) : null}
                    </>
                ) : visibleOptions.map(renderOption)}
                </div>
            </div>
        </div>
    );

    const selector = (
        <Popover
            open={open}
            trigger="click"
            arrow={false}
            placement="bottomLeft"
            align={{ overflow: { shiftX: 16, adjustX: true, adjustY: true } }}
            content={dropdownContent}
            overlayClassName="resource-calendar-people-popup"
            overlayStyle={{ width: popupWidth, maxWidth: 'calc(100vw - 32px)' }}
            onOpenChange={handleOpenChange}
        >
            {triggerVariant === 'summary' ? (
                <button
                    ref={triggerRef}
                    type="button"
                    className="applied-filter-chip !max-w-full flex-wrap"
                    aria-label="编辑人员筛选"
                    aria-expanded={open}
                >
                    <span className="applied-filter-field">人员</span>
                    {selectedOptions.length ? (summaryExpanded ? selectedOptions : selectedOptions.slice(0, 3)).map((option) => (
                        <span key={option.value} className="applied-filter-text" title={option.label}>
                            {option.kind === 'group' ? `群组：${option.label}` : option.label}
                        </span>
                    )) : <span className="applied-filter-text">全部人员</span>}
                    <PeopleSelectDownIcon />
                </button>
            ) : triggerVariant === 'filterTag' ? (
                <button
                    ref={triggerRef}
                    type="button"
                    className={`${MANAGEMENT_TOOLBAR_BUTTON_CLASS_NAME} resource-calendar-filter-tag ${open ? 'resource-calendar-filter-tag-open' : ''}`}
                >
                    {triggerIcon}
                    <span>{placeholder}</span>
                    <PeopleSelectDownIcon className="resource-calendar-people-trigger-arrow" />
                </button>
            ) : (
                <button
                    ref={triggerRef}
                    type="button"
                    className={`resource-calendar-people-trigger w-full ${open ? 'resource-calendar-people-trigger-open' : ''}`}
                    aria-expanded={open}
                >
                    {selectedOptions.length === 0 ? (
                        <span className="resource-calendar-people-trigger-content">
                            <span className="resource-calendar-people-placeholder">{placeholder}</span>
                        </span>
                    ) : (
                        <SelectedPeopleTagOverflow
                            options={selectedOptions}
                            onRemove={(selectedValue) => onChange(value.filter((item) => item !== selectedValue))}
                        />
                    )}
                    <PeopleSelectDownIcon className="resource-calendar-people-trigger-arrow" />
                </button>
            )}
        </Popover>
    );
    return triggerVariant === 'summary' ? (
        <span className="applied-filter-condition">
            {selector}
            {selectedOptions.length > 3 && (
                <button
                    type="button"
                    className="applied-filter-more"
                    aria-expanded={summaryExpanded}
                    aria-label={summaryExpanded ? '收起已选人员' : `展开其余${selectedOptions.length - 3}个已选项`}
                    onClick={() => setSummaryExpanded((expanded) => !expanded)}
                >
                    {summaryExpanded ? '收起' : `+${selectedOptions.length - 3}个`}
                </button>
            )}
        </span>
    ) : selector;
}
