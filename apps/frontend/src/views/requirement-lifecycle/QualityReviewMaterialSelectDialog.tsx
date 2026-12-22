import { Button, Modal } from '@gate/gate-ui';
import { useEffect, useState, type CSSProperties } from 'react';
import { APP_OVERLAY_Z_INDEX } from '@/ui/overlayZIndex';
import {
    resolveQualityReviewMaterialSelection,
    type QualityReviewMaterialCandidate,
} from './qualityReviewMaterialSelect';

interface QualityReviewMaterialSelectDialogProps {
    open: boolean;
    candidates: QualityReviewMaterialCandidate[];
    loading?: boolean;
    zIndex?: number;
    onOpenChange: (open: boolean) => void;
    onConfirm: (artifactId: string) => void;
}

export function QualityReviewMaterialSelectDialog({
    open,
    candidates,
    loading = false,
    zIndex = APP_OVERLAY_Z_INDEX.requirementDetailModal,
    onOpenChange,
    onConfirm,
}: QualityReviewMaterialSelectDialogProps) {
    const [selectedId, setSelectedId] = useState('');

    useEffect(() => {
        if (!open) {
            setSelectedId('');
            return;
        }
        // Preserve user choice across parent re-renders (candidates is often a new array ref).
        setSelectedId((current) => resolveQualityReviewMaterialSelection(current, candidates));
    }, [open, candidates]);

    const handleClose = () => {
        if (loading) return;
        onOpenChange(false);
    };

    return (
        <Modal
            data-command-palette-blocking={open ? 'true' : undefined}
            opened={open}
            onClose={handleClose}
            title="选择要审查的物料"
            type="lg"
            withCloseButton
            zIndex={zIndex}
            closeOnClickOutside={!loading}
            closeOnEscape={!loading}
            style={{ '--gui-modal-size': '480px' } as CSSProperties}
            classNames={{ close: '[&_span]:hidden' }}
            styles={{
                overlay: { background: 'var(--color-bg-mask,rgba(0,0,0,0.5))' },
                content: {
                    flex: '0 0 480px',
                    width: 480,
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
            <div className="px-6 pb-2 pt-4">
                <p className="m-0 text-[14px] leading-5 text-[var(--color-text-text-secondary,#85888e)]">
                    请选择文档区中的一份MD格式或Lark链接产物作为质量审查输入进行质量审查。
                </p>
                <div className="mt-4 flex max-h-[360px] flex-col gap-2 overflow-y-auto">
                    {candidates.map((candidate) => {
                        const selected = candidate.artifactId === selectedId;
                        return (
                            <button
                                key={candidate.artifactId}
                                type="button"
                                disabled={loading}
                                onClick={() => setSelectedId(candidate.artifactId)}
                                className={[
                                    'flex w-full items-start gap-3 rounded-[8px] border border-solid px-3 py-3 text-left transition-colors',
                                    selected
                                        ? 'border-[var(--color-border-border-brand,#0068ff)] bg-[var(--color-cmpt-button-soft-blue,#edf4ff)]'
                                        : 'border-[var(--color-border-border-subtle,#e5e6eb)] bg-[var(--color-layer-1,var(--app-surface))]',
                                ].join(' ')}
                            >
                                <span
                                    className={[
                                        'mt-0.5 inline-flex h-4 w-4 shrink-0 items-center justify-center rounded-full border border-solid',
                                        selected
                                            ? 'border-[var(--color-border-border-brand,#0068ff)]'
                                            : 'border-[var(--color-border-border-strong,#c9cdd4)]',
                                    ].join(' ')}
                                    aria-hidden
                                >
                                    {selected ? (
                                        <span className="h-2 w-2 rounded-full bg-[var(--color-text-text-brand,#0068ff)]" />
                                    ) : null}
                                </span>
                                <span className="min-w-0 flex-1">
                                    <span className="block truncate text-[14px] font-medium leading-5 text-[var(--color-text-text-primary,var(--app-text))]">
                                        {candidate.title}
                                    </span>
                                    <span className="mt-1 block text-[12px] leading-4 text-[var(--color-text-text-tertiary,#a0a3a8)]">
                                        {candidate.kind} · {candidate.category}
                                    </span>
                                </span>
                            </button>
                        );
                    })}
                </div>
            </div>
            <div className="flex items-center justify-end gap-3 px-6 pb-6 pt-4">
                <Button type="secondary" disabled={loading} onClick={handleClose}>
                    取消
                </Button>
                <Button
                    type="primary"
                    loading={loading}
                    disabled={!selectedId}
                    onClick={() => {
                        if (!selectedId) return;
                        onConfirm(selectedId);
                    }}
                >
                    确认并提交审查
                </Button>
            </div>
        </Modal>
    );
}
