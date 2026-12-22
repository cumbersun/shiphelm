import { IconChevronDown, IconSquares, IconCircleCheck, IconCircleMinus } from '@/ui/icons';
import { ListTitleCell } from '@/components/advanced-entity/ListTitleCell';
import { ListPeopleCell } from '@/components/advanced-entity/ListPeopleCell';
import { RequirementListTimeCell } from '@/components/advanced-entity/RequirementListCells';
import { EntityPropertyValue } from '@/components/advanced-entity/EntityPropertyValue';
import { ManagementListPagination } from '@/components/advanced-entity/ManagementListPagination';
import { SidebarMenuItemIcon } from '@/components/sidebar/SidebarMenuItemIcon';
import { MANAGEMENT_LIST_SEARCH_INPUT_CLASS_NAME, MANAGEMENT_LIST_SEARCH_INPUT_STYLES, MANAGEMENT_LIST_CELL_CLASS_NAME, MANAGEMENT_LIST_OVERFLOW_CELL_CLASS_NAME } from '@/components/advanced-entity/managementListStyles';
import { ADMIN_FORM_CONTROL_STYLES, ADMIN_FORM_FIELDS_CLASS_NAME, AdminFormDialog, AdminFormField, AdminFormSelect } from './AdminFormDialog';
import tableStyles from '@/components/advanced-entity/ManagementTableHeader.module.css';
import styles from '@/views/project-space/ProjectSpaceManagementRenewal.module.css';
import { DangerConfirmDialog, CreateButton, DeleteButton, EditButton, ROW_TEXT_ACTION_BUTTON_PROPS, DataTable, PageHeader, SearchInput, UserSelect, type DataTableColumnDef, type UserPickerOption } from '@/ui';
import { Alert, Button, Input, Textarea, showNotification } from '@gate/gate-ui';
import { useDebounce } from 'ahooks';
import { useDeferredValue, useEffect, useMemo, useRef, useState } from 'react';
import { useMediaQuery } from '@mantine/hooks';
import { useNavigate } from 'react-router-dom';
import { useUsersQuery } from '@/api/requirementApi';
import {
    type ManagedSpace,
    type SpaceAdminMember,
    type SpaceStatus,
    useCreateSpaceMutation,
    useDeleteSpaceMutation,
    usePatchSpaceMutation,
    useSpaceDetailQuery,
    useSpacesQuery,
} from '@/api/spaceApi';
import { EmptyState } from '@/ui/EmptyState';

interface SpaceFormValues {
    name: string;
    description?: string;
    status: SpaceStatus;
    spaceAdminIds: string[];
}

const INITIAL_FORM_VALUES: SpaceFormValues = {
    name: '',
    description: '',
    status: 'ACTIVE',
    spaceAdminIds: [],
};

const USERS_PAGE_SIZE = 50;
/** 后端单页上限 1000；空间数量有限，一次取全后在前端搜索与分页，避免超过一页的空间被截断。 */
const SPACES_FETCH_LIMIT = 1000;

function displaySpaceAdmin(member: Pick<SpaceAdminMember, 'userId' | 'username' | 'userKey'>) {
    return member.username?.trim() || member.userKey?.trim() || member.userId;
}



export function SpacesPage() {
    const navigate = useNavigate();
    const { data, isPending, isFetching, isError, error, refetch } = useSpacesQuery({ page: 1, pageSize: SPACES_FETCH_LIMIT });
    const createMutation = useCreateSpaceMutation();
    const patchMutation = usePatchSpaceMutation();
    const deleteMutation = useDeleteSpaceMutation();
    const [searchValue, setSearchValue] = useState('');
    const [modalOpen, setModalOpen] = useState(false);
    const [editingSpace, setEditingSpace] = useState<ManagedSpace | null>(null);
    const [formValues, setFormValues] = useState<SpaceFormValues>(INITIAL_FORM_VALUES);
    const [spaceAdminSearch, setSpaceAdminSearch] = useState('');
    const [deleteTarget, setDeleteTarget] = useState<ManagedSpace | null>(null);
    const [nameError, setNameError] = useState('');
    const [page, setPage] = useState(1);
    const [pageSize, setPageSize] = useState(20);
    const narrowViewport = useMediaQuery('(max-width: 768px)');

    const spaces = data?.list ?? [];
    const deferredSearchValue = useDeferredValue(searchValue.trim().toLowerCase());
    const deferredAdminKeyword = useDebounce(spaceAdminSearch.trim(), { wait: 300 });
    const hasAdminKeyword = deferredAdminKeyword.length > 0;
    const submitting = createMutation.isPending || patchMutation.isPending;
    const selectedSpaceAdminIds = formValues.spaceAdminIds;
    const avatarCacheRef = useRef<Map<string, string>>(new Map());

    const { data: editingSpaceDetail, isFetching: isSpaceDetailFetching } = useSpaceDetailQuery(
        modalOpen && editingSpace ? editingSpace.id : undefined,
    );
    const { data: defaultUsersData, isLoading: isDefaultUsersLoading } = useUsersQuery({
        status: 'ACTIVE',
        page: 1,
        pageSize: USERS_PAGE_SIZE,
    });
    const { data: searchedUsersData, isFetching: isSearchUsersFetching } = useUsersQuery(
        {
            status: 'ACTIVE',
            keyword: deferredAdminKeyword,
            page: 1,
            pageSize: USERS_PAGE_SIZE,
        },
        { enabled: hasAdminKeyword },
    );

    const visibleSpaces = useMemo(() => {
        if (!deferredSearchValue) return spaces;
        return spaces.filter((item) => {
            const adminKeywords = (item.spaceAdmins ?? [])
                .map((member) => `${member.username ?? ''} ${member.userKey ?? ''} ${member.userId}`)
                .join(' ');
            const haystack = `${item.name} ${item.description ?? ''} ${item.status} ${item.createdByName ?? ''} ${adminKeywords}`.toLowerCase();
            return haystack.includes(deferredSearchValue);
        });
    }, [deferredSearchValue, spaces]);

    // 搜索条件变化回到第一页；删除导致总页数变少时停在最后一页。
    useEffect(() => { setPage(1); }, [deferredSearchValue]);
    const pageCount = Math.max(1, Math.ceil(visibleSpaces.length / pageSize));
    const safePage = Math.min(page, pageCount);
    const pagedSpaces = useMemo(
        () => visibleSpaces.slice((safePage - 1) * pageSize, safePage * pageSize),
        [pageSize, safePage, visibleSpaces],
    );

    const editableSpaceAdmins = useMemo(() => {
        return editingSpaceDetail?.spaceAdmins ?? editingSpace?.spaceAdmins ?? [];
    }, [editingSpace?.spaceAdmins, editingSpaceDetail?.spaceAdmins]);

    const spaceAdminSelectOptions = useMemo<UserPickerOption[]>(() => {
        const users = hasAdminKeyword ? searchedUsersData?.list : defaultUsersData?.list;
        const map = new Map<string, UserPickerOption>();
        for (const user of users ?? []) {
            const avatarUrl = user.avatarUrl || undefined;
            if (avatarUrl) avatarCacheRef.current.set(user.id, avatarUrl);
            map.set(user.id, {
                value: user.id,
                label: user.username?.trim() || user.userKey?.trim() || user.id,
                avatarUrl,
            });
        }
        for (const member of editableSpaceAdmins) {
            const avatarUrl = member.avatarUrl || undefined;
            if (avatarUrl) avatarCacheRef.current.set(member.userId, avatarUrl);
            map.set(member.userId, {
                value: member.userId,
                label: displaySpaceAdmin(member),
                avatarUrl,
            });
        }
        for (const userId of selectedSpaceAdminIds) {
            if (!map.has(userId)) {
                const cachedAvatar = avatarCacheRef.current.get(userId);
                map.set(userId, { value: userId, label: userId, avatarUrl: cachedAvatar });
            }
        }
        return Array.from(map.values());
    }, [defaultUsersData?.list, editableSpaceAdmins, hasAdminKeyword, searchedUsersData?.list, selectedSpaceAdminIds]);

    useEffect(() => {
        if (!modalOpen || !editingSpace) return;
        setFormValues((current) => ({
            ...current,
            spaceAdminIds: editableSpaceAdmins.map((member) => member.userId),
        }));
    }, [editableSpaceAdmins, editingSpace, modalOpen]);

    const handleViewDetail = (record: ManagedSpace) => {
        navigate(`/project-space/projects?spaceId=${encodeURIComponent(record.id)}`);
    };

    const handleCreate = () => {
        setEditingSpace(null);
        setSpaceAdminSearch('');
        setFormValues(INITIAL_FORM_VALUES);
        setNameError('');
        setModalOpen(true);
    };

    const handleEdit = (record: ManagedSpace) => {
        setEditingSpace(record);
        setSpaceAdminSearch('');
        setFormValues({
            name: record.name,
            description: record.description ?? '',
            status: record.status,
            spaceAdminIds: (record.spaceAdmins ?? []).map((member) => member.userId),
        });
        setNameError('');
        setModalOpen(true);
    };

    const handleClose = () => {
        setModalOpen(false);
        setEditingSpace(null);
        setSpaceAdminSearch('');
        setFormValues(INITIAL_FORM_VALUES);
        setNameError('');
    };

    const handleSubmit = async () => {
        const values = formValues;
        const normalizedName = values.name.trim();
        // 校验错误显示在字段下方，不用全局通知。
        if (!normalizedName) {
            setNameError('请输入空间名称');
            return;
        }
        if (normalizedName.length > 128) {
            setNameError('空间名称最多 128 字符');
            return;
        }
        const payload: {
            name: string;
            description?: string;
            status: SpaceStatus;
            spaceAdmins?: SpaceAdminMember[];
        } = {
            name: normalizedName,
            description: values.description?.trim() || undefined,
            status: values.status,
        };
        const normalizedUserIds = Array.from(
            new Set(
                (values.spaceAdminIds ?? [])
                    .map((item) => item.trim())
                    .filter(Boolean),
            ),
        );
        payload.spaceAdmins = normalizedUserIds.map((userId) => ({ userId }));
        // 失败原因由请求层统一提示；弹窗保持打开并保留已填内容，可直接重试。
        try {
            if (editingSpace) {
                await patchMutation.mutateAsync({ id: editingSpace.id, patch: payload });
                showNotification({ type: 'success', message: '空间更新成功' });
            } else {
                await createMutation.mutateAsync(payload);
                showNotification({ type: 'success', message: '空间创建成功' });
            }
        } catch {
            return;
        }
        handleClose();
    };

    const handleDelete = async () => {
        if (!deleteTarget) return;
        try {
            await deleteMutation.mutateAsync(deleteTarget.id);
        } catch {
            return;
        }
        showNotification({ type: 'success', message: '空间删除成功' });
        setDeleteTarget(null);
    };

    // 各列与需求/项目列表共用单元格：标题、状态值、人员、时间的字号、图标、空值和悬浮行为一致。
    const columns: DataTableColumnDef<ManagedSpace>[] = [
        {
            id: 'name',
            header: '空间名称',
            cell: ({ row }) => <ListTitleCell title={row.original.name}
                icon={<SidebarMenuItemIcon itemKey="/admin/spaces" fallback={<IconSquares size={16} stroke={1.5} aria-hidden />} />} />,
            meta: { width: 220, cellClassName: MANAGEMENT_LIST_CELL_CLASS_NAME },
        },
        {
            id: 'description',
            header: '描述',
            cell: ({ row }) => row.original.description
                ? <span className="block min-w-0 truncate text-[13px] font-normal text-[var(--color-text-text-primary)]">{row.original.description}</span>
                : <span className="text-[13px] font-normal text-[var(--color-text-text-tertiary)]">-</span>,
            meta: { minWidth: 150, ellipsis: true, cellClassName: MANAGEMENT_LIST_CELL_CLASS_NAME },
        },
        {
            id: 'status',
            header: '状态',
            cell: ({ row }) => row.original.status === 'ACTIVE'
                ? <EntityPropertyValue icon={<IconCircleCheck size={14} stroke={1.5} className="shrink-0 text-[var(--color-text-text-success,var(--app-success))]" aria-hidden />}>启用</EntityPropertyValue>
                : <EntityPropertyValue icon={<IconCircleMinus size={14} stroke={1.5} className="shrink-0 text-[var(--color-text-text-tertiary)]" aria-hidden />}>停用</EntityPropertyValue>,
            meta: { width: 96, cellClassName: MANAGEMENT_LIST_CELL_CLASS_NAME },
        },
        {
            id: 'spaceAdmins',
            header: '空间管理员',
            cell: ({ row }) => (
                // 与需求列表人员列一致：可点击（悬停下划线），点击即打开编辑；空值显示人员占位图标。
                <ListPeopleCell
                    readOnly={false}
                    detailLabel="编辑空间管理员"
                    roleKey="空间管理员"
                    items={(row.original.spaceAdmins ?? []).map((member) => ({
                        id: member.userId,
                        name: displaySpaceAdmin(member),
                        avatarUrl: member.avatarUrl,
                        description: member.department,
                    }))}
                />
            ),
            meta: { width: 200, cellClassName: MANAGEMENT_LIST_OVERFLOW_CELL_CLASS_NAME },
        },
        {
            id: 'createdBy',
            header: '创建人',
            cell: ({ row }) => {
                const creatorName = row.original.createdByName || row.original.createdBy;
                return <ListPeopleCell readOnly={false} detailLabel="编辑空间" roleKey="创建人"
                    items={creatorName ? [{ id: row.original.createdBy || creatorName, name: creatorName, avatarUrl: row.original.createdByAvatarUrl }] : []} />;
            },
            meta: { width: 180, cellClassName: MANAGEMENT_LIST_CELL_CLASS_NAME },
        },
        {
            id: 'updatedAt',
            header: '更新时间',
            cell: ({ row }) => <RequirementListTimeCell value={row.original.updatedAt} includeTime enhanced />,
            meta: { width: 140, cellClassName: MANAGEMENT_LIST_CELL_CLASS_NAME },
        },
        {
            id: 'actions',
            header: '操作',
            // 与业务线等管理列表一致：操作直接展示，不收进「…」菜单。
            cell: ({ row }) => (
                <div className="flex flex-nowrap items-center justify-end gap-1">
                    <EditButton aria-label={`编辑 ${row.original.name}`} tooltip="编辑" onClick={() => handleEdit(row.original)} />
                    <Button {...ROW_TEXT_ACTION_BUTTON_PROPS} aria-label={`进入空间 ${row.original.name}`} onClick={() => handleViewDetail(row.original)}>进入空间</Button>
                    <DeleteButton iconOnly aria-label={`删除 ${row.original.name}`} tooltip="删除" disabled={deleteMutation.isPending} onClick={() => setDeleteTarget(row.original)} />
                </div>
            ),
            meta: {
                width: 150,
                align: 'right',
                headerAlign: 'right',
                sticky: 'right',
                stopRowClick: true,
                cellClassName: MANAGEMENT_LIST_OVERFLOW_CELL_CLASS_NAME,
            },
        },
    ];

    // 结构与需求管理一致：标题 → 搜索与新建（无 Tab 时同一行）→ 表格；首屏骨架行，刷新保留现有数据。
    return (
        <div className={`relative flex min-h-0 min-w-0 flex-1 flex-col ${styles.page} project-space-renewal-page`}>
            <div className={styles.surface}>
                <PageHeader title="空间管理" showIcon={false} variant="management" className={styles.header} />
                <div className={`${styles.body} ${tableStyles.table}`}>
                    <section className="flex min-h-0 min-w-0 flex-1 flex-col gap-3 overflow-hidden">
                        {/* 无 Tab 时搜索与新建同一行：搜索靠左、新建靠右（用户确认，2026-11-04）。 */}
                        <div className="flex min-h-10 shrink-0 items-center justify-between gap-3">
                            <SearchInput
                                iconVariant="management-list"
                                styles={MANAGEMENT_LIST_SEARCH_INPUT_STYLES}
                                size="xs"
                                h={32}
                                value={searchValue}
                                onChange={(event) => setSearchValue(event.target.value)}
                                onClear={() => setSearchValue('')}
                                placeholder="搜索空间名称 / 管理员"
                                aria-label="搜索空间名称、描述、管理员或创建人"
                                className={MANAGEMENT_LIST_SEARCH_INPUT_CLASS_NAME}
                            />

                            <CreateButton className="shrink-0" iconSize={14} size="xs" h={32} px={12} radius={99} onClick={handleCreate}>
                                新建空间
                            </CreateButton>
                        </div>

                        {isError && !data ? (
                            <Alert
                                type="error"
                                title="空间列表加载失败"
                                rightSection={<Button type="secondary" size="xs" loading={isFetching} onClick={() => void refetch()}>重试</Button>}
                            >
                                {error instanceof Error ? error.message : '请稍后重试'}
                            </Alert>
                        ) : (
                            <DataTable
                                data={pagedSpaces}
                                columns={columns}
                                getRowId={(space) => space.id}
                                loading={isPending}
                                loadingVariant="skeleton"
                                empty={<EmptyState label={deferredSearchValue ? '暂无匹配的空间' : '暂无空间'} />}
                                onRowClick={({ row }) => handleEdit(row.original)}
                                rowClassName={() => `${styles.listRow} cursor-pointer`}
                                // 列宽合计 + 描述最小宽度 150（操作按钮外露后由描述让出宽度）；窄屏在表格内横向滚动。
                                minTableWidth={1136}
                                // 表头固定在滚动区外，滚动条只在内容区（同需求管理），表头右端与按钮对齐。
                                fixedHeader
                                hoverable
                                bordered={false}
                                surface={false}
                                className="codrive-v5-space-table !flex !h-full !min-h-0 !flex-1 !flex-col !rounded-none !border-0 [--color-bg-card:transparent]"
                                bodyClassName="!min-h-0 !flex-1 !overflow-auto"
                                tableClassName={`${tableStyles.table} border-separate border-spacing-0`}
                            />
                        )}
                        <ManagementListPagination
                            total={visibleSpaces.length}
                            unit="个空间"
                            page={safePage}
                            pageSize={pageSize}
                            compact={narrowViewport}
                            onPageChange={setPage}
                            onPageSizeChange={(next) => { setPage(1); setPageSize(next); }}
                        />
                    </section>
                </div>
            </div>

            <AdminFormDialog
                open={modalOpen}
                title={editingSpace ? '编辑空间' : '新建空间'}
                width={588}
                submitText={editingSpace ? '保存' : '创建'}
                submitting={submitting}
                onClose={handleClose}
                onSubmit={() => void handleSubmit()}
            >
                <div className={ADMIN_FORM_FIELDS_CLASS_NAME}>
                    <AdminFormField label="空间名称" required error={nameError}>
                        <Input
                            size="md"
                            maxLength={128}
                            value={formValues.name}
                            error={Boolean(nameError)}
                            aria-invalid={Boolean(nameError) || undefined}
                            onChange={(event) => {
                                const name = event.currentTarget.value;
                                setFormValues((current) => ({ ...current, name }));
                                if (nameError) setNameError('');
                            }}
                            placeholder="请输入空间名称"
                            className="w-full"
                            styles={ADMIN_FORM_CONTROL_STYLES}
                        />
                    </AdminFormField>

                    <AdminFormField label="空间描述">
                        <Textarea
                            maxLength={500}
                            showLimitText
                            resize="none"
                            value={formValues.description}
                            onChange={(event) => {
                                const description = event.currentTarget.value;
                                setFormValues((current) => ({ ...current, description }));
                            }}
                            placeholder="请输入空间描述"
                            className="w-full !text-[13px] !font-normal"
                            style={{ height: 128, minHeight: 128, borderRadius: 6, background: 'var(--color-cmpt-input)' }}
                        />
                    </AdminFormField>

                    <AdminFormField label="状态" required>
                        <AdminFormSelect
                            rightSection={<IconChevronDown size={14} stroke={1.5} aria-hidden />}
                            data={[
                                { value: 'ACTIVE', label: '启用' },
                                { value: 'INACTIVE', label: '停用' },
                            ]}
                            value={formValues.status}
                            onChange={(value: string | null) => setFormValues((current) => ({ ...current, status: (value || 'ACTIVE') as SpaceStatus }))}
                            allowDeselect={false}
                            className="w-full"
                            styles={ADMIN_FORM_CONTROL_STYLES}
                        />
                    </AdminFormField>

                    <AdminFormField
                        label="空间管理员"
                        help={editingSpace ? '保存后，仅所选成员保留空间管理员身份。' : '可选择负责管理空间的成员，也可以创建后再添加。'}
                    >
                        <UserSelect
                            options={spaceAdminSelectOptions}
                            selectedIds={formValues.spaceAdminIds}
                            onSelectedIdsChange={(value) => setFormValues((current) => ({ ...current, spaceAdminIds: value }))}
                            onSearch={setSpaceAdminSearch}
                            placeholder="请选择空间管理员"
                            nothingFound={(isDefaultUsersLoading || isSearchUsersFetching || isSpaceDetailFetching) ? '正在加载用户…' : <EmptyState label="暂无可选用户" />}
                            withinPortal
                            zIndex={300}
                        />
                    </AdminFormField>
                </div>
            </AdminFormDialog>

            <DangerConfirmDialog
                open={Boolean(deleteTarget)}
                onOpenChange={(open) => {
                    if (!open) setDeleteTarget(null);
                }}
                title="删除空间"
                description={deleteTarget ? `确认删除「${deleteTarget.name}」？删除后不可恢复。` : ''}
                confirmText="删除"
                cancelText="取消"
                loading={deleteMutation.isPending}
                onConfirm={handleDelete}
                dataNodeId="304:12861"
            />
        </div>
    );
}
