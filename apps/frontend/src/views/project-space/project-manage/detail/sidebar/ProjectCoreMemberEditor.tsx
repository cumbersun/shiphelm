import { PropertyMembersPreview } from '@/ui/PropertyMembersPreview';
import { PropertySelectionFeedback } from '@/ui/PropertySelectionFooter';
import { useEffect } from 'react';
import { PropertyEmptyValue } from '@/ui/PropertyEmptyValue';
/**
 * @file src/views/project-space/project-manage/detail/sidebar/ProjectCoreMemberEditor.tsx
 * @module project-space/project-manage/detail
 * @description 项目详情侧栏核心成员原地编辑。
 * @owner miquel-fe
 */
import { useMemo, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import { Avatar as GateAvatar, showNotification } from '@gate/gate-ui';
import {
    usePatchProjectMemberMutation,
    useProjectMembersQuery,
    type ProjectDetailMemberRole,
} from '@/api/requirementApi';
import { SidebarUserMultiSelect, SidebarUserOptionCheck, SidebarUserOptionRow, SidebarUserSelect } from '@/ui';
import { pickAddedUserIds, useUserPickerOrder } from '@/ui/useUserPickerOrder';
import { buildProjectCoreMemberRows, hasProjectOwnerPmoMember, toSingleProjectPmoUserIds } from '../../projectRoleCatalog';
import { haveSameProjectMemberIds, normalizeProjectMemberGroups } from '../ProjectDetailDrawerModel';
import { useProjectUserOptions } from '../hooks/useProjectUserOptions';
import {
    PROJECT_SIDEBAR_FIELD_LABEL_CLASS,
    PROJECT_SIDEBAR_FIELD_ROW_CLASS,
} from './projectSidebarLayout';

export function ProjectCoreMemberEditor({
    projectId,
    detailMembers,
    readOnly = false,
    onSave,
    variant = 'sidebar',
    renderParticipantsPicker,
}: {
    projectId: string;
    detailMembers?: ProjectDetailMemberRole[];
    readOnly?: boolean;
    /** 下拉关闭时发起的保存交给外层，协作群建群前要等它 */
    onSave?: (saving: Promise<boolean>) => void;
    variant?: 'sidebar' | 'participants';
    renderParticipantsPicker?: (props: { roleKey: string; selectedIds: string[]; options: { value: string; label: string; avatarUrl?: string }[]; readOnly: boolean; onChange: (ids: string[]) => void }) => ReactNode;
}) {
    const [editingRoleKey, setEditingRoleKey] = useState<string>();
    const [failedSave, setFailedSave] = useState<{ roleKey: string; ids: string[] }>();
    const triggerRefs = useRef(new Map<string, HTMLButtonElement>());
    const previousRole = useRef<string>();
    const [restoredRole, setRestoredRole] = useState<string>();
    const pendingSave = useRef(false);
    useEffect(() => { if (readOnly) setEditingRoleKey(undefined); }, [readOnly]);
    useEffect(() => {
        const closedRole = previousRole.current;
        previousRole.current = editingRoleKey;
        if (editingRoleKey || !closedRole) return;
        // Returning focus must not open an overlapping preview over the next property.
        setRestoredRole(closedRole);
        const frame = requestAnimationFrame(() => {
            if (document.activeElement === document.body) triggerRefs.current.get(closedRole)?.focus();
        });
        return () => cancelAnimationFrame(frame);
    }, [editingRoleKey]);
    const [draftUserIds, setDraftUserIds] = useState<string[]>([]);
    const draftUserIdsRef = useRef<string[]>([]);
    const updateDraftUserIds = (next: string[]) => {
        draftUserIdsRef.current = next;
        setDraftUserIds(next);
    };
    const { data } = useProjectMembersQuery(projectId);
    const patchMember = usePatchProjectMemberMutation(projectId);
    const groups = useMemo(
        () => normalizeProjectMemberGroups(data?.members ?? detailMembers ?? []),
        [data?.members, detailMembers],
    );
    const users = useProjectUserOptions(Boolean(editingRoleKey));
    const { orderOptions, rememberPicks } = useUserPickerOrder();
    const ownersByRole = useMemo(
        () => groups.OWNER.reduce((byRole, member) => {
            byRole.set(member.roleKey, [...(byRole.get(member.roleKey) ?? []), member]);
            return byRole;
        }, new Map<string, typeof groups.OWNER>()),
        [groups.OWNER],
    );
    useEffect(() => {
        if (!failedSave || !data) return;
        const actualIds = (ownersByRole.get(failedSave.roleKey) ?? []).map((member) => member.user.userId);
        if (haveSameProjectMemberIds(actualIds, failedSave.ids)) setFailedSave(undefined);
    }, [data, failedSave, ownersByRole]);
    const userOptions = useMemo(() => {
        const options = new Map(users.options.map((option) => [String(option.value), {
            value: String(option.value),
            label: String(option.label),
            avatarUrl: option.avatarUrl || undefined,
        }]));
        groups.OWNER.forEach((member) => {
            const userId = member.user.userId;
            options.set(userId, {
                value: userId,
                label: member.user.username || member.user.userKey || userId,
                avatarUrl: member.user.avatarUrl || undefined,
            });
        });
        return orderOptions([...options.values()], { searching: users.hasKeyword });
    }, [groups.OWNER, orderOptions, users.hasKeyword, users.options]);

    const saveOwners = (roleKey: string, userIds: string[]) => {
        if (readOnly || pendingSave.current) return Promise.resolve(false);
        pendingSave.current = true;
        setEditingRoleKey(undefined);
        setFailedSave(undefined);
        const saving = (async () => {
            try {
                await patchMember.mutateAsync({ roleKey, memberType: 'OWNER', users: userIds, action: 'replace' });
                showNotification({ type: 'success', message: '核心成员已更新' });
                users.clearKeyword();
                return true;
            } catch {
                setFailedSave({ roleKey, ids: [...userIds] });
                return false;
            } finally { pendingSave.current = false; }
        })();
        onSave?.(saving);
        return saving;
    };

    return buildProjectCoreMemberRows().map((row) => {
        const members = ownersByRole.get(row.roleKey) ?? [];
        const isSinglePmo = row.roleKey === 'PMO';
        const memberIds = members.map((member) => member.user.userId);
        const selectedIds = isSinglePmo ? toSingleProjectPmoUserIds(memberIds) : memberIds;
        const visibleMembers = selectedIds.flatMap((userId) => {
            const member = members.find((item) => item.user.userId === userId);
            return member ? [member] : [];
        });
        const avatars = visibleMembers.length && variant === 'participants' ? (
            <span className="flex min-w-0 flex-wrap items-center gap-1">
                {visibleMembers.map((member) => <span key={member.user.userId} className="inline-flex max-w-[208px] items-center gap-1 rounded-full bg-[var(--color-cmpt-button-soft,#f5f6f7)] px-1.5 py-0.5 text-[13px]"><GateAvatar size={16} src={member.user.avatarUrl || null} name={member.user.username || member.user.userKey || member.user.userId} rounded autoContrast className="shrink-0" /><span className="min-w-0 truncate">{member.user.username || member.user.userKey || member.user.userId}</span></span>)}
            </span>
        ) : visibleMembers.length ? (
            <span className="flex items-center -space-x-1.5">
                {visibleMembers.slice(0, 3).map((member) => (
                    <GateAvatar
                        key={member.user.userId}
                        size={20}
                        src={member.user.avatarUrl || null}
                        name={member.user.username || member.user.userKey || member.user.userId}
                        rounded
                        autoContrast
                        className="shrink-0"
                    />
                ))}
                {visibleMembers.length > 3 ? <span className="pl-2 text-[12px]">+{visibleMembers.length - 3}</span> : null}
            </span>
        ) : <PropertyEmptyValue field={`${row.roleKey} 参与人`} readOnly={readOnly} />;

        const dataOptions = orderOptions(userOptions, { selectedIds: draftUserIds, searching: users.hasKeyword })
            .map(({ value, label }) => ({ value, label }));
        // 确保所有当前选中的用户都在 data 中，避免 gate-ui 内部访问 Me[e].label 时报错
        const missingSelectedIds = draftUserIds.filter((id) => !dataOptions.some((opt) => opt.value === id));
        if (missingSelectedIds.length > 0) {
            dataOptions.push(...missingSelectedIds.map((id) => ({ value: id, label: id })));
        }

        return (
            <div key={row.key}>
            <div className={variant === 'participants' ? 'grid min-h-8 grid-cols-[112px_minmax(0,1fr)] items-center gap-x-6' : PROJECT_SIDEBAR_FIELD_ROW_CLASS}>
                <span className={variant === 'participants' ? 'text-[13px] font-medium text-[var(--color-text-text-primary,var(--app-text))]' : PROJECT_SIDEBAR_FIELD_LABEL_CLASS}>{row.label}</span>
                {variant === 'participants' && renderParticipantsPicker ? renderParticipantsPicker({
                    roleKey: row.roleKey,
                    selectedIds,
                    options: userOptions,
                    readOnly: readOnly || patchMember.isPending,
                    onChange: (ids) => {
                        if (isSinglePmo && !hasProjectOwnerPmoMember(ids)) {
                            showNotification({ type: 'error', message: 'PMO 至少保留 1 位成员' });
                            return;
                        }
                        void saveOwners(row.roleKey, ids);
                    },
                }) : editingRoleKey === row.roleKey ? (
                    isSinglePmo ? (
                        <SidebarUserSelect
                            value={draftUserIds[0] ?? null}
                            data={dataOptions}
                            defaultDropdownOpened
                            targetComponent={({ onClick, dropdownOpened }) => (
                                <button
                                    type="button"
                                    disabled={patchMember.isPending}
                                    aria-label={`选择${row.label}`}
                                    aria-expanded={Boolean(dropdownOpened)}
                                    className="flex h-6 w-full min-w-0 items-center justify-start property-value-surface cursor-pointer rounded-full border-0 bg-transparent px-2 text-left transition-colors focus-visible:outline focus-visible:outline-2 focus-visible:outline-[var(--color-text-text-secondary)] hover:bg-[var(--color-cmpt-button-soft,#f5f6f7)]"
                                    onClick={onClick}
                                >
                                    {draftUserIds.length ? (
                                        <GateAvatar
                                            size={20}
                                            src={userOptions.find((item) => item.value === draftUserIds[0])?.avatarUrl || null}
                                            name={userOptions.find((item) => item.value === draftUserIds[0])?.label || draftUserIds[0]}
                                            rounded
                                            autoContrast
                                            className="shrink-0"
                                        />
                                    ) : (
                                        <PropertyEmptyValue field={`${row.roleKey} 参与人`} readOnly={readOnly} />
                                    )}
                                </button>
                            )}
                            searchPlaceholder="搜索人员"
                            searchBoxLoading={users.loading}
                            disableInternalSearch
                            renderOption={({ option }) => {
                                const value = typeof option === 'string' ? option : option.value;
                                const matched = userOptions.find((item) => item.value === value);
                                const label = matched?.label ?? (typeof option === 'string' ? option : option.label) ?? value;
                                return <SidebarUserOptionRow avatarUrl={matched?.avatarUrl} label={label} trailing={<SidebarUserOptionCheck checked={value === draftUserIds[0]} />} />;
                            }}
                            onSearchChange={users.setKeyword}
                            onChange={(next: string | null) => {
                                const userId = typeof next === 'string' ? next.trim() : '';
                                const nextIds = userId ? [userId] : [];
                                rememberPicks(pickAddedUserIds(draftUserIdsRef.current, nextIds), userOptions);
                                updateDraftUserIds(nextIds);
                            }}
                            onDropdownClose={() => {
                                if (patchMember.isPending) return;
                                const nextIds = draftUserIdsRef.current;
                                if (haveSameProjectMemberIds(selectedIds, nextIds)) {
                                    setEditingRoleKey(undefined);
                                    users.clearKeyword();
                                    return;
                                }
                                if (!hasProjectOwnerPmoMember(nextIds)) {
                                    showNotification({ type: 'error', message: 'PMO 至少保留 1 位成员' });
                                    updateDraftUserIds(selectedIds);
                                    return;
                                }
                                void saveOwners(row.roleKey, nextIds);
                            }}
                        />
                    ) : (
                    <SidebarUserMultiSelect
                        value={draftUserIds}
                        data={dataOptions}
                        defaultDropdownOpened
                        targetComponent={({ onClick, dropdownOpened }) => (
                            <button
                                type="button"
                                disabled={patchMember.isPending}
                                aria-label={`选择${row.label}`}
                                aria-expanded={Boolean(dropdownOpened)}
                                className="flex h-6 w-full min-w-0 items-center justify-start property-value-surface cursor-pointer rounded-full border-0 bg-transparent px-2 text-left transition-colors focus-visible:outline focus-visible:outline-2 focus-visible:outline-[var(--color-text-text-secondary)] hover:bg-[var(--color-cmpt-button-soft,#f5f6f7)]"
                                onClick={onClick}
                            >
                                {draftUserIds.length ? (
                                    <span className="flex items-center -space-x-1.5">
                                        {draftUserIds.slice(0, 3).map((userId) => {
                                            const option = userOptions.find((item) => item.value === userId);
                                            return (
                                                <GateAvatar
                                                    key={userId}
                                                    size={20}
                                                    src={option?.avatarUrl || null}
                                                    name={option?.label || userId}
                                                    rounded
                                                    autoContrast
                                                    className="shrink-0"
                                                />
                                            );
                                        })}
                                        {draftUserIds.length > 3 ? <span className="pl-2 text-[12px]">+{draftUserIds.length - 3}</span> : null}
                                    </span>
                                ) : (
                                    <PropertyEmptyValue field={`${row.roleKey} 参与人`} readOnly={readOnly} />
                                )}
                            </button>
                        )}
                        searchPlaceholder="搜索人员"
                        searchBoxLoading={users.loading}
                        disableInternalSearch
                        renderOption={({ option, checked }) => {
                            const value = typeof option === 'string' ? option : option.value;
                            const matched = userOptions.find((item) => item.value === value);
                            const label = matched?.label ?? (typeof option === 'string' ? option : option.label) ?? value;
                            return <SidebarUserOptionRow avatarUrl={matched?.avatarUrl} label={label} trailing={<SidebarUserOptionCheck checked={checked} />} />;
                        }}
                        onSearchChange={users.setKeyword}
                        onChange={(next) => {
                            rememberPicks(pickAddedUserIds(draftUserIds, next), userOptions);
                            updateDraftUserIds(next);
                        }}
                        onDropdownClose={() => {
                            if (patchMember.isPending) return;
                            const nextIds = draftUserIdsRef.current;
                            if (haveSameProjectMemberIds(selectedIds, nextIds)) {
                                setEditingRoleKey(undefined);
                                users.clearKeyword();
                                return;
                            }
                            void saveOwners(row.roleKey, nextIds);
                        }}
                    />
                    )
                ) : (
                    <PropertyMembersPreview readOnly={readOnly} disabled={Boolean(editingRoleKey) || patchMember.isPending || restoredRole === row.roleKey} users={visibleMembers.map(member => ({ userId: member.user.userId, label: member.user.username || member.user.userKey || member.user.userId, avatarUrl: member.user.avatarUrl }))}>
                    {readOnly ? <div className={`flex ${variant === 'participants' ? 'min-h-8' : 'h-6'} w-full min-w-0 items-center gap-1 px-2`}>{avatars}</div> : <button
                        ref={node => { if (node) triggerRefs.current.set(row.roleKey, node); else triggerRefs.current.delete(row.roleKey); }}
                        type="button"
                                disabled={patchMember.isPending}
                        aria-label={`编辑${row.label}`}
                        onBlur={() => setRestoredRole(undefined)}
                        className={`flex ${variant === 'participants' ? 'min-h-8 py-1' : 'h-6'} w-full min-w-0 items-center justify-start property-value-surface cursor-pointer rounded-full border-0 bg-transparent px-2 text-left transition-colors focus-visible:outline focus-visible:outline-2 focus-visible:outline-[var(--color-text-text-secondary)] hover:bg-[var(--color-cmpt-button-soft,#f5f6f7)]`}
                        onClick={() => {
                            updateDraftUserIds(failedSave?.roleKey === row.roleKey ? failedSave.ids : selectedIds);
                            setEditingRoleKey(row.roleKey);
                        }}
                    >
                        {avatars}
                    </button>}
                    </PropertyMembersPreview>
                )}
            </div>
            <PropertySelectionFeedback saving={patchMember.isPending} error={!readOnly && failedSave?.roleKey === row.roleKey ? '核心成员保存失败，选择已保留' : ''} onRetry={() => { if (failedSave && !readOnly) void saveOwners(failedSave.roleKey, failedSave.ids); }} />
            </div>
        );
    });
}
