import { useRef, useState } from 'react';
import { flushSync } from 'react-dom';
import { showNotification } from '@gate/gate-ui';
import { useDeleteRequirementMutation } from '@/api/requirementApi';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import type { Requirement } from '@/types/requirementWorkflow';
import { showErrorToast } from '@/utils/errorToast';
import { RequirementConfirmDialogV5 } from './RequirementConfirmDialogV5';
import { RequirementDeleteIcon } from './RequirementDeleteIcon';

export function useRequirementDeleteAction(requirement: Requirement | undefined, onDeleted: () => void, zIndex: number) {
    const user = useCurrentUserStore((state) => state.user);
    // Only the loaded requirement's space is authoritative, never the URL/current sidebar space.
    const canDelete = Boolean(requirement && (user?.is_super_admin === true
        || (requirement.spaceId && user?.admin_space_ids?.includes(requirement.spaceId))));
    const [confirmingId, setConfirmingId] = useState<string | null>(null);
    const submitting = useRef(false);
    const mutation = useDeleteRequirementMutation(() => {
        // Commit the drawer close before cache removal can remount a detail query.
        flushSync(() => {
            setConfirmingId(null);
            onDeleted();
        });
        showNotification({ type: 'success', message: '删除成功' });
    });
    const confirm = async () => {
        if (!canDelete || !requirement || confirmingId !== requirement.id || submitting.current) return;
        submitting.current = true;
        try {
            await mutation.mutateAsync(requirement.id);
        } catch (error) {
            showErrorToast(error, '删除需求失败，请重试');
        } finally {
            submitting.current = false;
        }
    };
    return {
        menuItem: canDelete ? {
            key: 'delete',
            label: '删除需求',
            icon: <RequirementDeleteIcon size={16} className="text-[var(--color-text-text-error,#f7594b)]" />,
            onClick: () => setConfirmingId(requirement!.id),
        } : null,
        dialog: <RequirementConfirmDialogV5
            open={canDelete && confirmingId === requirement?.id}
            onOpenChange={(open) => { if (!open && !submitting.current) setConfirmingId(null); }}
            title="确定删除需求"
            description={`确定删除「${requirement?.requirementNo ?? ''} ${requirement?.title ?? ''}」？删除后，该需求将从列表中移除，关联任务不可继续操作。历史数据保留，当前不支持自行恢复。`}
            confirmText="删除"
            loading={mutation.isPending}
            onConfirm={() => void confirm()}
            zIndex={zIndex}
        />,
    };
}
