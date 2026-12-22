import { useState } from 'react';
import { showNotification } from '@gate/gate-ui';
import {
    useRequirementTypeSwitchMutation,
    useRequirementTypeSwitchPreview,
    type RequirementSwitchType,
} from '@/api/requirementApi';
import type { ApiRequestError } from '@/utils/request';
import { getErrorMessage } from '@/utils/errorToast';
import type { Requirement } from '@/types/requirementWorkflow';
import type { SsoUser } from '@/store/useCurrentUserStore';
import { RequirementConfirmDialogV5 } from './RequirementConfirmDialogV5';

export const REQUIREMENT_SWITCH_TYPE_LABELS: Record<RequirementSwitchType, string> = {
    PRODUCT: '常规需求',
    QUICK_OPT: '快速优化',
};

const SWITCH_ROLE_KEYS = new Set(['PM', 'PMO', 'PD']);

/** 与后端 ensureRequirementTypeSwitchPermission 对齐，仅控制入口显隐；最终以后端校验为准。 */
export function canSwitchRequirementType(requirement: Requirement, user: SsoUser | null | undefined): boolean {
    if (!user) return false;
    if (user.is_super_admin) return true;
    if (requirement.owner_user_id && requirement.owner_user_id === user.userId) return true;
    return (requirement.members ?? []).some((group) => group.memberType !== 'WATCHER'
        && SWITCH_ROLE_KEYS.has(String(group.roleKey).toUpperCase())
        && group.users.some((member) => member.userId === user.userId));
}

function newIdempotencyKey(requirementId: string) {
    const random = typeof crypto !== 'undefined' && 'randomUUID' in crypto ? crypto.randomUUID() : `${Date.now()}-${Math.random().toString(36).slice(2)}`;
    return `type-switch:${requirementId}:${random}`;
}

export function RequirementTypeSwitchDialog({
    requirementId,
    targetType,
    open,
    onOpenChange,
    zIndex,
}: {
    requirementId: string;
    targetType: RequirementSwitchType | null;
    open: boolean;
    onOpenChange: (open: boolean) => void;
    zIndex?: number;
}) {
    // 不传 targetType：可选项只有「另一个类型」，后端默认取相反类型，与字段下拉一致并复用缓存。
    const previewQuery = useRequirementTypeSwitchPreview(requirementId, open);
    const mutation = useRequirementTypeSwitchMutation(requirementId);
    const [awaitingPreview, setAwaitingPreview] = useState(false);
    const target = targetType;
    const targetLabel = target ? REQUIREMENT_SWITCH_TYPE_LABELS[target] : '';
    const currentType = previewQuery.data?.currentType;
    const currentLabel = currentType ? REQUIREMENT_SWITCH_TYPE_LABELS[currentType] : '';

    const confirm = async () => {
        if (!target || mutation.isPending || awaitingPreview) return;
        setAwaitingPreview(true);
        try {
            let preview = previewQuery.data;
            if (previewQuery.isFetching || !preview || preview.noop || preview.targetType !== target) {
                const result = await previewQuery.refetch({ cancelRefetch: false });
                if (result.isError) throw result.error ?? new Error('暂时无法确认切换影响，请稍后重试');
                preview = result.data;
            }
            if (!preview || preview.noop || preview.targetType !== target) return;
            await mutation.mutateAsync({
                targetType: target,
                sourceVersion: preview.sourceVersion,
                planVersion: preview.planVersion,
                idempotencyKey: newIdempotencyKey(requirementId),
            });
            showNotification({ type: 'success', message: `已切换为${REQUIREMENT_SWITCH_TYPE_LABELS[target]}` });
            onOpenChange(false);
        } catch (error) {
            const status = (error as ApiRequestError)?.status;
            if (status === 409) {
                await previewQuery.refetch({ cancelRefetch: false });
                showNotification({ type: 'warning', message: '需求已发生变化，请重新确认切换' });
                return;
            }
            showNotification({ type: 'error', message: getErrorMessage(error, '切换需求类型失败') });
        } finally {
            setAwaitingPreview(false);
        }
    };

    return (
        <RequirementConfirmDialogV5
            open={open}
            onOpenChange={onOpenChange}
            title="切换需求类型"
            description={(
                <p className="m-0 text-[13px] leading-5 text-[var(--color-text-text-primary,var(--app-text))]">
                    切换后需求类型将由「{currentLabel || '当前类型'}」变更为「{targetLabel}」，是否确认？
                </p>
            )}
            confirmText="确认"
            loading={mutation.isPending || awaitingPreview}
            onConfirm={() => void confirm()}
            zIndex={zIndex}
        />
    );
}
