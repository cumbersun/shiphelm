import {
    Children,
    Fragment,
    isValidElement,
    type CSSProperties,
    type ComponentProps,
    type ReactElement,
    type ReactNode,
} from 'react';
import * as Popover from '@radix-ui/react-popover';
import { IconCheck } from './icons';
import {
    applyDisabledToChild,
    createOverlayContext,
    useOverlayOpenState,
    type OverlayRootProps,
    type OverlayTriggerProps,
} from './overlayShared';

/**
 * Radix-style PopupMenu with start-aligned popover content.
 */
const { Ctx, useOverlayContext } = createOverlayContext('PopupMenu');

export type PopupMenuContextValue = ReturnType<typeof useOverlayOpenState>;

export function usePopupMenu(): PopupMenuContextValue {
    return useOverlayContext('usePopupMenu');
}

export type PopupMenuTriggerProps = OverlayTriggerProps;

function PopupMenuTrigger(_props: PopupMenuTriggerProps): null {
    return null;
}

type GatePopupMenuProps = ComponentProps<'div'> & {
    menu?: Array<{
        key: string | number;
        label: ReactNode;
        icon?: ReactNode;
        disabled?: boolean;
        checked?: boolean;
        dividerBefore?: boolean;
        onClick?: () => void;
        multiline?: boolean;
    }>;
    popupRender?: (props: {
        menu: Array<{
            key: string | number;
            label: ReactNode;
            icon?: ReactNode;
            disabled?: boolean;
            checked?: boolean;
            dividerBefore?: boolean;
            onClick?: () => void;
            multiline?: boolean;
        }>;
    }) => ReactNode;
    size?: 'sm' | 'md';
    classNames?: {
        root?: string;
        trigger?: string;
        content?: string;
        item?: string;
        icon?: string;
        label?: string;
    };
    styles?: {
        root?: CSSProperties;
        trigger?: CSSProperties;
        content?: CSSProperties;
        item?: CSSProperties;
        icon?: CSSProperties;
        label?: CSSProperties;
    };
    modal?: boolean;
    dir?: 'ltr' | 'rtl';
    onOpenAutoFocus?: ComponentProps<typeof Popover.Content>['onOpenAutoFocus'];
    onCloseAutoFocus?: ComponentProps<typeof Popover.Content>['onCloseAutoFocus'];
    align?: ComponentProps<typeof Popover.Content>['align'];
    side?: ComponentProps<typeof Popover.Content>['side'];
    sideOffset?: ComponentProps<typeof Popover.Content>['sideOffset'];
};

export type PopupMenuContentProps = Omit<
    GatePopupMenuProps,
    'children' | 'open' | 'defaultOpen' | 'onOpenChange'
> & {
    onClose?: () => void;
};

function PopupMenuContent(_props: PopupMenuContentProps): null {
    return null;
}

export type PopupMenuRootProps = OverlayRootProps;

function isElementOfType(child: ReactNode, type: unknown): child is ReactElement {
    return isValidElement(child) && child.type === type;
}

function PopupMenuRoot({
    children,
    open: openProp,
    defaultOpen,
    onOpenChange,
    disabled = false,
}: PopupMenuRootProps) {
    const state = useOverlayOpenState({ open: openProp, defaultOpen, onOpenChange, disabled });

    let triggerProps: PopupMenuTriggerProps | null = null;
    let contentProps: PopupMenuContentProps | null = null;

    Children.forEach(children, (child) => {
        if (isElementOfType(child, PopupMenuTrigger)) {
            triggerProps = child.props as PopupMenuTriggerProps;
            return;
        }
        if (isElementOfType(child, PopupMenuContent)) {
            contentProps = child.props as PopupMenuContentProps;
        }
    });

    if (!triggerProps) {
        throw new Error('PopupMenu.Trigger is required as a child of <PopupMenu>');
    }
    if (!contentProps) {
        throw new Error('PopupMenu.Content is required as a child of <PopupMenu>');
    }

    const resolvedTrigger = triggerProps as PopupMenuTriggerProps;
    const resolvedContent = contentProps as PopupMenuContentProps;
    const {
        onClose,
        menu = [],
        popupRender,
        classNames,
        styles,
        size = 'md',
        modal = false,
        onOpenAutoFocus,
        onCloseAutoFocus,
        onPointerEnter,
        onPointerLeave,
        align = 'start',
        side = 'bottom',
        sideOffset = 5,
        onMouseEnter,
        onMouseLeave,
        'aria-label': ariaLabel,
        'aria-labelledby': ariaLabelledBy,
    } = resolvedContent;
    const triggerNode = applyDisabledToChild('PopupMenu.Trigger', resolvedTrigger, state.disabled);

    const defaultContentClassName = size === 'sm'
        ? 'z-[1500] min-w-[160px] rounded-[8px] border border-solid border-[var(--color-line-divider-strong,#f2f3f4)] bg-[var(--color-layer-1,#fff)] p-1 shadow-[0_4px_14px_rgba(0,0,0,0.08)]'
        : 'z-[1500] min-w-[180px] rounded-[8px] border border-solid border-[var(--color-line-divider-strong,#f2f3f4)] bg-[var(--color-layer-1,#fff)] p-2 shadow-[0_4px_14px_rgba(0,0,0,0.08)]';

    const defaultItemClassName = 'flex w-full items-center gap-2 rounded-[6px] px-2 py-2.5 text-left text-[14px] font-medium leading-[1.3] text-[var(--color-text-text-primary,#070808)] hover:bg-[var(--color-cmpt-input,#f5f6f7)] disabled:cursor-not-allowed disabled:opacity-40';

    const hasCheckableItems = menu.some((item) => item.checked !== undefined);
    const contentNode = popupRender
        ? popupRender({ menu })
        : (
            <div className="flex w-full flex-col items-start" role={hasCheckableItems ? 'menu' : undefined}>
                {menu.map((item) => (
                    <Fragment key={item.key}>
                        {item.dividerBefore ? <div role="separator" className="my-1 h-px w-full shrink-0 bg-[var(--color-line-divider-strong,#f2f3f4)]" /> : null}
                        <button
                            type="button"
                            role={hasCheckableItems ? (item.checked === undefined ? 'menuitem' : 'menuitemcheckbox') : undefined}
                            aria-checked={item.checked}
                            disabled={item.disabled}
                            className={classNames?.item ?? defaultItemClassName}
                            style={styles?.item}
                            onClick={() => {
                                if (item.disabled) return;
                                item.onClick?.();
                                const wasOpen = state.open;
                                state.setOpen(false);
                                if (wasOpen) {
                                    onClose?.();
                                }
                            }}
                        >
                            {item.icon ? (
                                <span className={classNames?.icon} style={styles?.icon}>
                                    {item.icon}
                                </span>
                            ) : null}
                            <span className={classNames?.label} style={styles?.label}>
                                {item.label}
                            </span>
                            {item.checked !== undefined ? (
                                <span className="ml-auto flex size-[16px] shrink-0 items-center justify-center" aria-hidden>
                                    {item.checked ? <IconCheck size={14} stroke={2} /> : null}
                                </span>
                            ) : null}
                        </button>
                    </Fragment>
                ))}
            </div>
        );

    return (
        <Ctx.Provider value={state}>
            <Popover.Root
                open={state.open}
                defaultOpen={defaultOpen}
                onOpenChange={(next) => {
                    if (next && state.disabled) return;
                    const wasOpen = state.open;
                    state.setOpen(next);
                    if (wasOpen && !next) {
                        onClose?.();
                    }
                }}
                modal={modal}
            >
                <Popover.Trigger asChild>
                    {triggerNode}
                </Popover.Trigger>
                <Popover.Portal>
                    <Popover.Content
                        onMouseEnter={onMouseEnter}
                        onMouseLeave={onMouseLeave}
                        side={side}
                        aria-label={ariaLabel}
                        aria-labelledby={ariaLabelledBy}
                        align={align}
                        sideOffset={sideOffset}
                        className={classNames?.content ?? defaultContentClassName}
                        style={styles?.content}
                        onOpenAutoFocus={onOpenAutoFocus}
                        onCloseAutoFocus={onCloseAutoFocus}
                        onPointerEnter={onPointerEnter}
                        onPointerLeave={onPointerLeave}
                    >
                        {contentNode}
                    </Popover.Content>
                </Popover.Portal>
            </Popover.Root>
        </Ctx.Provider>
    );
}

export const PopupMenu = Object.assign(PopupMenuRoot, {
    Root: PopupMenuRoot,
    Trigger: PopupMenuTrigger,
    Content: PopupMenuContent,
    usePopupMenu,
});

PopupMenuRoot.displayName = 'PopupMenu';
PopupMenuTrigger.displayName = 'PopupMenu.Trigger';
PopupMenuContent.displayName = 'PopupMenu.Content';
