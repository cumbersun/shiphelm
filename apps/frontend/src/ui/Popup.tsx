import {
    type ComponentProps,
    type CSSProperties,
    type HTMLAttributes,
    type ReactElement,
    type ReactNode,
} from 'react';
import { Popup as GatePopup } from '@gate/gate-ui';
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
 * Radix-style Popup over @gate/gate-ui Popup (H5 bottom/top sheet).
 *
 * @example
 * ```tsx
 * <Popup>
 *   <Popup.Trigger>
 *     <Button>筛选</Button>
 *   </Popup.Trigger>
 *   <Popup.Content title="筛选条件" position="bottom">
 *     <p>内容…</p>
 *     <Popup.Close>
 *       <Button type="primary">完成</Button>
 *     </Popup.Close>
 *   </Popup.Content>
 * </Popup>
 * ```
 */

const { Ctx, useOverlayContext } = createOverlayContext('Popup');

export type PopupContextValue = ReturnType<typeof useOverlayOpenState>;

export function usePopup(): PopupContextValue {
    return useOverlayContext('usePopup');
}

// ---------------------------------------------------------------------------
// Root
// ---------------------------------------------------------------------------

export type PopupRootProps = OverlayRootProps;

function PopupRoot({ children, open, defaultOpen, onOpenChange, disabled }: PopupRootProps) {
    const value = useOverlayOpenState({ open, defaultOpen, onOpenChange, disabled });
    return <Ctx.Provider value={value}>{children}</Ctx.Provider>;
}

// ---------------------------------------------------------------------------
// Trigger / Close
// ---------------------------------------------------------------------------

export type PopupTriggerProps = OverlayTriggerProps;
export type PopupCloseProps = OverlayCloseProps;

function PopupTrigger(props: PopupTriggerProps): ReactElement {
    const state = useOverlayContext('Popup.Trigger');
    return renderOverlayTrigger('Popup.Trigger', props, state);
}

function PopupClose(props: PopupCloseProps): ReactElement {
    const state = useOverlayContext('Popup.Close');
    return renderOverlayClose('Popup.Close', props, state);
}

// ---------------------------------------------------------------------------
// Content
// ---------------------------------------------------------------------------

type GatePopupProps = ComponentProps<typeof GatePopup>;

export type PopupContentProps = Omit<GatePopupProps, 'opened' | 'onClose'> & {
    /** Extra close side-effect after context close */
    onClose?: () => void;
};

function PopupContent({ children, onClose, ...rest }: PopupContentProps) {
    const { open, onClose: close } = useOverlayContext('Popup.Content');

    return (
        <GatePopup
            {...rest}
            opened={open}
            onClose={() => {
                close();
                onClose?.();
            }}
        >
            {children}
        </GatePopup>
    );
}

// ---------------------------------------------------------------------------
// Optional body wrapper
// ---------------------------------------------------------------------------

export type PopupBodyProps = HTMLAttributes<HTMLDivElement> & {
    children?: ReactNode;
    className?: string;
    style?: CSSProperties;
};

function PopupBody({ children, ...rest }: PopupBodyProps) {
    return <div {...rest}>{children}</div>;
}

// ---------------------------------------------------------------------------
// Compound export
// ---------------------------------------------------------------------------

export const Popup = Object.assign(PopupRoot, {
    Root: PopupRoot,
    Trigger: PopupTrigger,
    Content: PopupContent,
    Body: PopupBody,
    Close: PopupClose,
    usePopup,
});

PopupRoot.displayName = 'Popup';
PopupTrigger.displayName = 'Popup.Trigger';
PopupContent.displayName = 'Popup.Content';
PopupBody.displayName = 'Popup.Body';
PopupClose.displayName = 'Popup.Close';
