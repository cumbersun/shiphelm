import { createContext, useContext, useEffect, useId, useRef, useState, type ComponentProps, type RefObject } from 'react';
import { Avatar, SearchMultiSelect, SearchSelect, SelectItemCheckIcon, type SearchMultiSelectProps } from '@gate/gate-ui';
import { IconChevronDown, IconX } from '@/ui/icons';
import type { UserPickerOption } from '@/ui/UserSelect';
import { useFilterDropdown } from './FilterEditingContext';

const dropdownProps = {
    withinPortal: true,
    zIndex: 1500,
    h5DropdownHeight: 'min(360px, calc(100dvh - 32px))',
    withCloseButton: false,
    classNames: { dropdown: 'filter-select-menu save-view-menu' },
    maxDropdownHeight: 240,
    rightSection: <IconChevronDown size={14} stroke={1.5} aria-hidden />,
};

type PeopleTargetState = {
    label: string; options: UserPickerOption[]; value: string[]; loading: boolean;
    onChange: (ids: string[]) => void; targetRef: RefObject<HTMLDivElement>;
};
const PeopleTargetContext = createContext<PeopleTargetState | null>(null);
// Gate renders targetComponent as a React component. Keep its identity stable so
// directory refreshes and selections do not remount the focused control.
function PeopleTarget({ onClick, dropdownOpened, disabled: targetDisabled }: ComponentProps<NonNullable<SearchMultiSelectProps['targetComponent']>>) {
    const { label, options, value, loading, onChange, targetRef } = useContext(PeopleTargetContext)!;
    return (
            <div ref={targetRef} role="combobox" aria-label={label} aria-expanded={dropdownOpened} aria-haspopup="listbox"
                aria-disabled={targetDisabled || undefined} tabIndex={targetDisabled ? -1 : 0}
                className="save-view-people" onClick={(event) => { if (!targetDisabled) onClick(event); }}
                onKeyDown={(event) => {
                    if (event.target !== event.currentTarget || event.nativeEvent.isComposing || targetDisabled) return;
                    if (event.key === 'Enter' || event.key === ' ' || event.key === 'ArrowDown') { event.preventDefault(); onClick(event); }
                }}>
                <span className="save-view-tags">
                    {value.length ? value.map((id) => {
                        const item = options.find((entry) => entry.value === id);
                        return <span className="save-view-tag" key={id}>
                            <Avatar size={16} rounded src={item?.avatarUrl} name={item?.label} />
                            <span title={item?.label || id}>{item?.label || id}</span>
                            <button type="button" disabled={targetDisabled} aria-label={`移除${label} ${item?.label || id}`}
                                onPointerDown={(event) => event.stopPropagation()}
                                onKeyDown={(event) => event.stopPropagation()}
                                onClick={(event) => { event.stopPropagation(); onChange(value.filter((key) => key !== id)); requestAnimationFrame(() => targetRef.current?.focus()); }}>
                                <IconX size={12} stroke={1.5} aria-hidden />
                            </button>
                        </span>;
                    }) : <span className="save-view-hint">{loading ? '加载中…' : '搜索人员'}</span>}
                </span>
                <IconChevronDown size={14} stroke={1.5} aria-hidden />
            </div>
    );
}

export function SaveViewPeoplePicker({ label, options, value, loading, disabled, onChange }: {
    label: string; options: UserPickerOption[]; value: string[]; loading: boolean; disabled?: boolean; onChange: (ids: string[]) => void;
}) {
    const [opened, setOpened] = useState(false);
    const menuClass = `save-view-people-menu-${useId().replace(/:/g, '')}`;
    const targetRef = useRef<HTMLDivElement>(null);
    const restoreFocus = () => requestAnimationFrame(() => {
        if (document.activeElement === document.body || document.activeElement?.closest('.save-view-menu')) targetRef.current?.focus();
    });
    const close = () => { setOpened(false); dropdown.onDropdownClose(); restoreFocus(); };
    const dropdown = useFilterDropdown(close);
    useEffect(() => {
        if (!opened) return;
        const onKeyDown = (event: KeyboardEvent) => {
            if (event.isComposing || !(event.target instanceof HTMLElement)) return;
            const menu = event.target.closest(`.${menuClass}`);
            if (!menu) return;
            const options = Array.from(menu.querySelectorAll<HTMLElement>('[role="option"]'))
                .filter((option) => !option.hasAttribute('data-combobox-disabled') && option.getAttribute('aria-disabled') !== 'true');
            const index = options.indexOf(document.activeElement as HTMLElement);
            if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
                event.preventDefault(); event.stopPropagation();
                const nextIndex = index < 0 ? (event.key === 'ArrowDown' ? 0 : options.length - 1)
                    : (index + (event.key === 'ArrowDown' ? 1 : -1) + options.length) % options.length;
                if (options[nextIndex]) options[nextIndex].tabIndex = -1;
                options[nextIndex]?.focus();
                options[nextIndex]?.scrollIntoView({ block: 'nearest' });
            } else if ((event.key === 'Enter' || event.key === ' ') && index >= 0) {
                event.preventDefault(); event.stopPropagation(); options[index].click();
            }
        };
        document.addEventListener('keydown', onKeyDown, true);
        return () => document.removeEventListener('keydown', onKeyDown, true);
    }, [opened, menuClass]);
    return <PeopleTargetContext.Provider value={{ label, options, value, loading, onChange, targetRef }}><SearchMultiSelect {...dropdownProps} {...dropdown.gateProps}
        classNames={{ dropdown: `filter-select-menu save-view-menu ${menuClass}` }}
        dropdownOpened={opened}
        onDropdownOpen={() => { targetRef.current?.focus(); setOpened(true); dropdown.onDropdownOpen(); }}
        onDropdownClose={close}
        data={options} value={value} onChange={onChange} disabled={disabled}
        withSearchBox searchPlaceholder="搜索人员" triggerSearchBoxFocus searchBoxLoading={loading}
        nothingFound={loading ? '正在加载人员…' : '未找到匹配人员'}
        renderOption={({ option, checked }) => {
            const item = options.find((entry) => entry.value === (typeof option === 'string' ? option : option.value));
            return <span className="save-view-person-option"><Avatar size={20} rounded src={item?.avatarUrl} name={item?.label} />
                <span>{item?.label}</span><SelectItemCheckIcon checked={Boolean(checked)} /></span>;
        }}
        targetComponent={PeopleTarget} /></PeopleTargetContext.Provider>;
}

export function SaveViewNavPicker({ value, disabled, onChange }: {
    value: 'personal' | 'space'; disabled?: boolean; onChange: (scope: 'personal' | 'space') => void;
}) {
    const dropdown = useFilterDropdown();
    return <SearchSelect {...dropdownProps} {...dropdown.gateProps} className="save-view-nav" aria-label="添加至导航"
        data={[{ value: 'personal', label: '个人' }, { value: 'space', label: '空间' }]}
        value={value} disabled={disabled} allowDeselect={false} withSearchBox={false}
        onChange={(next: string | null) => { if (next === 'personal' || next === 'space') onChange(next); }} />;
}
