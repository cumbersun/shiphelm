import { useMemo } from 'react';
import { useTranslation } from 'react-i18next';
import { Button, showNotification } from '@gate/gate-ui';
import { DataTable, RightDrawer, type DataTableColumnDef } from '@/ui';
import { EmptyState } from '@/ui/EmptyState';
import { getApiErrorCode } from '@/utils/request';
import { getCaseApiErrorData, useCaseRecycleQuery, useRestoreCaseSetMutation, type CaseRecycleItem } from '@/api/testCase';
import { getCaseErrorMessage } from './enums';
import { formatCaseDateTime } from './format';

interface CaseRecycleDrawerProps {
    open: boolean;
    onOpenChange: (open: boolean) => void;
    spaceId: string;
}

/**
 * 回收站抽屉：list type=set，行操作「恢复」调 /restore；deleted_by 由后端直接给姓名。
 * 同名冲突：后端 restore 不支持改名恢复，按真实能力提示先处理现有同名集合（带建议名）。
 */
export function CaseRecycleDrawer({ open, onOpenChange, spaceId }: CaseRecycleDrawerProps) {
    const { t } = useTranslation();
    const recycleQuery = useCaseRecycleQuery('set', spaceId, open);
    const restoreMutation = useRestoreCaseSetMutation();

    const handleRestore = async (item: CaseRecycleItem) => {
        try {
            await restoreMutation.mutateAsync(item.id);
            showNotification({ type: 'success', message: t('caseManagement.recycle.restoreSuccess') });
        } catch (error) {
            if (getApiErrorCode(error) === 'CASE_NAME_DUPLICATE') {
                const suggested = getCaseApiErrorData(error).suggested_name;
                showNotification({
                    type: 'warning',
                    message: suggested
                        ? t('caseManagement.recycle.restoreNameConflict', { name: suggested })
                        : t('caseManagement.recycle.restoreNameConflictNoSuggest'),
                });
                return;
            }
            showNotification({ type: 'error', message: getCaseErrorMessage(error) });
        }
    };

    const columns = useMemo<DataTableColumnDef<CaseRecycleItem>[]>(() => [
        {
            id: 'name',
            header: t('caseManagement.recycle.colName'),
            cell: ({ row }) => (
                <span className="truncate text-[13px] text-[var(--color-text-text-primary,var(--app-text))]" title={row.original.name}>
                    {row.original.name}
                </span>
            ),
            meta: { minWidth: 180, ellipsis: true },
        },
        {
            id: 'deletedAt',
            header: t('caseManagement.recycle.colDeletedAt'),
            cell: ({ row }) => (
                <span className="text-[13px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                    {formatCaseDateTime(row.original.deleted_at)}
                </span>
            ),
            meta: { width: 160 },
        },
        {
            id: 'deletedBy',
            header: t('caseManagement.recycle.colDeletedBy'),
            cell: ({ row }) => (
                <span className="truncate text-[13px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                    {row.original.deleted_by || t('caseManagement.common.none')}
                </span>
            ),
            meta: { width: 140, ellipsis: true },
        },
        {
            id: 'actions',
            header: t('caseManagement.list.colActions'),
            cell: ({ row }) => (
                <Button
                    type="secondary"
                    size="xs"
                    h={28}
                    px={12}
                    radius={99}
                    loading={restoreMutation.isPending && restoreMutation.variables === row.original.id}
                    onClick={() => void handleRestore(row.original)}
                >
                    {t('caseManagement.recycle.restore')}
                </Button>
            ),
            meta: { width: 100, align: 'right', headerAlign: 'right', stopRowClick: true },
        },
        // eslint-disable-next-line react-hooks/exhaustive-deps
    ], [restoreMutation.isPending, restoreMutation.variables, t]);

    return (
        <RightDrawer open={open} onOpenChange={onOpenChange} width="min(640px, calc(100vw - 48px))">
            <div className="flex h-full min-h-0 flex-col bg-[var(--color-bg-primary,var(--app-surface))]">
                <div className="flex shrink-0 items-center justify-between border-0 border-b border-solid border-[var(--color-line-divider-strong,var(--app-border))] px-5 py-4">
                    <span className="text-[16px] font-semibold text-[var(--color-text-text-primary,var(--app-text))]">
                        {t('caseManagement.recycle.title')}
                    </span>
                    <button
                        type="button"
                        aria-label={t('caseManagement.common.close')}
                        className="flex size-[28px] cursor-pointer items-center justify-center rounded-full border-0 bg-transparent p-0 text-[var(--color-text-text-secondary,var(--app-text-muted))] hover:bg-[var(--color-bg-secondary,rgba(0,0,0,0.05))]"
                        onClick={() => onOpenChange(false)}
                    >
                        <svg viewBox="0 0 16 16" width="14" height="14" fill="none" aria-hidden="true">
                            <path d="M3 3l10 10M13 3L3 13" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" />
                        </svg>
                    </button>
                </div>
                <div className="min-h-0 flex-1 overflow-y-auto px-5 py-4">
                    {recycleQuery.isError ? (
                        <EmptyState label={getCaseErrorMessage(recycleQuery.error)} />
                    ) : (
                        <DataTable
                            data={recycleQuery.data ?? []}
                            columns={columns}
                            getRowId={(item) => item.id}
                            loading={recycleQuery.isFetching}
                            loadingVariant="skeleton"
                            empty={<EmptyState label={t('caseManagement.recycle.empty')} />}
                            bordered={false}
                        />
                    )}
                </div>
            </div>
        </RightDrawer>
    );
}
