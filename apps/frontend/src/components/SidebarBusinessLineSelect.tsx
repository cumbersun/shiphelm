import { useRecentBusinessLines } from './useRecentBusinessLines';
import { SIDEBAR_BUSINESS_OPTION_HEIGHT, SIDEBAR_BUSINESS_SEARCH_HEIGHT, SIDEBAR_BUSINESS_PANEL_CLASS } from './sidebarBusinessLinePresentation';
import { useEffect, useId, useRef, useState } from 'react';
import type { SelectProps } from '@gate/gate-ui';
import { BusinessLineCascader, type BusinessLineCascaderProps } from './BusinessLineCascader';

/**
 * 详情页右侧属性面板里「选择业务线」的统一实现（需求 / BUG / 任务详情共用）。
 *
 * 底层还是 BusinessLineCascader，这里只收敛侧栏形态的那套 props：
 * 透明触发器、13px 常规字体、32px 选项行高、32px 搜索框、下拉右对齐、最大宽度 360。
 * 抽出来之前 BUG 详情是「裸用」默认尺寸，需求详情才带这一整套覆盖。
 *
 * 放在 components/ 而不是 ui/：BusinessLineCascader 自己 import 了 `@/ui`，
 * 包装层若放进 ui barrel 会形成循环依赖。
 */

/** 外层：撑满字段行高度 */
const SIDEBAR_BUSINESS_SELECT_SHELL_CLASS = 'h-full w-full [&_[class*="gui_select"]]:!h-full';

/** mirror 形态额外把组件自绘的值藏掉，交给外层 mirror 层显示 */
const SIDEBAR_BUSINESS_SELECT_MIRROR_SHELL_CLASS =
    `${SIDEBAR_BUSINESS_SELECT_SHELL_CLASS} [&_[data-testid$="-value"]]:!hidden`;

/** 触发器输入框：透明底、无边框、无阴影，当前值可见 */
export const SIDEBAR_BUSINESS_SELECT_INPUT_CLASS =
    '!h-6 !min-h-6 !rounded-full !border-0 !bg-transparent !shadow-none !text-[12px] !font-normal';

/**
 * 触发器输入框：完全隐形，只负责交互。
 * 文字/光标/placeholder 一起透明，否则会和外层 mirror 层的文案重影。
 */
export const SIDEBAR_BUSINESS_SELECT_MIRROR_INPUT_CLASS =
    '!h-6 !min-h-6 !rounded-full !border-0 !bg-transparent !p-0 !text-transparent !caret-transparent !shadow-none placeholder:!text-transparent';

export const SIDEBAR_BUSINESS_SELECT_OPTION_HEIGHT = SIDEBAR_BUSINESS_OPTION_HEIGHT;
export const SIDEBAR_BUSINESS_SELECT_DROPDOWN_POSITION = 'bottom-end' as const;

/** 触发器展示形态：normal = 自己显示当前值；mirror = 隐形，由外层 mirror 层显示 */
export type SidebarBusinessSelectAppearance = 'normal' | 'mirror';

export interface SidebarBusinessLineSelectProps extends BusinessLineCascaderProps {
    appearance?: SidebarBusinessSelectAppearance;
}

/**
 * 下拉展开后把焦点放到搜索框。
 *
 * CascaderSelect 的搜索框没有对外暴露 ref，但面板和搜索框都带 data-testid，
 * 用它定位最稳；面板是 portal 渲染的，展开那一帧还没挂上，所以重试几次。
 */
function useAutoFocusCascaderSearch(opened: boolean, testId: string) {
    useEffect(() => {
        if (!opened || typeof document === 'undefined') return;
        let done = false;
        const timers = [0, 60, 160].map((delay) => window.setTimeout(() => {
            if (done) return;
            const input = document.querySelector<HTMLInputElement>(`[data-testid="${testId}-search"]`);
            if (!input || document.activeElement === input) return;
            input.focus();
            done = true;
        }, delay));
        return () => {
            done = true;
            timers.forEach((timer) => window.clearTimeout(timer));
        };
    }, [opened, testId]);
}

export function SidebarBusinessLineSelect({
    appearance = 'normal',
    className,
    panelClassName,
    selectProps,
    renderValue,
    testId,
    defaultOpened,
    onOpenChange,
    onChange,
    ...rest
}: SidebarBusinessLineSelectProps) {
    const { recentValues, remember } = useRecentBusinessLines();
    const isMirror = appearance === 'mirror';
    // useId 带冒号等选择器非法字符，转成属性值里安全的形式
    const fallbackTestId = `sidebar-business-select-${useId().replace(/[^a-zA-Z0-9_-]/g, '')}`;
    // 调用点自带 testId 时沿用它，避免覆盖既有测试锚点
    const resolvedTestId = testId ?? fallbackTestId;
    const [opened, setOpened] = useState(Boolean(defaultOpened));
    const openChangeRef = useRef(onOpenChange);
    openChangeRef.current = onOpenChange;
    useAutoFocusCascaderSearch(opened, resolvedTestId);
    const shellClass = isMirror
        ? SIDEBAR_BUSINESS_SELECT_MIRROR_SHELL_CLASS
        : SIDEBAR_BUSINESS_SELECT_SHELL_CLASS;
    const inputClass = isMirror
        ? SIDEBAR_BUSINESS_SELECT_MIRROR_INPUT_CLASS
        : SIDEBAR_BUSINESS_SELECT_INPUT_CLASS;
    const mergedSelectProps: Partial<SelectProps> = {
        // mirror 形态下右侧箭头也不该露出来
        ...(isMirror ? { rightSection: <span aria-hidden /> } : {}),
        ...(selectProps ?? {}),
        classNames: {
            input: inputClass,
            ...((selectProps?.classNames as Record<string, string> | undefined) ?? {}),
        },
    };

    return (
        <BusinessLineCascader
            size="sm"
            searchable
            recentValues={recentValues}
            onChange={next => { if (next) remember([next]); onChange?.(next); }}
            searchPlaceholder="搜索业务线"
            optionHeight={SIDEBAR_BUSINESS_SELECT_OPTION_HEIGHT}
            searchInputHeight={SIDEBAR_BUSINESS_SEARCH_HEIGHT}
            position={SIDEBAR_BUSINESS_SELECT_DROPDOWN_POSITION}
            withinPortal
            zIndex={1300}
            allowClear={false}
            {...rest}
            testId={resolvedTestId}
            defaultOpened={defaultOpened}
            onOpenChange={(next) => {
                setOpened(next);
                openChangeRef.current?.(next);
            }}
            className={`${shellClass} ${className ?? ''}`.trim()}
            panelClassName={`${SIDEBAR_BUSINESS_PANEL_CLASS} ${panelClassName ?? ''}`.trim()}
            selectProps={mergedSelectProps}
            // mirror 形态下值由外层展示，选择器本身不渲染
            renderValue={isMirror ? (renderValue ?? (() => null)) : renderValue}
        />
    );
}
