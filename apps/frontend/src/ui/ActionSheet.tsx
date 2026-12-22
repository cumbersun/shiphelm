import { type ComponentProps, type ReactElement } from 'react';
import { ActionSheet as GateActionSheet } from '@gate/gate-ui';
import {
    createOverlayContext,
    renderOverlayClose,
    renderOverlayTrigger,
    useOverlayOpenState,
    type OverlayCloseProps,
    type OverlayRootProps,
    type OverlayTriggerProps,
} from './overlayShared';

/**
 * Radix-style ActionSheet over @gate/gate-ui ActionSheet (H5 action panel).
 *
 * @example
 * ```tsx
 * <ActionSheet>
 *   <ActionSheet.Trigger>
 *     <Button>更多操作</Button>
 *   </ActionSheet.Trigger>
 *   <ActionSheet.Content
 *     title="选择操作"
 *     cancelText="取消"
 *     actions={[
 *       { key: 'edit', label: '编辑' },
 *       { key: 'delete', label: '删除', danger: true },
 *     ]}
 *     onAction={(action) => console.log(action.key)}
 *   />
 * </ActionSheet>
 * ```
 */

const { Ctx, useOverlayContext } = createOverlayContext('ActionSheet');

export type ActionSheetContextValue = ReturnType<typeof useOverlayOpenState>;

export function useActionSheet(): ActionSheetContextValue {
    return useOverlayContext('useActionSheet');
}

// ---------------------------------------------------------------------------
// Root
// ---------------------------------------------------------------------------

export type ActionSheetRootProps = OverlayRootProps;

function ActionSheetRoot({ children, open, defaultOpen, onOpenChange, disabled }: ActionSheetRootProps) {
    const value = useOverlayOpenState({ open, defaultOpen, onOpenChange, disabled });
    return <Ctx.Provider value={value}>{children}</Ctx.Provider>;
}

// ---------------------------------------------------------------------------
// Trigger / Close
// ---------------------------------------------------------------------------

export type ActionSheetTriggerProps = OverlayTriggerProps;
export type ActionSheetCloseProps = OverlayCloseProps;

function ActionSheetTrigger(props: ActionSheetTriggerProps): ReactElement {
    const state = useOverlayContext('ActionSheet.Trigger');
    return renderOverlayTrigger('ActionSheet.Trigger', props, state);
}

function ActionSheetClose(props: ActionSheetCloseProps): ReactElement {
    const state = useOverlayContext('ActionSheet.Close');
    return renderOverlayClose('ActionSheet.Close', props, state);
}

// ---------------------------------------------------------------------------
// Content
// ---------------------------------------------------------------------------

type GateActionSheetProps = ComponentProps<typeof GateActionSheet>;

export type ActionSheetContentProps = Omit<GateActionSheetProps, 'opened' | 'onClose'> & {
    /** Extra close side-effect after context close */
    onClose?: () => void;
    /**
     * When true (default), close the sheet after a non-disabled action is chosen.
     */
    closeOnAction?: boolean;
};

function ActionSheetContent({
    children,
    onClose,
    onAction,
    closeOnAction = true,
    ...rest
}: ActionSheetContentProps) {
    const { open, onClose: close } = useOverlayContext('ActionSheet.Content');

    return (
        <GateActionSheet
            {...rest}
            opened={open}
            onClose={() => {
                close();
                onClose?.();
            }}
            onAction={(action, index) => {
                onAction?.(action, index);
                if (closeOnAction && !action.disabled) {
                    close();
                }
            }}
        >
            {children}
        </GateActionSheet>
    );
}

// ---------------------------------------------------------------------------
// Compound export
// ---------------------------------------------------------------------------

export const ActionSheet = Object.assign(ActionSheetRoot, {
    Root: ActionSheetRoot,
    Trigger: ActionSheetTrigger,
    Content: ActionSheetContent,
    Close: ActionSheetClose,
    useActionSheet,
});

ActionSheetRoot.displayName = 'ActionSheet';
ActionSheetTrigger.displayName = 'ActionSheet.Trigger';
ActionSheetContent.displayName = 'ActionSheet.Content';
ActionSheetClose.displayName = 'ActionSheet.Close';
