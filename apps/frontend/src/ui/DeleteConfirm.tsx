import {
    createOverlayContext,
    renderOverlayClose,
    renderOverlayTrigger,
    useOverlayOpenState,
    type OverlayCloseProps,
    type OverlayOpenState,
    type OverlayRootProps,
    type OverlayTriggerProps,
} from './overlayShared';
import { COMPACT_DIALOG_CLASS_NAMES, COMPACT_DIALOG_FOOTER_CLASS_NAME } from './compactDialogStyles';
import { Button, Modal } from '@gate/gate-ui';
import type { CSSProperties, ReactElement, ReactNode } from 'react';

const { Ctx, useOverlayContext } = createOverlayContext('DeleteConfirm');

export type DeleteConfirmContextValue = OverlayOpenState;

export function useDeleteConfirm(): DeleteConfirmContextValue {
    return useOverlayContext('useDeleteConfirm');
}
// ---------------------------------------------------------------------------
// Root
// ---------------------------------------------------------------------------

export type DeleteConfirmProps = OverlayRootProps;

function DeleteConfirmRoot({ children, open, defaultOpen, onOpenChange, disabled }: DeleteConfirmProps) {
    const value = useOverlayOpenState({ open, defaultOpen, onOpenChange, disabled });
    return <Ctx.Provider value={value}>{children}</Ctx.Provider>;
}

// ---------------------------------------------------------------------------
// Trigger / Close
// ---------------------------------------------------------------------------

export type DeleteConfirmTriggerProps = OverlayTriggerProps;
export type DeleteConfirmCloseProps = OverlayCloseProps;

function DeleteConfirmTrigger(props: DeleteConfirmTriggerProps): ReactElement {
    const state = useOverlayContext('DeleteConfirm.Trigger');
    return renderOverlayTrigger('DeleteConfirm.Trigger', props, state);
}

function DeleteConfirmClose(props: DeleteConfirmCloseProps): ReactElement {
    const state = useOverlayContext('DeleteConfirm.Close');
    return renderOverlayClose('DeleteConfirm.Close', props, state);
}

// ---------------------------------------------------------------------------
// Content
// ---------------------------------------------------------------------------

export interface DeleteConfirmContentProps {
    compact?: boolean;
    title: string;
    description?: ReactNode;
    confirmText?: string;
    cancelText?: string;
    focusCancel?: boolean;
    loading?: boolean;
    onConfirm?: () => void;
    onClose?: () => void;
    children?: ReactNode;
    dataNodeId?: string;
    zIndex?: number;
}

function DeleteConfirmContent({
    compact = false,
    title,
    description,
    confirmText = '删除',
    cancelText = '取消',
    focusCancel,
    loading = false,
    onConfirm,
    onClose: onCloseProp,
    children,
    dataNodeId,
    zIndex,
}: DeleteConfirmContentProps) {
    const { open, onClose } = useOverlayContext('DeleteConfirm.Content');

    const handleClose = () => {
        if (loading) return;
        onClose();
        onCloseProp?.();
    };

    return (
        <Modal
            data-command-palette-blocking={open ? 'true' : undefined}
            opened={open}
            onClose={handleClose}
            title={title}
            type="xs"
            withCloseButton
            zIndex={zIndex}
            closeOnClickOutside={!loading}
            closeOnEscape={!loading}
            style={{ '--gui-modal-size': '301px' } as CSSProperties}
            classNames={compact ? { ...COMPACT_DIALOG_CLASS_NAMES, content: `${COMPACT_DIALOG_CLASS_NAMES.content} !w-[480px]`, header: `${COMPACT_DIALOG_CLASS_NAMES.header} !relative`, close: `${COMPACT_DIALOG_CLASS_NAMES.close} [&_span]:hidden` } : { close: '[&_span]:hidden' }}
            styles={compact ? {} : {
                overlay: { background: 'var(--color-bg-mask,rgba(0,0,0,0.5))' },
                content: {
                    flex: '0 1 301px',
                    width: 301,
                    maxWidth: 'calc(100vw - 32px)',
                    borderRadius: 8,
                    background: 'var(--color-layer-1,var(--app-surface))',
                    padding: '20px 16px 0',
                },
                header: {
                    position: 'relative',
                    minHeight: 0,
                    padding: 0,
                    background: 'var(--color-layer-1,var(--app-surface))',
                    borderTopLeftRadius: 8,
                    borderTopRightRadius: 8,
                },
                title: {
                    margin: 0,
                    padding: 0,
                    paddingInlineEnd: 20,
                    fontSize: 16,
                    lineHeight: 1.3,
                    fontWeight: 600,
                    color: 'var(--color-text-text-primary,var(--app-text))',
                },
                close: {
                    width: 16,
                    height: 16,
                    padding: 0,
                    color: 'var(--color-icon-icon-primary,var(--color-text-text-primary,var(--app-text)))',
                },
                body: { padding: 0 },
            }}
            data-node-id={dataNodeId}
        >
            {description != null || children != null ? (
                <div className={`flex w-full flex-col gap-2 ${compact ? '' : 'pb-2 pt-2'}`}>
                    {typeof description === 'string' ? (
                        <p className={`m-0 w-full ${compact ? 'text-[13px]' : 'text-[14px]'} font-normal leading-[1.5] text-[var(--color-text-text-primary,var(--app-text))]`}>
                            {description}
                        </p>
                    ) : (
                        description
                    )}
                    {children}
                </div>
            ) : null}
            <Modal.Footer className={compact ? COMPACT_DIALOG_FOOTER_CLASS_NAME : "-mx-4 flex w-[calc(100%+32px)] shrink-0 items-start gap-3 rounded-b-lg bg-[var(--color-layer-1,var(--app-surface))] p-4"}>
                <Button data-autofocus={focusCancel || undefined} type="secondary" size="md" h={compact ? 32 : 40} radius={99} fullWidth={!compact} disabled={loading} onClick={handleClose}>
                    {cancelText}
                </Button>
                <Button type="red" size="md" h={compact ? 32 : 40} radius={99} fullWidth={!compact} loading={loading} onClick={onConfirm}>
                    {confirmText}
                </Button>
            </Modal.Footer>
        </Modal>
    );
}

// ---------------------------------------------------------------------------
// Compound Assembly
// ---------------------------------------------------------------------------

export const DeleteConfirm = Object.assign(DeleteConfirmRoot, {
    Root: DeleteConfirmRoot,
    Trigger: DeleteConfirmTrigger,
    Content: DeleteConfirmContent,
    Close: DeleteConfirmClose,
});
