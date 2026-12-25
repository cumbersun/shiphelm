/**
 * Vitest setup for src/ui tests.
 * - jsdom environment (from vitest.config)
 * - mock @/ui/compat for lightweight unit test rendering
 * - cleanup RTL after each test
 * - filter expected React throw noise from assertion tests
 */
import { afterEach, vi } from 'vitest';
import { cleanup } from '@testing-library/react';
import {
    Fragment,
    cloneElement,
    createContext,
    createElement,
    forwardRef,
    isValidElement,
    type ButtonHTMLAttributes,
    type ReactElement,
    type ReactNode,
    useContext,
    useState,
} from 'react';
import {
    MockActionSheet,
    MockModal,
    MockPagination,
    MockPopover,
    MockPopup,
    MockPopupMenu,
} from './gateUiMocks';
import { installExpectedErrorFilter } from './suppressConsole';

import '@/test/resizeObserver';

function MockButton({
    children,
    htmlType,
    type: _type,
    size: _size,
    loading: _loading,
    ...rest
}: {
    children?: ReactNode;
    htmlType?: string;
    type?: string;
    size?: string;
    [key: string]: unknown;
}) {
    return createElement(
        'button',
        {
            type: htmlType === 'submit' ? 'submit' : 'button',
            ...rest,
        },
        children,
    );
}

function MockCheckbox({
    label,
    checked,
    disabled,
    onChange,
    ...rest
}: {
    label?: ReactNode;
    checked?: boolean;
    disabled?: boolean;
    onChange?: (event: { target: { checked: boolean }; currentTarget: { checked: boolean } }) => void;
    [key: string]: unknown;
}) {
    return createElement('label', null,
        createElement('input', { type: 'checkbox', checked, disabled, onChange, ...rest }),
        label,
    );
}

function MockAvatar({
    children,
    name,
    alt,
    src: _src,
    size: _size,
    rounded: _rounded,
    autoContrast: _autoContrast,
    ...rest
}: {
    children?: ReactNode;
    name?: string;
    alt?: string;
    src?: string | null;
    size?: string | number;
    rounded?: boolean;
    autoContrast?: boolean;
    [key: string]: unknown;
}) {
    return createElement('span', { role: 'img', 'aria-label': alt ?? name, ...rest }, children ?? name?.slice(0, 1));
}

function MockSkeleton({ h, w, radius, ...rest }: {
    h?: string | number;
    w?: string | number;
    radius?: string | number;
    [key: string]: unknown;
}) {
    return createElement('span', {
        'data-testid': 'gate-skeleton',
        'data-height': h,
        'data-width': w,
        'data-radius': radius,
        ...rest,
    });
}

function MockTooltip({ children, label, disabled }: { children?: ReactNode; label?: ReactNode; disabled?: boolean }) {
    const [opened, setOpened] = useState(false);
    if (!isValidElement(children)) return children ?? null;
    if (disabled) return children;
    return createElement(Fragment, {}, cloneElement(children as ReactElement<Record<string, unknown>>, {
        onMouseEnter: () => setOpened(true),
        onMouseLeave: () => setOpened(false),
        onFocus: () => setOpened(true),
        onBlur: () => setOpened(false),
    }), opened ? createElement('div', { role: 'tooltip' }, label) : null);
}

function MockEmpty({ className, img, label, bottomSection }: { className?: string; img?: ReactNode; label?: ReactNode; bottomSection?: ReactNode }) {
    // bottomSection 是 EmptyState 的操作区（如「立即创建」），需渲染出来才能测试空状态引导。
    return createElement('div', { className, 'data-testid': 'gate-empty' }, [
        img ? createElement('span', { key: 'img' }, img) : null,
        createElement('span', { key: 'label' }, label),
        bottomSection ? createElement('div', { key: 'bottom' }, bottomSection) : null,
    ]);
}

function MockLoading({ size }: { size?: string | number }) {
    return createElement('span', { 'data-testid': 'gate-loading', 'data-size': size });
}

function MockSelectItemCheckIcon({ checked, size }: { checked?: boolean; size?: string | number }) {
    return createElement('span', {
        'aria-hidden': 'true',
        'data-checked': checked ? 'true' : 'false',
        'data-size': size,
    });
}

const MockInput = forwardRef<HTMLInputElement, {
    value?: string;
    onChange?: (event: { currentTarget: { value: string }; target: { value: string } }) => void;
    placeholder?: string;
    disabled?: boolean;
    leftSection?: ReactNode;
    rightSection?: ReactNode;
    htmlType?: string;
    type?: string;
    styles?: unknown;
}>(function MockInput({ value, onChange, placeholder, disabled, leftSection, rightSection, htmlType, type: _type, styles: _styles, ...rest }, ref) {
    return createElement('label', {}, [
        leftSection ? createElement('span', { key: 'left-section', 'data-testid': 'gate-input-left-section' }, leftSection) : null,
        createElement('input', {
            key: 'input',
            ref,
            type: htmlType,
            value: value ?? '',
            placeholder,
            disabled,
            onChange: (event: { currentTarget: HTMLInputElement; target: HTMLInputElement }) => {
                onChange?.({ currentTarget: { value: event.currentTarget.value }, target: { value: event.target.value } });
            },
            ...rest,
        }),
        rightSection ? createElement('span', { key: 'right-section' }, rightSection) : null,
    ]);
});

function MockTextarea({ value, onChange, placeholder, disabled, resize: _resize, ...rest }: {
    value?: string;
    onChange?: (event: { currentTarget: { value: string }; target: { value: string } }) => void;
    placeholder?: string;
    disabled?: boolean;
    resize?: string;
    [key: string]: unknown;
}) {
    return createElement('textarea', {
        value: value ?? '',
        placeholder,
        disabled,
        onChange: (event: { currentTarget: HTMLTextAreaElement; target: HTMLTextAreaElement }) => {
            onChange?.({ currentTarget: { value: event.currentTarget.value }, target: { value: event.target.value } });
        },
        ...rest,
    });
}

function MockMultiSelect({ data = [], value = [], onChange, placeholder, disabled, topSection, enablePill: _enablePill, isShowClearButton: _isShowClearButton, targetComponent, dropdownOpened, onDropdownOpen, onDropdownClose, withinPortal, dropdownPosition, zIndex: _zIndex, ...rest }: {
    data?: Array<{ value: string; label: string; disabled?: boolean }>;
    value?: string[];
    onChange?: (value: string[]) => void;
    placeholder?: string;
    topSection?: ReactNode;
    disabled?: boolean;
    enablePill?: boolean;
    isShowClearButton?: boolean;
    targetComponent?: (props: { value: string[]; onClick: () => void; dropdownOpened?: boolean; disabled?: boolean }) => ReactNode;
    dropdownOpened?: boolean;
    onDropdownOpen?: () => void;
    onDropdownClose?: () => void;
    withinPortal?: boolean;
    dropdownPosition?: string;
    zIndex?: number;
    [key: string]: unknown;
}) {
    const select = createElement('select', {
        multiple: true,
        value,
        disabled,
        'data-dropdown-open': Boolean(dropdownOpened),
        'data-within-portal': Boolean(withinPortal),
        'data-dropdown-position': dropdownPosition,
        'aria-label': placeholder,
        onClick: () => dropdownOpened ? onDropdownClose?.() : onDropdownOpen?.(),
        onChange: (event: { currentTarget: HTMLSelectElement }) => {
            onChange?.([...event.currentTarget.selectedOptions].map((option) => option.value));
        },
        ...rest,
    }, data.map((item) => createElement('option', { key: item.value, value: item.value, disabled: item.disabled }, item.label)));
    return targetComponent
        ? createElement('div', {}, [createElement('div', { key: 'target' }, targetComponent({ value, onClick: () => dropdownOpened ? onDropdownClose?.() : onDropdownOpen?.(), dropdownOpened, disabled })), createElement('div', { key: 'select' }, [dropdownOpened ? topSection : null, select])])
        : select;
}

function MockSearchMultiSelect({ data = [], value = [], onChange, searchPlaceholder, withSearchBox, filter, renderOption, footerSection, ...rest }: {
    data?: Array<{ value: string; label: string; disabled?: boolean }>;
    value?: string[];
    onChange?: (value: string[]) => void;
    searchPlaceholder?: string;
    withSearchBox?: boolean;
    filter?: (search: string, option: { value: string; label: string }) => boolean;
    renderOption?: (item: { option: { value: string; label: string }; checked: boolean }) => ReactNode;
    footerSection?: ReactNode;
    [key: string]: unknown;
}) {
    const [search, setSearch] = useState('');
    const visible = data.filter((item) => filter ? filter(search, item) : item.label.toLocaleLowerCase().includes(search.trim().toLocaleLowerCase()));
    return createElement('div', {}, [
        withSearchBox ? createElement('input', {
            key: 'search',
            'aria-label': searchPlaceholder,
            placeholder: searchPlaceholder,
            value: search,
            onChange: (event: { currentTarget: HTMLInputElement }) => setSearch(event.currentTarget.value),
        }) : null,
        renderOption ? createElement('div', { key: 'options' }, visible.map((option) => createElement('div', { key: option.value }, renderOption({ option, checked: value.includes(option.value) })))) : null,
        createElement(MockMultiSelect, {
            ...rest,
            key: 'select',
            data: visible,
            value,
            onChange: (next: string[]) => onChange?.([...value.filter((id) => !visible.some((item) => item.value === id)), ...next]),
        }),
        footerSection ? createElement(Fragment, { key: 'footer' }, footerSection) : null,
    ]);
}

function MockSelect({
    data, options, value, onChange, placeholder, disabled, children, renderValue, rightSection,
    dropdownOpened,
    onDropdownOpen,
    onDropdownClose,
    classNames,
    nothingFound,
    topSection,
    renderOption,
    filter,
    dropdownPosition: _dropdownPosition,
    middlewares: _middlewares,
    withinPortal: _withinPortal,
    zIndex: _zIndex,
    popoverWidth: _popoverWidth,
    maxDropdownHeight: _maxDropdownHeight,
    searchable: _searchable,
    allowDeselect: _allowDeselect,
    noDefaultIcon: _noDefaultIcon,
    noDefaultCheckIcon: _noDefaultCheckIcon,
    targetComponent,
    ...rest
}: {
    data?: Array<{ value: string; label: string; disabled?: boolean }>;
    options?: Array<{ value: string; label: string; disabled?: boolean }>;
    value?: string | null;
    onChange?: (value: string | null) => void;
    placeholder?: string;
    disabled?: boolean;
    children?: ReactNode;
    renderValue?: (option: { value: string; label?: string } | null) => ReactNode;
    rightSection?: ReactNode;
    dropdownOpened?: boolean;
    onDropdownOpen?: () => void;
    onDropdownClose?: () => void;
    filter?: (search: string, option: { value: string; label: string }) => boolean;
    classNames?: { options?: string; option?: string; input?: string };
    nothingFound?: ReactNode;
    topSection?: ReactNode;
    renderOption?: (props: {
        option: { value: string; label?: string };
        checked: boolean;
    }) => ReactNode;
    targetComponent?: (props: {
        onClick: () => void;
        dropdownOpened: boolean;
        disabled?: boolean;
    }) => ReactNode;
    [key: string]: unknown;
}) {
    const items = data ?? options ?? [];
    const visibleItems = filter ? items.filter((item) => filter('', item)) : items;
    const selectedItem = items.find((item) => item.value === value) ?? null;
    const target = targetComponent
        ? targetComponent({
            onClick: () => {
                if (dropdownOpened) onDropdownClose?.();
                else onDropdownOpen?.();
            },
            dropdownOpened: Boolean(dropdownOpened),
            disabled,
        })
        : createElement(
            'select',
            {
                key: 'select',
                value: value ?? '',
                disabled,
                'aria-label': placeholder,
                'data-dropdown-open': dropdownOpened === undefined ? undefined : String(dropdownOpened),
                // 真实 Select 的 classNames.input 落在 <input> 上；mock 用 data 属性暴露，供触发器样式契约断言
                'data-input-class': classNames?.input,
                onClick: () => dropdownOpened === undefined ? undefined : dropdownOpened ? onDropdownClose?.() : onDropdownOpen?.(),
                onChange: (event: { currentTarget: HTMLSelectElement }) => onChange?.(event.currentTarget.value || null),
                ...rest,
            },
            [
                createElement('option', { key: '__empty', value: '' }, placeholder ?? ''),
                ...items.map((item) => createElement('option', { key: item.value, value: item.value, disabled: item.disabled }, item.label)),
                children,
            ],
        );
    return createElement(
        'div',
        {},
        [
            createElement('span', { key: 'target' }, target),
            dropdownOpened ? createElement('div', { key: 'dropdown' }, [
                topSection ? createElement('div', { key: 'top-section' }, topSection) : null,
                createElement(
                    'div',
                    { key: 'options', role: 'listbox', className: classNames?.options },
                    visibleItems.length > 0
                        ? visibleItems.map((item) => createElement(
                            'button',
                            {
                                type: 'button',
                                disabled: item.disabled,
                                key: item.value,
                                role: 'option',
                                'aria-selected': item.value === value,
                                className: classNames?.option,
                                onClick: () => onChange?.(item.value),
                            },
                            renderOption
                                ? renderOption({ option: item, checked: item.value === value })
                                : item.label,
                        ))
                        : nothingFound,
                ),
            ]) : null,
            rightSection ? createElement('span', { key: 'right-section' }, rightSection) : null,
            renderValue && selectedItem
                ? createElement('div', { key: 'render-value', 'data-testid': 'gate-select-render-value' }, renderValue(selectedItem))
                : null,
        ],
    );
}

type MockRadioProps = {
    value: string;
    label?: ReactNode;
    checked?: boolean;
    onChange?: (value: string) => void;
    [key: string]: unknown;
};

const MockRadioContext = createContext<{ value?: string; onChange?: (value: string) => void }>({});

function MockRadio({ value, label, checked, onChange, onClick, disabled }: MockRadioProps) {
    const group = useContext(MockRadioContext);
    return createElement('label', {}, [
        createElement('input', {
            key: 'input',
            type: 'radio',
            value,
            checked: checked ?? group.value === value,
            disabled: Boolean(disabled),
            onClick,
            onChange: () => (onChange ?? group.onChange)?.(value),
        }),
        label,
    ]);
}

MockRadio.Group = function MockRadioGroup({ value, onChange, children }: {
    value?: string;
    onChange?: (value: string) => void;
    children?: ReactNode;
}) {
    return createElement(MockRadioContext.Provider, { value: { value, onChange } }, createElement('div', {}, children));
};

const MockTabsContext = createContext<{ value: string | null; onChange?: (value: string | null) => void }>({ value: null });

function MockTabs({ value = null, defaultValue = null, onChange, children }: {
    value?: string | null;
    defaultValue?: string | null;
    onChange?: (value: string | null) => void;
    children?: ReactNode;
    [key: string]: unknown;
}) {
    return createElement(MockTabsContext.Provider, { value: { value: value ?? defaultValue, onChange } }, children);
}

MockTabs.List = function MockTabsList({ children }: { children?: ReactNode }) {
    return createElement('div', { role: 'tablist' }, children);
};

MockTabs.Tab = function MockTabsTab({ value, children, disabled, draggable, onKeyDownCapture }: ButtonHTMLAttributes<HTMLButtonElement> & { value: string }) {
    const context = useContext(MockTabsContext);
    return createElement('button', {
        type: 'button',
        role: 'tab',
        disabled,
        draggable,
        onKeyDownCapture,
        'aria-selected': context.value === value,
        onClick: () => context.onChange?.(value),
    }, children);
};

MockTabs.Panel = function MockTabsPanel({ value, children }: { value: string; children?: ReactNode }) {
    const context = useContext(MockTabsContext);
    return context.value === value ? createElement('div', { role: 'tabpanel' }, children) : null;
};

function MockHoverCard({ children, label }: { children: ReactElement; label?: ReactNode }) {
    const [opened, setOpened] = useState(false);
    return createElement(Fragment, {},
        cloneElement(children, { onMouseEnter: () => setOpened(true), onMouseLeave: () => setOpened(false) }),
        opened ? createElement('div', { role: 'tooltip' }, label) : null,
    );
}

const notificationMocks = vi.hoisted(() => ({ show: vi.fn(), hide: vi.fn(), update: vi.fn() }));

vi.mock('@/ui/compat', () => ({
    Divider: (props: { className?: string }) => createElement('hr', props),
    ThemeProvider: ({ children }: { children?: ReactNode }) => createElement(Fragment, {}, children),
    NotificationsProvider: ({ children }: { children?: ReactNode }) => createElement(Fragment, {}, children),
    Notifications: () => null,
    showNotification: notificationMocks.show,
    hideNotification: notificationMocks.hide,
    updateNotification: notificationMocks.update,
    notifications: {
        show: notificationMocks.show,
        hide: notificationMocks.hide,
        update: notificationMocks.update,
    },
    useNotifications: () => ({
        showNotification: notificationMocks.show,
        hideNotification: notificationMocks.hide,
        updateNotification: notificationMocks.update,
    }),
    Modal: MockModal,
    Popup: MockPopup,
    ActionSheet: MockActionSheet,
    PopupMenu: MockPopupMenu,
    Pagination: MockPagination,
    Button: MockButton,
    Checkbox: MockCheckbox,
    Avatar: MockAvatar,
    Badge: ({ children, className }: { children?: ReactNode; className?: string }) => createElement('span', { className }, children),
    Tag: ({ children, className }: { children?: ReactNode; className?: string }) => createElement('span', { className }, children),
    Skeleton: MockSkeleton,
    Empty: MockEmpty,
    Tooltip: MockTooltip,
    HoverCard: MockHoverCard,
    Loading: MockLoading,
    InlineLoading: MockLoading,
    SelectItemCheckIcon: MockSelectItemCheckIcon,
    Selector: {
        Group: ({ children }: { children?: ReactNode }) => createElement('div', {}, children),
        Item: ({ children, value }: { children?: ReactNode; value?: string }) => createElement('button', { type: 'button', 'data-value': value }, children),
    },
    Input: MockInput,
    Switch: (props: Record<string, unknown>) => createElement('input', { ...props, type: 'checkbox' }),
    NumberInput: ({ value, onChange, classNames: _classNames, styles: _styles, hideControls: _hideControls, ...rest }: { value?: number | string; onChange: (value: number | string) => void; [key: string]: unknown }) => createElement('input', {
        ...rest, type: 'number', value,
        onChange: (event: { currentTarget: { value: string } }) => onChange(event.currentTarget.value),
    }),
    Textarea: MockTextarea,
    MultiSelect: MockMultiSelect,
    SearchMultiSelect: MockSearchMultiSelect,
    AsyncSearchMultiSelect: MockSearchMultiSelect,
    Select: MockSelect,
    SearchSelect: MockSelect,
    AsyncSearchSelect: MockSelect,
    Radio: MockRadio,
    Tabs: MockTabs,
    // rightSection 承载「重试」等操作，渲染出来以便测试错误恢复。
    Alert: ({ title, children, rightSection }: { title?: ReactNode; children?: ReactNode; rightSection?: ReactNode }) => createElement('div', { role: 'alert' }, title, children, rightSection),
}));

vi.mock('@/ui/Popover', async (original) => ({
    ...await original<object>(),
    Popover: MockPopover,
}));

installExpectedErrorFilter();

afterEach(() => {
    cleanup();
});
