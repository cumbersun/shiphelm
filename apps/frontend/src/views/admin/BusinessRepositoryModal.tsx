import { Button, MultiSelect, Textarea, showNotification } from '@gate/gate-ui';
import { useEffect, useMemo, useState } from 'react';
import {
    type BusinessChild,
    type BusinessRepository,
    type BusinessRepositoryTag,
    type ParentBusiness,
    useAddBusinessRepositoriesMutation,
    useDeleteBusinessRepositoryMutation,
} from '@/api/parentBusinessApi';
import { useRolesQuery } from '@/api/rolesApi';
import { IconTrash } from '@/ui/icons';
import { DangerConfirmDialog, Dialog, Tag } from '@/ui';
import { buildRoleCatalogOptions } from '@/utils/roleCatalogOptions';
import { EmptyState } from '@/ui/EmptyState';

interface BusinessRepositoryModalProps {
    open: boolean;
    parent: ParentBusiness | null;
    business: ParentBusiness | BusinessChild | null;
    onClose: () => void;
}

const EXCLUDED_REPOSITORY_ROLE_KEYS = new Set(['DEV', 'APP', 'TO']);

export function BusinessRepositoryModal({ open, parent, business, onClose }: BusinessRepositoryModalProps) {
    const [repoText, setRepoText] = useState('');
    const [selectedTags, setSelectedTags] = useState<BusinessRepositoryTag[]>([]);
    const [repositories, setRepositories] = useState<BusinessRepository[]>([]);
    const [deleteTarget, setDeleteTarget] = useState<BusinessRepository | null>(null);
    const { data: roles = [], isLoading: isRolesLoading, isError: isRolesError } = useRolesQuery({ includeAll: true });
    const addMutation = useAddBusinessRepositoriesMutation();
    const deleteMutation = useDeleteBusinessRepositoryMutation();
    const canManage = business?.canManageRepositories === true;

    useEffect(() => {
        if (!open || !business) return;
        setRepoText('');
        setSelectedTags([]);
        setRepositories(business.repositories ?? []);
        setDeleteTarget(null);
    }, [business, open]);

    const repoUrls = useMemo(
        () => repoText.split(/\s+/).map((value) => value.trim()).filter(Boolean),
        [repoText],
    );
    const roleOptions = useMemo(
        () => buildRoleCatalogOptions(
            roles.filter((role) => role.category.trim().toUpperCase() === 'DEV'),
        )
            .filter((option) => !EXCLUDED_REPOSITORY_ROLE_KEYS.has(option.value))
            .map((option) => ({ ...option, label: option.value })),
        [roles],
    );
    const roleLabelByKey = useMemo(
        () => new Map(roleOptions.map((option) => [option.value, option.label])),
        [roleOptions],
    );
    const canAdd = Boolean(canManage && business && repoUrls.length > 0 && selectedTags.length > 0 && !addMutation.isPending);

    const handleAdd = async () => {
        if (!business || !canManage) return;
        if (repoUrls.length === 0) {
            showNotification({ type: 'warning', message: '请填写至少一个仓库 URL' });
            return;
        }
        if (selectedTags.length === 0) {
            showNotification({ type: 'warning', message: '请至少选择一个研发所属端' });
            return;
        }
        try {
            const result = await addMutation.mutateAsync({
                businessId: business.id,
                repoUrls,
                devTags: selectedTags,
            });
            setRepositories(result.repositories ?? []);
            setRepoText('');
            const details = [
                result.addedCount ? `新增 ${result.addedCount} 个` : '',
                result.duplicateCount ? `跳过重复 ${result.duplicateCount}` : '',
                result.invalidCount ? `${result.invalidCount} 个仓库 URL 格式无效` : '',
            ].filter(Boolean).join('，');
            showNotification({
                type: result.invalidCount ? 'warning' : 'success',
                message: details || '仓库关联已更新',
            });
        } catch (error) {
            showNotification({ type: 'error', message: error instanceof Error ? error.message : '仓库添加失败' });
        }
    };

    const handleDelete = async () => {
        if (!business || !deleteTarget || !canManage) return;
        try {
            const result = await deleteMutation.mutateAsync({ businessId: business.id, repositoryId: deleteTarget.id });
            setRepositories(result.repositories ?? []);
            setDeleteTarget(null);
            showNotification({ type: 'success', message: '仓库已移除' });
        } catch (error) {
            showNotification({ type: 'error', message: error instanceof Error ? error.message : '仓库移除失败' });
        }
    };

    return (
        <>
            <Dialog open={open} onOpenChange={(nextOpen) => { if (!nextOpen) onClose(); }}>
                <Dialog.Content
                    type="lg"
                    withCloseButton
                    closeOnClickOutside={!addMutation.isPending && !deleteMutation.isPending}
                    closeOnEscape={!addMutation.isPending && !deleteMutation.isPending}
                    styles={{
                        overlay: { background: 'var(--color-bg-mask,rgba(0,0,0,0.5))' },
                        content: {
                            width: 620,
                            maxWidth: 'calc(100vw - 40px)',
                            maxHeight: 'calc(100vh - 40px)',
                            flex: '0 0 620px',
                            display: 'flex',
                            flexDirection: 'column',
                            overflow: 'hidden',
                            borderRadius: 12,
                            background: 'var(--color-layer-1,var(--color-bg-primary,var(--app-surface)))',
                        },
                        body: { minHeight: 0, padding: 0, overflow: 'hidden' },
                        close: { width: 24, height: 24, padding: 0 },
                    }}
                    data-node-id="business-repository-dialog"
                >
                    <Dialog.Header className="flex w-full shrink-0 items-start gap-3 px-7 pb-4 pt-6">
                        <div className="min-w-0 flex-1">
                            <h2 className="m-0 truncate text-[18px] font-semibold leading-6 text-[var(--color-text-text-primary,var(--app-text))]">
                                {business?.name ?? ''}-关联仓库
                            </h2>
                            <div className="mt-1 flex flex-wrap items-center gap-x-1.5 gap-y-1 text-[12px] leading-4 text-[var(--color-text-text-tertiary,var(--app-text-secondary))]">
                                <span>{parent ? '所属一级' : '业务线层级'}</span>
                                <span className="rounded-[3px] bg-[var(--color-cmpt-input,var(--app-surface-alt))] px-1.5">{parent?.name ?? '一级业务线'}</span>
                                <span className="ml-2">研发所属端</span>
                                <span className="rounded-[3px] bg-[var(--color-cmpt-input,var(--app-surface-alt))] px-1.5">角色多选</span>
                                <span className="ml-2">当前</span>
                                <span className="rounded-[3px] bg-[var(--color-cmpt-input,var(--app-surface-alt))] px-1.5">{canManage ? '可维护' : '只读'}</span>
                            </div>
                        </div>
                    </Dialog.Header>

                    <Dialog.Body className="min-h-0 flex-1 overflow-y-auto px-7 pb-3 pt-1">
                        <section className="rounded-[10px] border border-solid border-[var(--color-line-border-subtle,var(--app-border))] p-4">
                            <div className="grid grid-cols-[100px_minmax(0,1fr)] items-start gap-x-2 gap-y-3">
                                <label htmlFor="business-repository-urls" className="pt-2 text-[12px] leading-[18px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                                    <span className="mr-1 text-[var(--function-error,var(--app-danger))]">*</span>添加仓库 URL
                                </label>
                                <Textarea
                                    id="business-repository-urls"
                                    value={repoText}
                                    onChange={(event) => setRepoText(event.currentTarget.value)}
                                    disabled={!canManage}
                                    resize="none"
                                    placeholder="可批量添加，使用空格或换行分隔"
                                    className="w-full"
                                    classNames={{
                                        container: '!w-full',
                                        wrapper: '!w-full',
                                        input: '!h-24 !min-h-24 !w-full !rounded-[8px] !border-0 !bg-[var(--color-cmpt-input,var(--app-surface-alt))] !px-3 !py-2.5 !text-[13px] !leading-[20px]',
                                    }}
                                />
                                <div className="pt-1.5 text-[12px] leading-[18px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                                    <span className="mr-1 text-[var(--function-error,var(--app-danger))]">*</span>研发所属端
                                </div>
                                <MultiSelect
                                    data={roleOptions}
                                    value={selectedTags}
                                    onChange={(values) => setSelectedTags(values)}
                                    disabled={!canManage || isRolesLoading || isRolesError}
                                    placeholder={isRolesLoading ? '角色加载中...' : isRolesError ? '角色加载失败' : '选择一个或多个角色'}
                                    nothingFound={isRolesError ? '角色加载失败' : '暂无可用角色'}
                                    inlineSearchable
                                    enablePill
                                    isShowClearButton
                                    maxDropdownHeight={240}
                                    popoverWidth="target"
                                    className="w-full min-w-0"
                                />
                            </div>
                            <div className="mt-3.5 flex items-center justify-between gap-3 border-0 border-t border-solid border-[var(--color-line-border-subtle,var(--app-border))] pt-3.5">
                                <span className="min-w-0 text-[11px] leading-4 text-[var(--color-text-text-tertiary,var(--app-text-secondary))]">
                                    {canManage ? '可填 1 个或多个，共用仓可多选研发所属端' : '仅业务线 Owner、空间管理员或系统管理员可添加'}
                                </span>
                                <div className="flex shrink-0 items-center gap-1.5">
                                    <Button type="primary" size="sm" className="!h-8 !min-w-[56px] !rounded-full !text-[12px]" disabled={!canAdd} loading={addMutation.isPending} onClick={handleAdd}>添加</Button>
                                </div>
                            </div>
                        </section>

                        <div className="mb-2.5 mt-5 flex items-center gap-1.5 text-[15px] font-semibold leading-5 text-[var(--color-text-text-primary,var(--app-text))]">
                            <span>已关联</span>
                            <span className="rounded-[3px] bg-[var(--color-cmpt-input,var(--app-surface-alt))] px-1.5 text-[11px] font-normal leading-4 text-[var(--color-text-text-tertiary,var(--app-text-secondary))]">{repositories.length}个</span>
                        </div>
                        <div className="max-h-[208px] space-y-1.5 overflow-y-auto">
                            {repositories.length === 0 ? (
                                <div className="flex h-24 items-center justify-center rounded-[8px] bg-[var(--color-cmpt-input,var(--app-surface-alt))]">
                                    <EmptyState label="尚未关联仓库，粘贴 URL 并选择研发所属端后添加" />
                                </div>
                            ) : repositories.map((repository) => (
                                <div key={repository.id} className="flex min-h-16 items-center gap-2.5 rounded-[8px] bg-[var(--color-cmpt-input,var(--app-surface-alt))] px-3.5 py-2.5">
                                    <div className="min-w-0 flex-1">
                                        <div className="truncate text-[13px] font-semibold leading-[18px] text-[var(--color-text-text-primary,var(--app-text))]">{repository.repoName}</div>
                                        <div className="mt-0.5 truncate text-[11px] leading-4 text-[var(--color-text-text-tertiary,var(--app-text-secondary))]" title={repository.repoUrl}>{repository.repoUrl}</div>
                                    </div>
                                    <div className="flex shrink-0 flex-wrap gap-1">
                                        {repository.devTags.map((tag) => (
                                            <Tag key={tag} variant="category" tone="pink" className="!h-5 !px-1.5 !text-[11px]">{roleLabelByKey.get(tag) ?? tag}</Tag>
                                        ))}
                                    </div>
                                    {canManage ? (
                                        <div className="flex shrink-0 items-center gap-1">
                                            <Button type="text" size="xs" className="!h-7 !w-7 !p-0 text-[var(--color-text-text-tertiary,var(--app-text-secondary))]" onClick={() => setDeleteTarget(repository)} aria-label={`移除 ${repository.repoName}`}>
                                                <IconTrash size={16} stroke={1.5} aria-hidden />
                                            </Button>
                                        </div>
                                    ) : null}
                                </div>
                            ))}
                        </div>

                        <p className="mb-0 mt-2.5 text-[11px] leading-4 text-[var(--color-text-text-tertiary,var(--app-text-secondary))]">
                            权限说明：业务线 Owner、空间管理员、系统管理员可维护关联仓库，其他成员仅可查看。
                        </p>
                    </Dialog.Body>

                    <Dialog.Footer className="flex w-full shrink-0 justify-end gap-2.5 border-0 border-t border-solid border-[var(--color-line-border-subtle,var(--app-border))] px-7 py-4">
                        <Dialog.Close>
                            <Button type="secondary" size="md" className="!h-10 !min-w-[72px] !rounded-full !text-[13px]">取消</Button>
                        </Dialog.Close>
                        <Dialog.Close>
                            <Button type="primary" size="md" className="!h-10 !min-w-[72px] !rounded-full !text-[13px]">完成</Button>
                        </Dialog.Close>
                    </Dialog.Footer>
                </Dialog.Content>
            </Dialog>

            <DangerConfirmDialog
                open={Boolean(deleteTarget)}
                onOpenChange={(nextOpen) => { if (!nextOpen) setDeleteTarget(null); }}
                title="移除关联仓库"
                description={deleteTarget ? `确认移除 ${deleteTarget.repoName}？` : ''}
                confirmText="移除"
                cancelText="取消"
                loading={deleteMutation.isPending}
                onConfirm={handleDelete}
            />
        </>
    );
}
