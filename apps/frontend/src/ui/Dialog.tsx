import {
    type ComponentProps,
    type CSSProperties,
    type HTMLAttributes,
    type ReactElement,
    type ReactNode,
} from 'react';
import { Modal as GateModal } from '@gate/gate-ui';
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
 * Radix-style Dialog over @gate/gate-ui Modal.
 *
 * @example
 * ```tsx
 * <Dialog>
 *   <Dialog.Trigger>
 *     <Button type="primary">打开</Button>
 *   </Dialog.Trigger>
 *   <Dialog.Content type="sm" title="确认操作">
 *     <p>确定要执行吗？</p>
 *     <Dialog.Footer>
 *       <Dialog.Close>
 *         <Button type="secondary">取消</Button>
 *       </Dialog.Close>
 *       <Button type="primary">确定</Button>
 *     </Dialog.Footer>
 *   </Dialog.Content>
 * </Dialog>
 * ```
 */

const { Ctx, useOverlayContext } = createOverlayContext('Dialog');

export type DialogContextValue = ReturnType<typeof useOverlayOpenState>;

/** Read open/close from any descendant (e.g. custom footer actions). */
export function useDialog(): DialogContextValue {
    return useOverlayContext('useDialog');
}

// ---------------------------------------------------------------------------
// Root
// ---------------------------------------------------------------------------

export type DialogProps = OverlayRootProps;

function DialogRoot({ children, open, defaultOpen, onOpenChange, disabled }: DialogProps) {
    const value = useOverlayOpenState({ open, defaultOpen, onOpenChange, disabled });
    return <Ctx.Provider value={value}>{children}</Ctx.Provider>;
}

// ---------------------------------------------------------------------------
// Trigger / Close
// ---------------------------------------------------------------------------

export type DialogTriggerProps = OverlayTriggerProps;
export type DialogCloseProps = OverlayCloseProps;

function DialogTrigger(props: DialogTriggerProps): ReactElement {
    const state = useOverlayContext('Dialog.Trigger');
    return renderOverlayTrigger('Dialog.Trigger', props, state);
}

function DialogClose(props: DialogCloseProps): ReactElement {
    const state = useOverlayContext('Dialog.Close');
    return renderOverlayClose('Dialog.Close', props, state);
}

// ---------------------------------------------------------------------------
// Content
// ---------------------------------------------------------------------------

type GateModalProps = ComponentProps<typeof GateModal>;

export type DialogContentProps = Omit<GateModalProps, 'opened' | 'onClose'> & {
    /** Extra close side-effect after context close */
    onClose?: () => void;
};

function DialogContent({ children, onClose, ...rest }: DialogContentProps) {
    const { open, onClose: close } = useOverlayContext('Dialog.Content');

    return (
        <GateModal
            {...rest}
            data-agent-modal-priority={open && rest.withOverlay !== false ? 'true' : undefined}
            opened={open}
            onClose={() => {
                close();
                onClose?.();
            }}
        >
            {children}
        </GateModal>
    );
}

// ---------------------------------------------------------------------------
// Structural parts
// ---------------------------------------------------------------------------

const DialogHeader = GateModal.Header;
const DialogFooter = GateModal.Footer;

export type DialogBodyProps = HTMLAttributes<HTMLDivElement> & {
    children?: ReactNode;
    className?: string;
    style?: CSSProperties;
};

function DialogBody({ children, ...rest }: DialogBodyProps) {
    return <div {...rest}>{children}</div>;
}

// ---------------------------------------------------------------------------
// Compound export
// ---------------------------------------------------------------------------

export const Dialog = Object.assign(DialogRoot, {
    Root: DialogRoot,
    Trigger: DialogTrigger,
    Content: DialogContent,
    Header: DialogHeader,
    Body: DialogBody,
    Footer: DialogFooter,
    Close: DialogClose,
    useDialog,
});

DialogRoot.displayName = 'Dialog';
DialogTrigger.displayName = 'Dialog.Trigger';
DialogContent.displayName = 'Dialog.Content';
DialogBody.displayName = 'Dialog.Body';
DialogClose.displayName = 'Dialog.Close';
