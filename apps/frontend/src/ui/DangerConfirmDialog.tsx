import { DeleteConfirm } from './DeleteConfirm';

export interface DangerConfirmDialogProps {
    compact?: boolean;
    open: boolean;
    onOpenChange: (open: boolean) => void;
    title: string;
    description: string;
    confirmText?: string;
    cancelText?: string;
    loading?: boolean;
    onConfirm: () => void;
    dataNodeId?: string;
    zIndex?: number;
}

export function DangerConfirmDialog({
    compact,
    open,
    onOpenChange,
    title,
    description,
    confirmText,
    cancelText,
    loading,
    onConfirm,
    dataNodeId,
    zIndex,
}: DangerConfirmDialogProps) {
    return (
        <DeleteConfirm open={open} onOpenChange={onOpenChange}>
            <DeleteConfirm.Content
                compact={compact}
                title={title}
                description={description}
                confirmText={confirmText}
                cancelText={cancelText}
                loading={loading}
                onConfirm={onConfirm}
                dataNodeId={dataNodeId}
                zIndex={zIndex}
            />
        </DeleteConfirm>
    );
}
