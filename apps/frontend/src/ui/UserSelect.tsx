import { useCallback, useEffect, useId, useRef, useState, type ComponentProps, type ReactNode } from 'react';
import { Avatar, SearchMultiSelect } from '@gate/gate-ui';
import { SelectedUserPill } from './SelectedUserPill';
import { SearchInput } from './SearchInput';
import { EmptyState } from './EmptyState';
import { SelectChevronIcon } from './SelectChevronIcon';
import { useAutoFocusSearchBox } from './SidebarUserSelect';
import { pickAddedUserIds, useUserPickerOrder } from './useUserPickerOrder';
import {
    mergeUserPickerOptionsWithSelectedIds,
    normalizeUserPickerSelectedIds,
    type UserPickerOption,
} from './userSelectOptions';
import { OverflowTooltipText } from './OverflowTooltipText';

export type { UserPickerOption } from './userSelectOptions';

export interface UserSelectProps {
    options: UserPickerOption[];
    selectedIds?: string[];
    onSelectedIdsChange?: (value: string[]) => void;
    onSearch?: (value: string) => void;
    placeholder: string;
    nothingFound?: ReactNode;
    className?: string;
    /** Bounded personnel dropdown with form-aligned styling. */
    compact?: boolean;
    disabled?: boolean;
    loading?: boolean;
    withinPortal?: boolean;
    zIndex?: number;
    /** 固定展开方向；空间不足时缩短列表，不自动翻转。 */
    dropdownPosition?: ComponentProps<typeof SearchMultiSelect>['dropdownPosition'];
}

const EMPTY_SELECTED_IDS: string[] = [];
const noopSelectedIdsChange = () => undefined;

function SelectedOptionIcon() {
    return (
        <svg className="size-4 text-[var(--color-icon-icon-primary,var(--color-text-text-primary,var(--app-text)))]" viewBox="0 0 16 16" fill="none" xmlns="http://www.w3.org/2000/svg">
            <path
                fillRule="evenodd"
                clipRule="evenodd"
                d="M8 14.6667C11.6819 14.6667 14.6667 11.6819 14.6667 8C14.6667 4.3181 11.6819 1.33333 8 1.33333C4.3181 1.33333 1.33333 4.3181 1.33333 8C1.33333 11.6819 4.3181 14.6667 8 14.6667ZM10.8975 5.71487L7.22958 9.38277L5.31168 7.46487C5.18151 7.3347 4.97045 7.3347 4.84028 7.46487L4.36887 7.93628C4.2387 8.06645 4.2387 8.27751 4.36887 8.40768L6.75817 10.797C6.8832 10.922 7.05276 10.9922 7.22958 10.9922C7.40639 10.9922 7.57595 10.922 7.70098 10.797L11.8403 6.65768C11.9705 6.52751 11.9705 6.31645 11.8403 6.18628L11.3689 5.71487C11.2387 5.5847 11.0277 5.5847 10.8975 5.71487Z"
                fill="currentColor"
            />
        </svg>
    );
}

function renderAvatar(option: UserPickerOption, size: number) {
    return option.avatarUrl ? (
        <Avatar size={size} src={option.avatarUrl} rounded className="shrink-0" />
    ) : (
        <Avatar size={size} name={option.label} rounded autoContrast className="shrink-0">
            {option.label.slice(0, 1)}
        </Avatar>
    );
}

export function UserSelect({
    options,
    selectedIds = EMPTY_SELECTED_IDS,
    onSelectedIdsChange = noopSelectedIdsChange,
    onSearch,
    placeholder,
    nothingFound,
    className,
    compact = false,
    disabled,
    loading,
    withinPortal = false,
    zIndex,
    dropdownPosition,
}: UserSelectProps) {
    const safeOptions = Array.isArray(options) ? options : [];
    const safeSelectedIds = normalizeUserPickerSelectedIds(
        Array.isArray(selectedIds) ? selectedIds : [],
    );
    const optionCacheRef = useRef<Map<string, UserPickerOption>>(new Map());
    const { orderOptions, rememberPicks } = useUserPickerOrder();
    const mergedOptions = mergeUserPickerOptionsWithSelectedIds(
        safeOptions,
        safeSelectedIds,
        optionCacheRef.current.values(),
    );

    // SearchMultiSelect 的搜索框值是组件内部状态，外部无法直接写入；
    // 选中新成员后通过 key 重新挂载来清空搜索框，同时用受控 dropdownOpened 保持下拉不关闭。
    const selectContainerRef = useRef<HTMLDivElement>(null);
    const [searchText, setSearchText] = useState('');
    const [searchResetToken, setSearchResetToken] = useState(0);
    const [selectDropdownOpened, setSelectDropdownOpened] = useState(false);
    const resolvedOptions = orderOptions(mergedOptions, {
        selectedIds: safeSelectedIds,
        searching: searchText.trim().length > 0,
    });
    // 连同补进来的「最近选过」一起缓存，选中后回显名字而不是 ID
    resolvedOptions.forEach((option) => optionCacheRef.current.set(option.value, option));
    const selectedOptions = safeSelectedIds.map((id) => (
        resolvedOptions.find((option) => option.value === id) ?? { value: id, label: id }
    ));
    const markerClass = `user-select-${useId().replace(/[^a-zA-Z0-9_-]/g, '')}`;
    useAutoFocusSearchBox(selectDropdownOpened, markerClass, searchResetToken, dropdownPosition?.startsWith('top'));

    // 重挂载后 gate-ui 不会重新触发 triggerSearchBoxFocus，这里手动把焦点放回搜索框，
    // 让用户选中成员后可以继续输入下一个关键词。
    // 注意：SearchMultiSelect 的搜索框传给 Input 的是样式 type，原生 input 没有 type="search" 属性，
    // 因此用通用 input 选择器（targetComponent 是自定义 div，容器内唯一 input 就是下拉搜索框）。
    useEffect(() => {
        if (searchResetToken === 0) return;
        const searchInput = selectContainerRef.current?.querySelector<HTMLInputElement>('input');
        searchInput?.focus({ preventScroll: dropdownPosition?.startsWith('top') });
    }, [searchResetToken, dropdownPosition]);

    const handleSearchChange = useCallback((value: string) => {
        setSearchText(value);
        onSearch?.(value);
    }, [onSearch]);

    const resetSearch = useCallback(() => {
        setSearchText('');
        onSearch?.('');
        setSearchResetToken((token) => token + 1);
    }, [onSearch]);

    const handleSelectedIdsChange = useCallback((value: string[]) => {
        rememberPicks(pickAddedUserIds(safeSelectedIds, value), resolvedOptions);
        onSelectedIdsChange(value);
        if (searchText && value.length > safeSelectedIds.length) {
            resetSearch();
        }
    }, [resolvedOptions, onSelectedIdsChange, rememberPicks, resetSearch, safeSelectedIds, searchText]);

    const handleDropdownClose = useCallback(() => {
        setSelectDropdownOpened(false);
        setSearchText('');
        onSearch?.('');
    }, [onSearch]);

    return (
        <div ref={selectContainerRef} className="w-full min-w-0"
            onFocusCapture={(event) => {
                // Gate Modal handles Escape on window capture, before React handlers.
                // Mark focused dropdown controls so it leaves that key to this picker.
                if (selectDropdownOpened) event.target.setAttribute('data-mantine-stop-propagation', 'true');
                else event.target.removeAttribute('data-mantine-stop-propagation');
            }}
            onKeyDownCapture={(event) => {
                if (event.key === 'Escape' && selectDropdownOpened) {
                    event.preventDefault();
                    event.stopPropagation();
                    handleDropdownClose();
                    selectContainerRef.current?.querySelector<HTMLElement>('[role="combobox"]')?.focus();
                }
            }}>
            <SearchMultiSelect
                key={searchResetToken}
                data={resolvedOptions.map(({ value, label, disabled: optionDisabled }) => ({ value, label, disabled: optionDisabled }))}
                value={safeSelectedIds}
                onChange={handleSelectedIdsChange}
                placeholder={placeholder}
                className={className}
                disabled={disabled}
                defaultArrowType="line"
                withSearchBox={!compact}
                triggerSearchBoxFocus={!dropdownPosition?.startsWith('top')}
                searchPlaceholder={placeholder}
                {...(compact ? {
                    topSection: <div className="p-2"><SearchInput aria-label={placeholder} placeholder={placeholder}
                        value={searchText} loading={loading} data-mantine-stop-propagation="true"
                        onChange={(event) => handleSearchChange(event.currentTarget.value)} /></div>,
                    passedSearchValue: searchText,
                    filter: onSearch ? undefined : (_keyword: string, option: string | { label?: string; value: string }) => (typeof option === 'string' ? option : option.label ?? option.value).toLocaleLowerCase().includes(searchText.trim().toLocaleLowerCase()),
                } : {})}
                dropdownOpened={selectDropdownOpened}
                onDropdownOpen={() => setSelectDropdownOpened(true)}
                onDropdownClose={handleDropdownClose}
                disableInternalSearch={Boolean(onSearch)}
                onSearchChange={handleSearchChange}
                nothingFound={nothingFound ?? <div data-user-select-empty className="flex h-24 items-center justify-center px-3"><EmptyState variant="compact" /></div>}
                searchBoxLoading={loading}
                dropdownSize={compact ? 'sm' : undefined}
                dropdownStyle={compact ? { width: 'min(440px, calc(100vw - 32px))', maxHeight: 360, overflow: 'hidden' } : undefined}
                maxDropdownHeight={280}
                popoverWidth={compact ? 440 : 'target'}
                withinPortal={withinPortal}
                zIndex={zIndex}
                dropdownPosition={dropdownPosition}
                middlewares={dropdownPosition ? { flip: false, shift: false, size: true } : undefined}
                classNames={{ options: compact ? '!max-h-[280px] !min-h-0 !overflow-y-auto' : undefined, dropdown: `${markerClass} ${dropdownPosition ? '!min-h-0' : ''} [&:has([data-user-select-empty])]:!h-auto [&:has([data-user-select-empty])]:!min-h-0` }}
                renderOption={({ option, checked }) => {
                    const optionValue = typeof option === 'string' ? option : option.value;
                    const optionLabel = typeof option === 'string' ? option : option.label ?? option.value;
                    const userOption = resolvedOptions.find((item) => item.value === optionValue)
                        ?? { value: optionValue, label: optionLabel };
                    return (
                        <span className="flex min-w-0 flex-1 items-center gap-2">
                            {renderAvatar(userOption, 24)}
                            <OverflowTooltipText className="min-w-0 flex-1 truncate">{userOption.label}</OverflowTooltipText>
                            <span className="inline-flex h-5 w-4 shrink-0 items-center justify-center py-0.5" aria-hidden>
                                {checked ? <SelectedOptionIcon /> : null}
                            </span>
                        </span>
                    );
                }}
                targetComponent={({ onClick, dropdownOpened, disabled: targetDisabled, invalid }) => (
                    <div
                        role="combobox"
                        aria-expanded={Boolean(dropdownOpened)}
                        aria-invalid={invalid || undefined}
                        aria-disabled={targetDisabled || undefined}
                        data-mantine-stop-propagation={dropdownOpened ? 'true' : undefined}
                        tabIndex={targetDisabled ? -1 : 0}
                        className={`flex min-h-10 w-full min-w-0 cursor-pointer flex-wrap items-center gap-1 ${compact ? 'rounded-[8px]' : 'rounded-md'} border border-solid border-[var(--color-cmpt-input,var(--app-surface-alt))] bg-[var(--color-cmpt-input,var(--app-surface-alt))] ${compact ? 'px-3 py-[5px]' : 'px-2 py-[5px]'} transition-colors hover:border-[var(--color-line-border-primary,var(--app-text))] focus-visible:border-[var(--color-line-border-primary,var(--app-text))] focus-visible:bg-[var(--color-bg-primary,var(--app-surface))] focus-visible:outline-none ${
                            targetDisabled ? 'cursor-not-allowed opacity-60' : ''
                        }`}
                        onClick={(event) => {
                            if (!targetDisabled) onClick(event);
                        }}
                        onKeyDown={(event) => {
                            if (!targetDisabled && (event.key === 'Enter' || event.key === ' ')) {
                                event.preventDefault();
                                onClick(event);
                            }
                        }}
                    >
                        <span className="flex min-w-0 flex-1 flex-wrap items-center gap-1">
                            {selectedOptions.length === 0 ? (
                                <span className={`min-w-0 flex-1 truncate ${compact ? 'text-[13px]' : 'text-[14px]'} font-normal leading-5 text-[var(--color-text-text-tertiary,var(--app-text-muted))]`}>
                                    {placeholder}
                                </span>
                            ) : selectedOptions.map((option) => compact ? (
                                <SelectedUserPill key={option.value} person={option} disabled={targetDisabled}
                                    onRemove={() => onSelectedIdsChange(safeSelectedIds.filter(id => id !== option.value))} />
                            ) : (
                                <span
                                    key={option.value}
                                    className={`inline-flex ${compact ? 'min-h-6' : 'min-h-7'} max-w-full items-center gap-2 rounded-full border border-solid border-[var(--color-line-border-subtle,var(--app-border))] bg-[var(--color-bg-primary,var(--app-surface))] ${compact ? 'py-0' : 'py-1'} pl-1 pr-2 ${compact ? 'text-[13px]' : 'text-[14px]'} font-normal leading-snug text-[var(--color-text-text-primary,var(--app-text))]`}
                                >
                                    <span className="inline-flex min-w-0 items-center gap-1">
                                        {renderAvatar(option, 20)}
                                        <span className="min-w-0 truncate">{option.label}</span>
                                    </span>
                                    <button
                                        type="button"
                                        disabled={targetDisabled}
                                        className="inline-flex size-3 shrink-0 items-center justify-center rounded-full border-0 bg-transparent p-0 text-[12px] leading-none text-[var(--color-text-text-tertiary,var(--app-text-muted))] hover:text-[var(--color-text-text-primary,var(--app-text))]"
                                        aria-label={`移除 ${option.label}`}
                                        onMouseDown={(event) => {
                                            event.preventDefault();
                                            event.stopPropagation();
                                        }}
                                        onClick={(event) => {
                                            event.preventDefault();
                                            event.stopPropagation();
                                            onSelectedIdsChange(safeSelectedIds.filter((id) => id !== option.value));
                                        }}
                                    >
                                        ×
                                    </button>
                                </span>
                            ))}
                        </span>
                        <SelectChevronIcon
                            opened={dropdownOpened}
                            className="ml-1 text-[var(--color-icon-icon-secondary,var(--color-text-text-tertiary,#a0a7b0))]"
                            data-testid="user-select-arrow"
                        />
                    </div>
                )}
            />
        </div>
    );
}
