import tableStyles from '@/components/advanced-entity/ManagementTableHeader.module.css';
import { Alert, Button, Checkbox, Input, Tabs, showNotification } from '@gate/gate-ui';
import { SectionLoading } from '@/ui/SectionLoading';
import { AdminFormDialog } from './AdminFormDialog';
import { keepPreviousData } from '@tanstack/react-query';
import { useMediaQuery } from '@mantine/hooks';
import { ListPeopleCell } from '@/components/advanced-entity/ListPeopleCell';
import { RequirementMultiValueCell } from '@/components/advanced-entity/RequirementMultiValueCell';
import { ManagementListPagination } from '@/components/advanced-entity/ManagementListPagination';
import { MANAGEMENT_COMPACT_PRIMARY_TAB_CLASS_NAMES, MANAGEMENT_PRIMARY_TAB_SIZE, MANAGEMENT_LIST_SEARCH_INPUT_CLASS_NAME, MANAGEMENT_LIST_SEARCH_INPUT_STYLES, MANAGEMENT_LIST_CELL_CLASS_NAME, MANAGEMENT_LIST_OVERFLOW_CELL_CLASS_NAME } from '@/components/advanced-entity/managementListStyles';
import { useEffect, useMemo, useState } from 'react';
import { useDebounce } from 'ahooks';
import { useSearchParams } from 'react-router-dom';
import { DataTable, EditButton, PageHeader, SearchInput, Tag, type DataTableColumnDef } from '@/ui';
import styles from '@/views/project-space/ProjectSpaceManagementRenewal.module.css';
import {
    useBatchPutUserRoleScopesMutation,
    useUserRoleScopesQuery,
    type UserRoleScopeItem,
    type UserRoleScopeSpace,
    type UserRoleScopeStaffRole,
} from '@/api/roleManagementApi';
import { useSpacesQuery } from '@/api/spaceApi';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import { EmptyState } from '@/ui/EmptyState';

// ---- Role display config ----

const DEFAULT_PAGE_SIZE = 20;
/** 后端单页上限 1000；弹窗与权限判断需要完整空间列表，避免超过 100 个空间时缺项。 */
const SPACES_FETCH_LIMIT = 1000;

const ROLE_TAG_CONFIG: Record<string, { label: string; tone: 'cyan' | 'teal' | 'green' | 'purple' | 'indigo' | 'olive' | 'amber' | 'pink' | 'slate' }> = {
    PM: { label: 'PM', tone: 'cyan' },
    PD: { label: 'PD', tone: 'teal' },
    UI: { label: 'UI', tone: 'purple' },
    DESIGN: { label: 'Design', tone: 'slate' },
    DEV: { label: 'DEV', tone: 'indigo' },
    FE: { label: 'FE', tone: 'olive' },
    BE: { label: 'BE', tone: 'amber' },
    QC: { label: 'QC', tone: 'green' },
    APPQC: { label: 'APPQC', tone: 'pink' },
    OPS: { label: 'OPS', tone: 'slate' },
    SYSTEM_ADMIN: { label: 'Admin', tone: 'pink' },
    SPACE_ADMIN: { label: '空间管理员', tone: 'green' },
    OWNER: { label: 'Owner', tone: 'amber' },
};

function getDisplayName(user?: UserRoleScopeItem | null) {
    return user?.username?.trim() || user?.userKey?.trim() || user?.userId || '';
}


function getSystemAdminEnabled(user?: UserRoleScopeItem | null) {
    return user?.roles?.systemAdmin?.enabled ?? false;
}

function getSpaceAdminSpaces(user?: UserRoleScopeItem | null): UserRoleScopeSpace[] {
    return user?.roles?.spaceAdmin?.spaces ?? [];
}

function getOwnerEnabled(user?: UserRoleScopeItem | null) {
    return user?.roles?.owner?.enabled ?? false;
}

function getStaffRoles(user?: UserRoleScopeItem | null): UserRoleScopeStaffRole[] {
    return user?.roles?.staff?.roles ?? [];
}

function RoleTag({ roleKey, label }: { roleKey: string; label?: string }) {
    const config = ROLE_TAG_CONFIG[roleKey];
    return (
        <Tag variant="category" tone={config?.tone ?? 'slate'}>
            {config?.label ?? label ?? roleKey}
        </Tag>
    );
}

/** 已分配角色按原有顺序展开为多值单元格的条目：Admin → 空间管理员 → Owner → 职能角色。 */
function getAssignedRoleValues(user: UserRoleScopeItem, ownerOnly: boolean) {
    const values: { id: string; roleKey: string; label: string }[] = [];
    if (!ownerOnly && getSystemAdminEnabled(user)) values.push({ id: 'SYSTEM_ADMIN', roleKey: 'SYSTEM_ADMIN', label: ROLE_TAG_CONFIG.SYSTEM_ADMIN.label });
    if (!ownerOnly && getSpaceAdminSpaces(user).length > 0) values.push({ id: 'SPACE_ADMIN', roleKey: 'SPACE_ADMIN', label: ROLE_TAG_CONFIG.SPACE_ADMIN.label });
    if (getOwnerEnabled(user)) values.push({ id: 'OWNER', roleKey: 'OWNER', label: ROLE_TAG_CONFIG.OWNER.label });
    if (!ownerOnly) {
        for (const role of getStaffRoles(user)) {
            values.push({ id: `staff:${role.roleId || role.roleKey}`, roleKey: role.roleKey, label: ROLE_TAG_CONFIG[role.roleKey]?.label ?? role.roleName ?? role.roleKey });
        }
    }
    return values;
}

// ---- Edit Modal ----

interface EditRoleModalProps {
    open: boolean;
    user: UserRoleScopeItem | null;
    ownerOnly: boolean;
    spaceId?: string;
    spaceName?: string;
    onClose: () => void;
}

function EditRoleModal({ open, user, ownerOnly, spaceId, spaceName, onClose }: EditRoleModalProps) {
    const { data: roleScopeData, isFetching: isRoleScopeFetching } = useUserRoleScopesQuery(
        { userId: user?.userId, spaceId, page: 1, pageSize: 1 },
        { enabled: open && Boolean(user?.userId) && (!ownerOnly || Boolean(spaceId)) },
    );
    const { data: spacesData, isLoading: isSpacesLoading } = useSpacesQuery({ page: 1, pageSize: SPACES_FETCH_LIMIT }, !ownerOnly);
    const saveRoleScopes = useBatchPutUserRoleScopesMutation();

    const [pendingSystemAdmin, setPendingSystemAdmin] = useState(false);
    const [pendingSpaceAdminIds, setPendingSpaceAdminIds] = useState<string[]>([]);
    const [pendingOwner, setPendingOwner] = useState(false);
    const [activeRoleTab, setActiveRoleTab] = useState(ownerOnly ? 'owner' : 'system');

    const resolvedUser = roleScopeData?.list[0] ?? user;
    const spaces = spacesData?.list ?? [];

    const editableSpaces = useMemo(() => {
        const map = new Map<string, { id: string; name: string; description?: string }>();
        for (const space of spaces) {
            map.set(space.id, {
                id: space.id,
                name: space.name,
                description: space.description,
            });
        }
        for (const space of getSpaceAdminSpaces(resolvedUser)) {
            if (!map.has(space.spaceId)) {
                map.set(space.spaceId, {
                    id: space.spaceId,
                    name: space.spaceName || space.spaceId,
                });
            }
        }
        return Array.from(map.values());
    }, [resolvedUser, spaces]);

    const assignedSpaces = useMemo(() => getSpaceAdminSpaces(resolvedUser), [resolvedUser]);

    useEffect(() => {
        if (!open || !resolvedUser) return;
        setPendingSystemAdmin(getSystemAdminEnabled(resolvedUser));
        setPendingSpaceAdminIds(getSpaceAdminSpaces(resolvedUser).map((space) => space.spaceId).filter(Boolean));
        setPendingOwner(getOwnerEnabled(resolvedUser));
    }, [resolvedUser, open]);

    useEffect(() => {
        if (!open) {
            setPendingSystemAdmin(false);
            setPendingSpaceAdminIds([]);
            setPendingOwner(false);
            setActiveRoleTab(ownerOnly ? 'owner' : 'system');
        }
    }, [open, ownerOnly]);

    const handleSave = async () => {
        if (!resolvedUser) return;
        try {
            await saveRoleScopes.mutateAsync({
                spaceId,
                items: [
                    {
                        userId: resolvedUser.userId,
                        systemAdmin: ownerOnly ? false : pendingSystemAdmin,
                        spaceAdminSpaceIds: ownerOnly ? [] : pendingSpaceAdminIds,
                        owner: spaceId ? pendingOwner : undefined,
                    },
                ],
            });
            showNotification({ type: 'success', message: '角色保存成功' });
            onClose();
        } catch {
            // request interceptor has already shown the backend error.
        }
    };

    const renderRoleOption = ({
        checked,
        title,
        description,
        tag,
        onChange,
    }: {
        checked: boolean;
        title: string;
        description?: string;
        tag?: React.ReactNode;
        onChange: (checked: boolean) => void;
    }) => (
        <>
            <Checkbox checked={checked} onClick={(event) => event.stopPropagation()} onChange={(event) => onChange(event.target.checked)} />
            <span className="min-w-0 flex-1">
                <span className="block truncate text-[14px] font-medium leading-[1.5] text-[var(--color-text-text-primary)]">
                    {title}
                </span>
                {description ? (
                    <span className="mt-1 block truncate text-[12px] leading-[1.3] text-[var(--color-text-text-secondary)]">
                        {description}
                    </span>
                ) : null}
            </span>
            {tag}
        </>
    );

    // 各标签同一高度，切换时弹窗不跳；空间较多时在弹窗内滚动。
    const contentHeightClass = ownerOnly ? 'h-[360px] overflow-y-auto' : 'h-[520px] overflow-y-auto';

    return (
        // 与空间、业务线等管理弹窗共用外壳：标题、圆角、按钮位置与提交中关闭限制一致。
        <AdminFormDialog
            open={open}
            title="编辑角色"
            width={588}
            submitText="保存角色"
            submitting={saveRoleScopes.isPending}
            submitDisabled={!resolvedUser}
            onClose={onClose}
            onSubmit={() => void handleSave()}
        >
            <div className={`${contentHeightClass} pb-2`}>
                {isRoleScopeFetching || isSpacesLoading ? (
                    <SectionLoading height={376} />
                ) : (
                    <div className="flex flex-col gap-8">
                        <section className="flex flex-col gap-4">
                            <h3 className="text-[14px] font-medium leading-none text-[var(--color-text-text-secondary)]">基本信息</h3>
                            <div className="flex flex-col gap-6">
                                <div className="grid grid-cols-2 gap-4">
                                    <label className="flex min-w-0 flex-col gap-1 text-[13px] leading-[1.3] text-[var(--color-text-text-primary)]">
                                        用户名
                                        <Input disabled size="md" value={resolvedUser?.username ?? ''} />
                                    </label>
                                    <label className="flex min-w-0 flex-col gap-1 text-[13px] leading-[1.3] text-[var(--color-text-text-primary)]">
                                        账号
                                        <Input disabled size="md" value={resolvedUser?.userKey ?? ''} />
                                    </label>
                                </div>
                                <label className="flex flex-col gap-1 text-[13px] leading-[1.3] text-[var(--color-text-text-primary)]">
                                    {ownerOnly ? '当前管理空间' : '空间管理员范围'}
                                    <Input
                                        disabled
                                        size="md"
                                        value={ownerOnly ? (spaceName || spaceId || '') : assignedSpaces.map((space) => space.spaceName || space.spaceId).join('、') || '暂未关联空间'}
                                    />
                                </label>
                            </div>
                        </section>

                        <section className="flex flex-col gap-2">
                            <h3 className="m-0 text-[14px] font-medium leading-none text-[var(--color-text-text-secondary)]">权限与角色设置</h3>
                            <Tabs
                                value={activeRoleTab}
                                className="w-full [--gui-tabs-slider-bg:var(--color-text-text-primary)] [--gui-tabs-slider-h:3px] [--gui-tabs-slider-r:1px]"
                                onChange={(value) => setActiveRoleTab(value ?? 'system')}
                                type="primary"
                                size={MANAGEMENT_PRIMARY_TAB_SIZE}
                                removeTabsPx
                                classNames={{
                                    root: '!w-full',
                                    list: MANAGEMENT_COMPACT_PRIMARY_TAB_CLASS_NAMES.list,
                                    tab: MANAGEMENT_COMPACT_PRIMARY_TAB_CLASS_NAMES.tab,
                                    panel: '!w-full !pt-4',
                                }}
                            >
                                <Tabs.List>
                                    {!ownerOnly && <Tabs.Tab value="system">系统角色</Tabs.Tab>}
                                    {!ownerOnly && <Tabs.Tab value="space">空间角色</Tabs.Tab>}
                                    <Tabs.Tab value="owner">Owner角色</Tabs.Tab>
                                </Tabs.List>

                                {!ownerOnly && <Tabs.Panel value="system">
                                    <div className={`flex h-[76px] cursor-pointer items-center gap-4 rounded-[12px] bg-[var(--color-cmpt-input)] p-4 [border:1px_solid_var(--color-cmpt-input)] ${pendingSystemAdmin ? '![border-color:var(--color-text-text-primary)]' : ''}`} onClick={() => setPendingSystemAdmin(!pendingSystemAdmin)}>
                                        {renderRoleOption({
                                            checked: pendingSystemAdmin,
                                            title: 'Admin（系统管理员）',
                                            description: '拥有系统最高权限，可管理所有空间、用户及配置。',
                                            tag: <RoleTag roleKey="SYSTEM_ADMIN" />,
                                            onChange: setPendingSystemAdmin,
                                        })}
                                    </div>
                                </Tabs.Panel>}

                                {!ownerOnly && <Tabs.Panel value="space">
                                    {editableSpaces.length === 0 ? (
                                        <div className="flex h-[76px] items-center justify-center rounded-[12px] bg-[var(--color-cmpt-input)] text-[14px] text-[var(--color-text-text-secondary)]">
                                            暂无空间
                                        </div>
                                    ) : (
                                        <div className="flex flex-col gap-3">
                                            {editableSpaces.map((space) => {
                                                const checked = pendingSpaceAdminIds.includes(space.id);
                                                return (
                                                    <div
                                                        key={space.id}
                                                        className={`flex h-[76px] cursor-pointer items-center gap-4 rounded-[12px] bg-[var(--color-cmpt-input)] p-4 [border:1px_solid_var(--color-cmpt-input)] ${checked ? '![border-color:var(--color-text-text-primary)]' : ''}`}
                                                        onClick={() => {
                                                            setPendingSpaceAdminIds((previous) =>
                                                                checked
                                                                    ? previous.filter((id) => id !== space.id)
                                                                    : Array.from(new Set([...previous, space.id])),
                                                            );
                                                        }}
                                                    >
                                                        {renderRoleOption({
                                                            checked,
                                                            title: space.name,
                                                            description: space.description,
                                                            tag: checked ? <Tag variant="category" tone="cyan">空间管理员</Tag> : null,
                                                            onChange: (nextChecked) => {
                                                                setPendingSpaceAdminIds((previous) =>
                                                                    nextChecked
                                                                        ? Array.from(new Set([...previous, space.id]))
                                                                        : previous.filter((id) => id !== space.id),
                                                                );
                                                            },
                                                        })}
                                                    </div>
                                                );
                                            })}
                                        </div>
                                    )}
                                </Tabs.Panel>}

                                <Tabs.Panel value="owner">
                                    <div className={`flex h-[76px] cursor-pointer items-center gap-4 rounded-[12px] bg-[var(--color-cmpt-input)] p-4 [border:1px_solid_var(--color-cmpt-input)] ${pendingOwner ? '![border-color:var(--color-text-text-primary)]' : ''}`} onClick={() => setPendingOwner(!pendingOwner)}>
                                        {renderRoleOption({
                                            checked: pendingOwner,
                                            title: 'Owner',
                                            description: '业务线 Owner 角色',
                                            tag: <RoleTag roleKey="OWNER" />,
                                            onChange: setPendingOwner,
                                        })}
                                    </div>
                                </Tabs.Panel>
                            </Tabs>
                        </section>
                    </div>
                )}
            </div>
        </AdminFormDialog>
    );
}

// ---- Main Page ----


export function RoleManagementPage() {
    const currentUser = useCurrentUserStore((state) => state.user);
    const [searchParams] = useSearchParams();
    const selectedSpaceId = searchParams.get('spaceId')?.trim() ?? '';
    const isSystemAdmin = currentUser?.is_super_admin === true;
    const { data: spacesData, isLoading: isSpacesLoading } = useSpacesQuery({ page: 1, pageSize: SPACES_FETCH_LIMIT });
    const selectedSpace = (spacesData?.list ?? []).find((space) => space.id === selectedSpaceId);
    const ownerOnly = !isSystemAdmin && selectedSpace?.is_space_admin === true;
    const hasRoleManagementAccess = isSystemAdmin || ownerOnly;
    const canEditRoles = hasRoleManagementAccess;
    const [searchValue, setSearchValue] = useState('');
    const [editingUser, setEditingUser] = useState<UserRoleScopeItem | null>(null);
    const [page, setPage] = useState(1);
    const [pageSize, setPageSize] = useState(DEFAULT_PAGE_SIZE);
    const narrowViewport = useMediaQuery('(max-width: 768px)');

    const debouncedSearchValue = useDebounce(searchValue.trim(), { wait: 300 });
    const keyword = debouncedSearchValue || undefined;
    // 翻页、搜索时保留当前行直到新数据返回，只有首屏显示骨架。
    const { data, isPending, isFetching, isError, error, refetch } = useUserRoleScopesQuery(
        { page, pageSize, keyword, spaceId: selectedSpaceId || undefined },
        { enabled: hasRoleManagementAccess, placeholderData: keepPreviousData },
    );
    const users = data?.list ?? [];

    const columns: DataTableColumnDef<UserRoleScopeItem>[] = [
        {
            id: 'user',
            header: '用户',
            // 与需求列表人员列一致：20px 头像 + 姓名，可点击（悬停下划线）打开编辑。
            cell: ({ row }) => (
                <ListPeopleCell readOnly={!canEditRoles} detailLabel="编辑角色" roleKey="用户"
                    items={[{ id: row.original.userId, name: getDisplayName(row.original), avatarUrl: row.original.avatarUrl }]} />
            ),
            meta: { width: 220, cellClassName: MANAGEMENT_LIST_OVERFLOW_CELL_CLASS_NAME },
        },
        {
            id: 'account',
            header: '账号',
            cell: ({ row }) => row.original.userKey
                ? <span className="block min-w-0 truncate text-[13px] font-normal text-[var(--color-text-text-primary)]">{row.original.userKey}</span>
                : <span className="text-[13px] font-normal text-[var(--color-text-text-tertiary)]">-</span>,
            meta: { width: 180, ellipsis: true, cellClassName: MANAGEMENT_LIST_CELL_CLASS_NAME },
        },
        ...(!ownerOnly ? [{
            id: 'space',
            header: '空间管理员范围',
            cell: ({ row }) => (
                <RequirementMultiValueCell
                    label="空间管理员范围"
                    tone="space"
                    values={getSpaceAdminSpaces(row.original).map((space) => ({ id: space.spaceId, label: space.spaceName || space.spaceId }))}
                />
            ),
            meta: { minWidth: 220, cellClassName: MANAGEMENT_LIST_OVERFLOW_CELL_CLASS_NAME },
        } satisfies DataTableColumnDef<UserRoleScopeItem>] : []),
        {
            id: 'roles',
            header: ownerOnly ? 'Owner 角色' : '已分配角色',
            cell: ({ row }) => {
                const values = getAssignedRoleValues(row.original, ownerOnly);
                return (
                    <RequirementMultiValueCell
                        label={ownerOnly ? 'Owner 角色' : '已分配角色'}
                        values={values.map(({ id, label }) => ({ id, label }))}
                        renderTag={(value) => {
                            const role = values.find((item) => item.id === value.id);
                            return <RoleTag key={value.id} roleKey={role?.roleKey ?? value.id} label={value.label} />;
                        }}
                    />
                );
            },
            meta: { minWidth: 240, cellClassName: MANAGEMENT_LIST_OVERFLOW_CELL_CLASS_NAME },
        },
        ...(canEditRoles ? [{
            id: 'actions',
            header: '操作',
            cell: ({ row }) => (
                <div className="flex flex-nowrap items-center justify-end gap-1">
                    <EditButton aria-label={`编辑 ${getDisplayName(row.original)} 的角色`} tooltip="编辑角色" onClick={() => setEditingUser(row.original)} />
                </div>
            ),
            meta: {
                width: 64,
                align: 'right',
                headerAlign: 'right',
                sticky: 'right',
                stopRowClick: true,
                cellClassName: MANAGEMENT_LIST_OVERFLOW_CELL_CLASS_NAME,
            },
        } satisfies DataTableColumnDef<UserRoleScopeItem>] : []),
    ];

    return (
        <div className={`relative flex min-h-0 min-w-0 flex-1 flex-col ${styles.page} project-space-renewal-page`}>
            <div className={styles.surface}>
                <PageHeader title="角色管理" showIcon={false} variant="management" className={styles.header} />

                <div className={`${styles.body} ${tableStyles.table}`}>
                    <section className="flex min-h-0 min-w-0 flex-1 flex-col gap-3 overflow-hidden">
                        {/* 无 Tab、无新建时搜索独占一行，行高与空间管理一致。 */}
                        <div className="flex min-h-10 shrink-0 items-center gap-3">
                            <SearchInput
                                iconVariant="management-list"
                                styles={MANAGEMENT_LIST_SEARCH_INPUT_STYLES}
                                size="xs"
                                h={32}
                                value={searchValue}
                                loading={isFetching && !isPending && searchValue.trim() !== ''}
                                onChange={(event) => { setSearchValue(event.target.value); setPage(1); }}
                                onClear={() => { setSearchValue(''); setPage(1); }}
                                placeholder="搜索用户名 / 账号"
                                aria-label="搜索用户名或账号"
                                className={MANAGEMENT_LIST_SEARCH_INPUT_CLASS_NAME}
                            />
                        </div>

                        {!isSpacesLoading && !hasRoleManagementAccess ? (
                            // 无权限与无数据区分：用权限提示，不伪装成空列表。
                            <Alert type="warning" title="暂无角色管理权限">请切换到你担任空间管理员的空间后再管理角色。</Alert>
                        ) : isError && !data ? (
                            <Alert
                                type="error"
                                title="用户角色加载失败"
                                rightSection={<Button type="secondary" size="xs" loading={isFetching} onClick={() => void refetch()}>重试</Button>}
                            >
                                {error instanceof Error ? error.message : '请稍后重试'}
                            </Alert>
                        ) : (
                            <DataTable
                                data={users}
                                columns={columns}
                                getRowId={(user) => user.userId}
                                loading={isPending}
                                loadingVariant="skeleton"
                                empty={<EmptyState label={keyword ? '暂无匹配用户' : '暂无用户'} />}
                                onRowClick={canEditRoles ? ({ row }) => setEditingUser(row.original) : undefined}
                                rowClassName={() => `${styles.listRow}${canEditRoles ? ' cursor-pointer' : ''}`}
                                // 列宽合计 + 两个多值列最小宽度；窄屏在表格内横向滚动。
                                minTableWidth={ownerOnly ? 760 : 984}
                                // 表头固定在滚动区外，滚动条只在内容区（同需求管理），表头右端与按钮对齐。
                                fixedHeader
                                hoverable
                                bordered={false}
                                surface={false}
                                className="!flex !h-full !min-h-0 !flex-1 !flex-col !rounded-none !border-0 [--color-bg-card:transparent]"
                                bodyClassName="!min-h-0 !flex-1 !overflow-auto"
                                tableClassName={`${tableStyles.table} border-separate border-spacing-0`}
                            />
                        )}
                        {hasRoleManagementAccess ? (
                            <ManagementListPagination
                                total={data?.total ?? 0}
                                unit="位用户"
                                page={page}
                                pageSize={pageSize}
                                compact={narrowViewport}
                                onPageChange={setPage}
                                onPageSizeChange={(next) => { setPage(1); setPageSize(next); }}
                            />
                        ) : null}
                    </section>
                </div>
            </div>

            <EditRoleModal
                open={editingUser !== null}
                user={editingUser}
                ownerOnly={ownerOnly}
                spaceId={selectedSpaceId || undefined}
                spaceName={selectedSpace?.name}
                onClose={() => setEditingUser(null)}
            />
        </div>
    );
}
