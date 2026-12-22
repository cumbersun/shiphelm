import { Button, Modal } from '@gate/gate-ui';
import type { CSSProperties, ReactNode } from 'react';

interface RequirementConfirmDialogV5Props {
    open: boolean;
    onOpenChange: (open: boolean) => void;
    title: string;
    description?: ReactNode;
    confirmText: string;
    cancelText?: string;
    loading?: boolean;
    confirmDisabled?: boolean;
    onConfirm: () => void;
    zIndex?: number;
    width?: number;
}

export function RequirementConfirmDialogV5({
    open,
    onOpenChange,
    title,
    description,
    confirmText,
    cancelText = '取消',
    loading = false,
    confirmDisabled = false,
    onConfirm,
    zIndex,
    width = 384,
}: RequirementConfirmDialogV5Props) {
    const handleClose = () => {
        if (loading) return;
        onOpenChange(false);
    };

    return (
        <Modal
            data-command-palette-blocking={open ? 'true' : undefined}
            opened={open}
            onClose={handleClose}
            title={title}
            type="lg"
            withCloseButton
            zIndex={zIndex}
            closeOnClickOutside={!loading}
            closeOnEscape={!loading}
            style={{ '--gui-modal-size': `${width}px` } as CSSProperties}
            classNames={{ close: '[&_span]:hidden' }}
            styles={{
                overlay: { background: 'var(--color-bg-mask,rgba(0,0,0,0.5))' },
                content: {
                    flex: `0 0 ${width}px`,
                    width,
                    maxWidth: 'calc(100vw - 32px)',
                    borderRadius: 12,
                    background: 'var(--color-layer-1,var(--app-surface))',
                    padding: 0,
                },
                header: {
                    minHeight: 0,
                    padding: '24px 24px 0',
                    background: 'var(--color-layer-1,var(--app-surface))',
                    borderTopLeftRadius: 12,
                    borderTopRightRadius: 12,
                },
                title: {
                    margin: 0,
                    fontSize: 20,
                    lineHeight: '26px',
                    fontWeight: 600,
                    color: 'var(--color-text-text-primary,var(--app-text))',
                },
                close: {
                    width: 24,
                    height: 24,
                    color: 'var(--color-icon-icon-secondary,var(--color-text-text-secondary,#85888e))',
                },
                body: { padding: 0 },
            }}
        >
            {description ? (
                <div className="px-6 pb-8 pt-6">
                    {typeof description === 'string' ? (
                        <p className="m-0 max-w-full break-words text-[16px] font-normal leading-6 text-[var(--color-text-text-primary,var(--app-text))]">
                            {description}
                        </p>
                    ) : (
                        description
                    )}
                </div>
            ) : null}
            <Modal.Footer className="flex w-full shrink-0 items-start justify-center gap-4 rounded-b-xl bg-[var(--color-layer-1,var(--app-surface))] px-6 pb-6 pt-0">
                <Button type="secondary" size="md" h={40} radius={99} fullWidth className="!min-w-0 !flex-1 !basis-0 !px-5 !text-[14px] !font-medium !leading-[1.3]" disabled={loading} onClick={handleClose}>
                    {cancelText}
                </Button>
                <Button
                    type="primary"
                    size="md"
                    h={40}
                    radius={99}
                    fullWidth
                    className="!min-w-0 !flex-1 !basis-0 !bg-[#34363A] !px-5 !text-[14px] !font-medium !leading-[1.3] !text-white hover:!bg-[#34363A] [body.classic-dark_&]:!bg-[#F7594B] [body.classic-dark_&]:hover:!bg-[#F7594B]"
                    loading={loading}
                    disabled={confirmDisabled || loading}
                    onClick={onConfirm}
                >
                    {confirmText}
                </Button>
            </Modal.Footer>
        </Modal>
    );
}
