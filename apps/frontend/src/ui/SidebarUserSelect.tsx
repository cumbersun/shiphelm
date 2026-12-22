import { CascaderOptionLabel } from './CascaderOptionViews';
import { PropertyMenuFeedback } from './PropertyMenuFeedback';
import { PROPERTY_OPTION_CLASS, PROPERTY_SEARCH_CLASS, propertyMenuProps } from './propertyPresentation';
import './propertyDisplay.css';
import { useEffect, useId, useMemo, useRef, useState, type ComponentProps, type ReactNode } from 'react';
import {
    Avatar as GateAvatar,
    SearchMultiSelect as GateSearchMultiSelect,
    SearchSelect as GateSearchSelect,
} from '@gate/gate-ui';

/**
 * 详情页右侧属性面板里「选择用户」的统一实现（需求 / BUG / 任务详情共用）。
 *
 * 抽出来之前三个侧栏各写一套 classNames，同名常量在三个文件里定义了三份、值还不一样
 * （选项行高 32 / 40 / 未锁，触发器透明底 / 灰底胶囊），改一处不会跟着变。
 * 统一后触发器一律透明底。
 */

export const SIDEBAR_USER_SELECT_OPTION_HEIGHT = 32;

const SIDEBAR_USER_SELECT_OPTION_HEIGHT_CLASS = '!h-8 !min-h-8 !py-0';

export const SIDEBAR_USER_SELECT_OPTION_CLASS =
    `${SIDEBAR_USER_SELECT_OPTION_HEIGHT_CLASS} ${PROPERTY_OPTION_CLASS}`;

export const SIDEBAR_USER_SELECT_DROPDOWN_CLASS =
    PROPERTY_SEARCH_CLASS;

/** 触发器：透明底、无边框，文案可见（选择器自己展示当前值时用这个） */
export const SIDEBAR_USER_SELECT_INPUT_CLASS =
    '!h-[30px] !min-h-[30px] !rounded-full !border-0 !bg-transparent !px-1 !text-[12px] !font-normal !text-[var(--detail-property-text)] !shadow-none';

/**
 * 触发器：完全隐形，只负责交互。
 * 用于「mirror 层展示头像/文案 + 选择器盖在上面」的写法，避免和 mirror 层的文字重影。
 */
export const SIDEBAR_USER_SELECT_MIRROR_INPUT_CLASS =
    '!h-full !min-h-[30px] !rounded-full !border-0 !bg-transparent !p-0 !text-transparent !caret-transparent !shadow-none placeholder:!text-transparent';

export const SIDEBAR_USER_SELECT_CLASS_NAMES = {
    dropdown: SIDEBAR_USER_SELECT_DROPDOWN_CLASS,
    input: SIDEBAR_USER_SELECT_INPUT_CLASS,
    section: '!hidden',
    option: SIDEBAR_USER_SELECT_OPTION_CLASS,
} as const;

/** mirror 写法用：只把 input 换成隐形版，其余与上面一致 */
export const SIDEBAR_USER_SELECT_MIRROR_CLASS_NAMES = {
    ...SIDEBAR_USER_SELECT_CLASS_NAMES,
    input: SIDEBAR_USER_SELECT_MIRROR_INPUT_CLASS,
} as const;

/** 三个侧栏都一致的基础 props；调用点仍可逐项覆盖 */
export const SIDEBAR_USER_SELECT_BASE_PROPS = {
    size: 'xs' as const,
    h: 30,
    withSearchBox: true,
    triggerSearchBoxFocus: true,
    maxDropdownHeight: 260,
    withinPortal: true,
    zIndex: 1300,
    noDefaultIcon: true,
} as const;

export interface SidebarUserOption {
    value: string;
    label: string;
    avatarUrl?: string | null;
    /** 头像取首字母时优先用它（部分接口 label 是中文名、username 是英文名） */
    username?: string;
}

/**
 * 下拉里一行用户：头像 + 姓名（+ 右侧勾选态之类的自定义节点）。
 * 勾选标记各家不同（Checkbox / SelectItemCheckIcon / 自绘圆点），所以留给调用点传。
 */
export function SidebarUserOptionRow({
    avatarUrl,
    label,
    avatarName,
    trailing,
}: {
    avatarUrl?: string | null;
    label: string;
    /** 头像用的名字，不传则用 label */
    avatarName?: string;
    trailing?: ReactNode;
}) {
    const name = avatarName || label;
    return (
        <span className="flex w-full min-w-0 items-center gap-2">
            <GateAvatar size={20} src={avatarUrl || null} name={name} rounded autoContrast className="shrink-0">
                {!avatarUrl && name.slice(0, 1)}
            </GateAvatar>
            <CascaderOptionLabel text={label} zIndex={1700}>{label}</CascaderOptionLabel>
            {trailing}
        </span>
    );
}

/** 多选下拉右侧的已选勾选图标（需求 / 项目 / BUG 关注人共用） */
export function SidebarUserOptionCheck({ checked }: { checked?: boolean }) {
    if (!checked) return null;
    return (
        <svg
            width="16"
            height="16"
            viewBox="0 0 16 16"
            fill="none"
            xmlns="http://www.w3.org/2000/svg"
            className="ml-auto size-4 shrink-0 text-[var(--color-icon-icon-primary,#303236)]"
            aria-hidden
        >
            <path
                fillRule="evenodd"
                clipRule="evenodd"
                d="M7.99967 1.33301C11.6816 1.33301 14.6663 4.31778 14.6663 7.99967C14.6663 11.6816 11.6816 14.6663 7.99967 14.6663C4.31778 14.6663 1.33301 11.6816 1.33301 7.99967C1.33301 4.31778 4.31778 1.33301 7.99967 1.33301ZM11.0824 5.44564C10.9443 5.3243 10.7339 5.33768 10.6123 5.47559L7.2985 9.23796L5.48405 7.44694C5.353 7.31759 5.142 7.31911 5.0127 7.4502L4.5446 7.9248C4.41537 8.05584 4.41687 8.26688 4.54785 8.39616L7.06543 10.8812C7.229 11.0426 7.4949 11.0334 7.64681 10.861L11.613 6.3571C11.7345 6.21898 11.721 6.00871 11.583 5.88704L11.0824 5.44564Z"
                fill="currentColor"
            />
        </svg>
    );
}

/** 项目成员选择器下拉宽度 */
export const PROJECT_MEMBER_PICKER_POPOVER_WIDTH = 340;

/**
 * 项目成员选择器下拉样式。
 * SearchMultiSelect 的已选背景通过 dropdown 上的 --gui-select-item-checked-bg 控制，不是 data-combobox-selected。
 */
export const PROJECT_MEMBER_PICKER_CLASS_NAMES = {
    dropdown: `[--gui-select-item-checked-bg:var(--project-member-picker-option-checked-bg,var(--color-cmpt-bluefunct-bg,#ebf6ff))] [--gui-select-item-r:6px] project-member-picker-dropdown`,
    option: 'project-member-picker-option',
} as const;

type SearchSelectProps = ComponentProps<typeof GateSearchSelect>;
type SearchMultiSelectProps = ComponentProps<typeof GateSearchMultiSelect>;
/** 单选 / 多选的 targetComponent props 只在 value 类型上不同，包装时只关心 onClick */
// eslint-disable-next-line @typescript-eslint/no-explicit-any
type AnyTargetComponent = (props: any) => ReactNode;

/** 触发器展示形态：normal = 自己显示当前值；mirror = 隐形，由外层 mirror 层显示 */
type SidebarUserSelectAppearance = 'normal' | 'mirror';

function mergeClassNames(
    appearance: SidebarUserSelectAppearance,
    overrides: Record<string, string | undefined> | undefined,
    dropdownMarkerClass: string,
) {
    const base = appearance === 'mirror'
        ? SIDEBAR_USER_SELECT_MIRROR_CLASS_NAMES
        : SIDEBAR_USER_SELECT_CLASS_NAMES;
    const merged: Record<string, string | undefined> = { ...base, ...(overrides ?? {}) };
    merged.dropdown = `${merged.dropdown ?? ''} ${dropdownMarkerClass}`.trim();
    return merged;
}

/**
 * 下拉展开后把焦点放到搜索框。
 *
 * gate-ui 自己的 `triggerSearchBoxFocus` 挂在内部 useCombobox 的 onDropdownOpen 上，
 * 只有「点击选择器自身的 trigger」这条路径会触发；受控 `dropdownOpened` 和
 * `defaultDropdownOpened` 两种开法都走不到，所以这里补一层兜底。
 */
export function useAutoFocusSearchBox(opened: boolean, markerClass: string, requestToken = 0, preventScroll = false) {
    useEffect(() => {
        if ((!opened && requestToken === 0) || typeof document === 'undefined') return;
        // 下拉可能是 portal 延后挂载、常驻挂载后再显示、或被触发器的点击抢回焦点，
        // 所以每 50ms 试一次，最长约 2 秒（首次打开要等下拉挂载，实测接近 1 秒），聚焦成功就停
        let attempts = 0;
        const timer = window.setInterval(() => {
            attempts += 1;
            const dropdown = document.querySelector(`.${markerClass}`);
            // 不能按 input[type=search] 找：gate-ui 的 Input 把 type 当成视觉变体消费了，
            // DOM 上的 type 走的是 htmlType，SearchSelect 并没有传。下拉里唯一的 input
            // 就是搜索框（选项是 div），所以直接取 input。
            const inputs = Array.from(dropdown?.querySelectorAll<HTMLInputElement>('input:not([type=checkbox]):not([type=radio])') ?? []);
            // 移动端布局会同时渲染 h5 版搜索框，只取当前可见的那个；隐藏的 input 聚焦不上
            const input = inputs.find((item) => item.getClientRects().length > 0);
            if (input && document.activeElement !== input) input.focus({ preventScroll });
            if ((input && document.activeElement === input) || attempts >= 40) window.clearInterval(timer);
        }, 50);
        return () => window.clearInterval(timer);
    }, [markerClass, opened, requestToken, preventScroll]);
}

/**
 * 给直接使用 gate-ui SearchSelect 的选人下拉补自动聚焦：返回一个 class，
 * 调用方把它拼进 `classNames.dropdown`，下拉展开（opened=true）时聚焦搜索框。
 */
export function useSearchBoxAutoFocusClass(opened: boolean) {
    const markerClass = `user-picker-focus-${useId().replace(/[^a-zA-Z0-9_-]/g, '')}`;
    useAutoFocusSearchBox(opened, markerClass);
    return markerClass;
}

/** 同时兼容受控 `dropdownOpened`、`defaultDropdownOpened` 和组件内部自开三种情况 */
function useDropdownOpenState({
    dropdownOpened,
    defaultDropdownOpened,
    onDropdownOpen,
    onDropdownClose,
}: {
    dropdownOpened?: boolean;
    defaultDropdownOpened?: boolean;
    onDropdownOpen?: () => void;
    onDropdownClose?: () => void;
}) {
    const [uncontrolledOpen, setUncontrolledOpen] = useState(Boolean(defaultDropdownOpened));
    const openRef = useRef(onDropdownOpen);
    const closeRef = useRef(onDropdownClose);
    openRef.current = onDropdownOpen;
    closeRef.current = onDropdownClose;

    return {
        opened: dropdownOpened ?? uncontrolledOpen,
        handlers: {
            onDropdownOpen: () => {
                setUncontrolledOpen(true);
                openRef.current?.();
            },
            onDropdownClose: () => {
                setUncontrolledOpen(false);
                closeRef.current?.();
            },
        },
    };
}

function useSidebarUserSelectSetup({
    preventFocusScroll,
    appearance,
    classNames,
    dropdownOpened,
    defaultDropdownOpened,
    onDropdownOpen,
    onDropdownClose,
    targetComponent,
}: {
    appearance: SidebarUserSelectAppearance;
    preventFocusScroll?: boolean;
    classNames?: unknown;
    dropdownOpened?: boolean;
    defaultDropdownOpened?: boolean;
    onDropdownOpen?: () => void;
    onDropdownClose?: () => void;
    targetComponent?: AnyTargetComponent;
}) {
    // useId 带冒号等 CSS 选择器非法字符，转成 class 安全的形式
    const markerClass = `sidebar-user-select-${useId().replace(/[^a-zA-Z0-9_-]/g, '')}`;
    const { opened, handlers } = useDropdownOpenState({
        dropdownOpened,
        defaultDropdownOpened,
        onDropdownOpen,
        onDropdownClose,
    });
    // 自定义 targetComponent 点开下拉时 gate-ui 不回调 onDropdownOpen，也不触发 triggerSearchBoxFocus，
    // 这里包一层触发器的 onClick，点击后主动尝试聚焦（下拉若是被关掉的，找不到可见搜索框就什么都不做）
    const [focusRequest, setFocusRequest] = useState(0);
    useAutoFocusSearchBox(opened, markerClass, focusRequest, preventFocusScroll);
    const wrappedTargetComponent = useMemo(() => {
        if (!targetComponent) return undefined;
        const Target = targetComponent;
        // eslint-disable-next-line @typescript-eslint/no-explicit-any
        return function SidebarUserSelectTarget(props: any) {
            return (
                <Target
                    {...props}
                    onClick={(event: unknown) => {
                        props.onClick(event);
                        setFocusRequest((token) => token + 1);
                    }}
                />
            );
        };
    }, [targetComponent]);
    return {
        handlers,
        targetComponent: wrappedTargetComponent,
        mergedClassNames: mergeClassNames(
            appearance,
            classNames as Record<string, string | undefined> | undefined,
            markerClass,
        ),
    };
}

export function SidebarUserSelect({
    preventFocusScroll,
    appearance = 'normal',
    classNames,
    ...rest
}: SearchSelectProps & { appearance?: SidebarUserSelectAppearance; preventFocusScroll?: boolean }) {
    const { handlers, mergedClassNames, targetComponent } = useSidebarUserSelectSetup({
        preventFocusScroll,
        appearance,
        classNames,
        dropdownOpened: rest.dropdownOpened,
        defaultDropdownOpened: rest.defaultDropdownOpened,
        onDropdownOpen: rest.onDropdownOpen,
        onDropdownClose: rest.onDropdownClose,
        targetComponent: rest.targetComponent as AnyTargetComponent | undefined,
    });
    return (
        <GateSearchSelect
            {...SIDEBAR_USER_SELECT_BASE_PROPS}
            {...rest}
            {...propertyMenuProps('people')}
            nothingFound={rest.nothingFound ?? <PropertyMenuFeedback loading={rest.loading || rest.searchBoxLoading} />}
            {...handlers}
            targetComponent={targetComponent as SearchSelectProps['targetComponent']}
            classNames={mergedClassNames}
        />
    );
}

export function SidebarUserMultiSelect({
    appearance = 'normal',
    classNames,
    ...rest
}: SearchMultiSelectProps & { appearance?: SidebarUserSelectAppearance }) {
    const { handlers, mergedClassNames, targetComponent } = useSidebarUserSelectSetup({
        appearance,
        classNames,
        dropdownOpened: rest.dropdownOpened,
        defaultDropdownOpened: rest.defaultDropdownOpened,
        onDropdownOpen: rest.onDropdownOpen,
        onDropdownClose: rest.onDropdownClose,
        targetComponent: rest.targetComponent as AnyTargetComponent | undefined,
    });
    return (
        <GateSearchMultiSelect
            {...SIDEBAR_USER_SELECT_BASE_PROPS}
            {...rest}
            {...propertyMenuProps('people')}
            nothingFound={rest.nothingFound ?? <PropertyMenuFeedback loading={rest.loading || rest.searchBoxLoading} />}
            {...handlers}
            targetComponent={targetComponent as SearchMultiSelectProps['targetComponent']}
            classNames={mergedClassNames}
        />
    );
}
