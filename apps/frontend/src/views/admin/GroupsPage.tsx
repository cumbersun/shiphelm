import { ListPeopleCell } from '@/components/advanced-entity/ListPeopleCell';
import { ListBusinessLineCell } from '@/components/advanced-entity/ListBusinessLineCell';
import { ListTitleCell } from '@/components/advanced-entity/ListTitleCell';
import { RequirementListTimeCell } from '@/components/advanced-entity/RequirementListCells';
import { RequirementMultiValueCell } from '@/components/advanced-entity/RequirementMultiValueCell';
import { ManagementPrimaryAction } from '@/components/advanced-entity/ManagementPrimaryAction';
import { ManagementListPagination } from '@/components/advanced-entity/ManagementListPagination';
import tableStyles from '@/components/advanced-entity/ManagementTableHeader.module.css';
import {
  Alert as GateAlert,
  Avatar,
  Button,
  Input,
  Pagination,
  Textarea,
  showNotification,
} from '@gate/gate-ui';
import {
  CreateButton,
  DangerConfirmDialog,
  DataTable,
  DeleteButton,
  EditButton,
  SearchInput,
  type DataTableColumnDef,
} from '@/ui';
import { EmptyState } from '@/ui/EmptyState';
import { IconSearch, IconUser, IconUsers } from '@/ui/icons';
import {
  MANAGEMENT_LIST_CELL_CLASS_NAME,
  MANAGEMENT_LIST_OVERFLOW_CELL_CLASS_NAME,
  MANAGEMENT_LIST_SEARCH_INPUT_CLASS_NAME,
  MANAGEMENT_LIST_SEARCH_INPUT_STYLES,
} from '@/components/advanced-entity/managementListStyles';
import { useDeferredValue, useEffect, useMemo, useRef, useState } from 'react';
import { useDebounce } from 'ahooks';
import { useMediaQuery } from '@mantine/hooks';
import {
  type UserGroup,
  type UserGroupBusinessPermission,
  type UserGroupType,
  useAddUserGroupMemberMutation,
  useCreateUserGroupMutation,
  useDeleteUserGroupMutation,
  useUserGroupDetailQuery,
  usePatchUserGroupMutation,
  useRemoveUserGroupMemberMutation,
  useUserGroupMembersQuery,
  useUserGroupsQuery,
} from '@/api/userGroupApi';
import { useParentBusinessesQuery } from '@/api/parentBusinessApi';
import { BusinessLineMultiCascader } from '@/components/BusinessLineMultiCascader';
import {
  expandGroupBusinessBindingIds,
  formatGroupBusinessBindingLabel,
  groupBusinessCascaderOptions,
} from '@/views/admin/groupBusinessLines';
import { useUsersQuery } from '@/api/requirementApi';
import { useSpacesQuery } from '@/api/spaceApi';
import type { MemberOption } from '@/types/adminManagement';
import {
  formatGroupType,
  groupTypeOptionsForForm,
  isGroupTypeLocked,
} from './groupTypeOptions';
import { useSearchParams } from 'react-router-dom';
import {
  ADMIN_FORM_CONTROL_CLASS_NAME,
  ADMIN_FORM_SELECT_CLASS_NAMES,
  ADMIN_FORM_CONTROL_STYLES,
  ADMIN_FORM_FIELDS_CLASS_NAME,
  AdminFormDialog,
  AdminFormField,
  AdminFormSelect as Select,
} from './AdminFormDialog';

interface GroupFormValues {
  name: string;
  description?: string;
  groupType: UserGroupType;
  businessPermissionBusinessIds: string[];
  memberIds: string[];
}

const GROUP_DESCRIPTION_LIMIT = 140;
const INITIAL_FORM_VALUES: GroupFormValues = {
  name: '',
  description: '',
  groupType: 'NORMAL',
  businessPermissionBusinessIds: [],
  memberIds: [],
};

const USERS_PAGE_SIZE = 50;
const GROUPS_PAGE_SIZE = 100;

type GroupFormErrors = Partial<Record<'name' | 'description' | 'businessPermissionBusinessIds', string>>;
const MEMBER_ROW_CLASS =
  'flex min-h-[44px] items-center justify-between gap-2 rounded-[8px] bg-[var(--color-bg-primary)] px-2.5 py-1.5';
const MEMBER_PANEL_TITLE_CLASS =
  'text-[13px] font-semibold text-[var(--color-text-text-primary)]';
const MEMBER_PANEL_HINT_CLASS =
  'mt-1 text-[11px] text-[var(--color-text-text-secondary)]';
const MEMBER_COUNT_CLASS =
  'shrink-0 text-[12px] text-[var(--color-text-text-secondary)]';

function toMemberOption(user: {
  id: string;
  username: string;
  avatarUrl?: string;
  department?: string;
  roles?: Array<{ roleKey: string }>;
}): MemberOption {
  return {
    id: user.id,
    name: user.username,
    avatarUrl: user.avatarUrl?.trim() || undefined,
    department: user.department?.trim() || '未分配部门',
    title: user.roles?.[0]?.roleKey,
  };
}

function MemberAvatar({ member }: { member: MemberOption }) {
  return (
    <Avatar
      size={24}
      src={member.avatarUrl || null}
      name={member.name}
      alt={member.name}
      rounded
      autoContrast
    >
      {!member.avatarUrl ? member.name.slice(0, 1) || <IconUser size={14} stroke={1.5} /> : null}
    </Avatar>
  );
}

function MemberText({ member }: { member: MemberOption }) {
  return (
    <div className="min-w-0">
      <div className="truncate text-[12px] font-semibold leading-5 text-[var(--color-text-text-primary)]">
        {member.name}
      </div>
      <div className="truncate text-[11px] leading-4 text-[var(--color-text-text-secondary)]">
        {member.department}
        {member.title ? ` · ${member.title}` : ''}
      </div>
    </div>
  );
}

function MemberListItem({
  member,
  selected,
  onToggle,
}: {
  member: MemberOption;
  selected: boolean;
  onToggle: (member: MemberOption) => void;
}) {
  return (
    <div className={MEMBER_ROW_CLASS}>
      <div className="flex min-w-0 items-center gap-2">
        <MemberAvatar member={member} />
        <MemberText member={member} />
      </div>

      <Button
        type={selected ? 'secondary' : 'primary'}
        size="xs"
        h={28}
        px={10}
        radius={99}
        onClick={() => onToggle(member)}
      >
        {selected ? '移除' : '添加'}
      </Button>
    </div>
  );
}


function validateGroupForm(values: GroupFormValues): GroupFormErrors {
  const errors: GroupFormErrors = {};
  const name = values.name.trim();
  if (!name) errors.name = '请输入群组名称';
  else if (name.length > 128) errors.name = '群组名称最多 128 字符';
  if (!values.description?.trim()) errors.description = '请输入群组描述';
  if (!values.businessPermissionBusinessIds.some((id) => id.trim())) {
    errors.businessPermissionBusinessIds = '请至少绑定一个业务线';
  }
  return errors;
}

export function GroupsPage() {
  const [searchParams] = useSearchParams();
  const { data: spacesData, isLoading: isSpacesLoading } = useSpacesQuery({
    page: 1,
    pageSize: 100,
  });
  const spaces = spacesData?.list ?? [];
  const selectedSpaceId = searchParams.get('spaceId');
  const currentSpace =
    spaces.find((item) => item.id === selectedSpaceId) ?? spaces[0];
  const currentSpaceId = currentSpace?.id ?? selectedSpaceId ?? '';
  const {
    data: groupsData,
    isPending: isGroupsPending,
    isFetching: isGroupsFetching,
    isError: isGroupsError,
    error: groupsError,
    refetch: refetchGroups,
  } = useUserGroupsQuery({
    spaceId: currentSpaceId || undefined,
    page: 1,
    pageSize: GROUPS_PAGE_SIZE,
  });
  const createGroupMutation = useCreateUserGroupMutation();
  const patchGroupMutation = usePatchUserGroupMutation();
  const deleteGroupMutation = useDeleteUserGroupMutation();
  const addMemberMutation = useAddUserGroupMemberMutation();
  const removeMemberMutation = useRemoveUserGroupMemberMutation();
  const [searchValue, setSearchValue] = useState('');
  const [memberSearch, setMemberSearch] = useState('');
  const [memberPage, setMemberPage] = useState(1);
  const [selectedMemberCache, setSelectedMemberCache] = useState<MemberOption[]>([]);
  const [modalOpen, setModalOpen] = useState(false);
  const [editingGroup, setEditingGroup] = useState<UserGroup | null>(null);
  const [deleteTarget, setDeleteTarget] = useState<UserGroup | null>(null);
  const [formValues, setFormValues] = useState<GroupFormValues>(INITIAL_FORM_VALUES);
  const [formErrors, setFormErrors] = useState<GroupFormErrors>({});
  const [saveError, setSaveError] = useState('');
  const [saving, setSaving] = useState(false);
  const formInitialized = useRef(false);
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(20);
  const narrowViewport = useMediaQuery('(max-width: 768px)');

  const groups = groupsData?.list ?? [];
  const deferredSearchValue = useDeferredValue(
    searchValue.trim().toLowerCase(),
  );
  const debouncedMemberKeyword = useDebounce(memberSearch.trim(), {
    wait: 300,
  });
  const hasMemberKeyword = debouncedMemberKeyword.length > 0;
  const memberSearchPending = memberSearch.trim() !== debouncedMemberKeyword;
  const selectedMemberIds = formValues.memberIds;
  const {
    data: memberUsersData,
    isFetching: isMembersFetching,
    isError: isMembersError,
    refetch: refetchMembers,
  } = useUsersQuery(
    {
      status: 'ACTIVE',
      keyword: debouncedMemberKeyword || undefined,
      page: memberPage,
      pageSize: USERS_PAGE_SIZE,
    },
    { enabled: modalOpen && !memberSearchPending },
  );
  const memberTotal = memberUsersData?.total ?? 0;
  const { data: groupMembersData, isFetching: isGroupMembersFetching, refetch: refetchGroupMembers } =
    useUserGroupMembersQuery(
      editingGroup?.id,
      { page: 1, pageSize: GROUPS_PAGE_SIZE },
      { enabled: modalOpen && Boolean(editingGroup?.id) },
    );
  const { data: editingGroupDetail, isFetching: isGroupDetailFetching } = useUserGroupDetailQuery(editingGroup?.id, {
    enabled: modalOpen && Boolean(editingGroup?.id),
  });
  const {
    data: businessesData,
    isLoading: isBusinessesLoading,
    isError: isBusinessesError,
    refetch: refetchBusinesses,
  } = useParentBusinessesQuery(
    // 不传 pageSize 才返回全部；显式传 0 会被后端按默认每页 20 条处理。
    currentSpaceId ? { spaceId: currentSpaceId } : undefined,
    { enabled: Boolean(currentSpaceId) },
  );

  const memberOptions = useMemo(() => {
    return (memberUsersData?.list ?? []).map(toMemberOption);
  }, [memberUsersData?.list]);

  const memberMap = useMemo(() => {
    const map = new Map(memberOptions.map((item) => [item.id, item]));
    for (const member of selectedMemberCache) {
      map.set(member.id, member);
    }
    for (const member of groupMembersData?.list ?? []) {
      if (!map.has(member.userId)) {
        map.set(member.userId, {
          id: member.userId,
          name: member.username || member.userKey || member.userId,
          avatarUrl: member.avatarUrl || undefined,
          department: member.department?.trim() || '未分配部门',
        });
      }
    }
    return map;
  }, [groupMembersData?.list, memberOptions, selectedMemberCache]);

  const businessOptions = useMemo(
    () => groupBusinessCascaderOptions(businessesData?.list ?? []),
    [businessesData?.list],
  );

  const visibleGroups = useMemo(() => {
    if (!deferredSearchValue) return groups;
    return groups.filter((item) => {
      const businessNames = (item.businessPermissions ?? [])
        .map((binding) => formatGroupBusinessBindingLabel(binding))
        .join(' ');
      const haystack =
        `${item.name} ${item.description ?? ''} ${item.spaceName ?? ''} ${item.groupType} ${item.createdByName ?? ''} ${businessNames}`.toLowerCase();
      return haystack.includes(deferredSearchValue);
    });
  }, [deferredSearchValue, groups]);

  // 搜索条件变化回到第一页；删除导致总页数变少时停在最后一页。
  useEffect(() => { setPage(1); }, [deferredSearchValue]);
  const pageCount = Math.max(1, Math.ceil(visibleGroups.length / pageSize));
  const safePage = Math.min(page, pageCount);
  const pagedGroups = useMemo(
    () => visibleGroups.slice((safePage - 1) * pageSize, safePage * pageSize),
    [pageSize, safePage, visibleGroups],
  );

  const selectedMembers = useMemo(() => {
    return selectedMemberIds.map((memberId) => {
      const member = memberMap.get(memberId);
      if (member) return member;
      return {
        id: memberId,
        name: memberId,
        department: '未匹配到用户信息',
      } satisfies MemberOption;
    });
  }, [memberMap, selectedMemberIds]);

  const submitting =
    saving ||
    createGroupMutation.isPending ||
    patchGroupMutation.isPending ||
    addMemberMutation.isPending ||
    removeMemberMutation.isPending;

  const updateForm = (patch: Partial<GroupFormValues>) => {
    setFormValues((current) => ({ ...current, ...patch }));
    setFormErrors((current) => {
      const next = { ...current };
      for (const key of Object.keys(patch) as Array<keyof GroupFormValues>) {
        if (key in next) delete next[key as keyof GroupFormErrors];
      }
      return next;
    });
  };

  useEffect(() => {
    if (!modalOpen || !editingGroup) return;
    if (formInitialized.current || isGroupDetailFetching || isGroupMembersFetching
      || !editingGroupDetail || !groupMembersData || !businessesData || isBusinessesError
      || businessesData.total > businessesData.list.length) return;
    formInitialized.current = true;
    const detail = editingGroupDetail;
    setSelectedMemberCache(
      (groupMembersData?.list ?? []).map((item) => ({
        id: item.userId,
        name: item.username || item.userKey || item.userId,
        avatarUrl: item.avatarUrl || undefined,
        department: item.department?.trim() || '未分配部门',
      })),
    );
    setFormValues((current) => ({
      ...current,
      businessPermissionBusinessIds: expandGroupBusinessBindingIds(
        (detail.businessPermissions ?? []).map((item) => item.businessId),
        businessesData?.list ?? [],
      ),
      memberIds: (groupMembersData?.list ?? []).map((item) => item.userId),
    }));
  }, [businessesData, editingGroup, editingGroupDetail, groupMembersData, isBusinessesError, isGroupDetailFetching, isGroupMembersFetching, modalOpen]);

  const handleCreate = () => {
    formInitialized.current = false;
    setSaveError('');
    setEditingGroup(null);
    setMemberSearch('');
    setMemberPage(1);
    setSelectedMemberCache([]);
    setFormValues(INITIAL_FORM_VALUES);
    setFormErrors({});
    setModalOpen(true);
  };

  const handleEdit = (record: UserGroup) => {
    formInitialized.current = false;
    setSaveError('');
    setEditingGroup(record);
    setMemberSearch('');
    setMemberPage(1);
    setSelectedMemberCache([]);
    setFormValues({
      name: record.name,
      description: record.description ?? '',
      groupType: record.groupType,
      businessPermissionBusinessIds: expandGroupBusinessBindingIds(
        (record.businessPermissions ?? []).map((item) => item.businessId),
        businessesData?.list ?? [],
      ),
      memberIds: [],
    });
    setFormErrors({});
    setModalOpen(true);
  };

  const handleClose = () => {
    formInitialized.current = false;
    setSaveError('');
    setModalOpen(false);
    setEditingGroup(null);
    setMemberSearch('');
    setMemberPage(1);
    setSelectedMemberCache([]);
    setFormValues(INITIAL_FORM_VALUES);
    setFormErrors({});
  };

  const handleToggleMember = (memberOrId: MemberOption | string) => {
    if (submitting || (editingGroup && !formInitialized.current)) return;
    const memberId = typeof memberOrId === 'string' ? memberOrId : memberOrId.id;
    if (!selectedMemberIds.includes(memberId) && typeof memberOrId !== 'string') {
      setSelectedMemberCache((prev) => {
        const next = new Map(prev.map((item) => [item.id, item]));
        next.set(memberOrId.id, memberOrId);
        return Array.from(next.values());
      });
    }
    const nextIds = selectedMemberIds.includes(memberId)
      ? selectedMemberIds.filter((id) => id !== memberId)
      : [...selectedMemberIds, memberId];
    updateForm({ memberIds: nextIds });
  };

  const syncGroupMembers = async (
    userGroupId: string,
    nextMemberIds: string[],
    currentMemberIds: string[],
  ) => {
    const currentSet = new Set(currentMemberIds);
    const nextSet = new Set(nextMemberIds);
    const toAdd = nextMemberIds.filter((id) => !currentSet.has(id));
    const toRemove = currentMemberIds.filter((id) => !nextSet.has(id));

    const results = await Promise.allSettled([
      ...toAdd.map((userId) =>
        addMemberMutation.mutateAsync({ userGroupId, userId }),
      ),
      ...toRemove.map((userId) =>
        removeMemberMutation.mutateAsync({ userGroupId, userId }),
      ),
    ]);
    const failure = results.find((result) => result.status === 'rejected');
    if (failure?.status === 'rejected') throw failure.reason;
    return toAdd.length > 0 || toRemove.length > 0;
  };

  const handleSubmit = async () => {
    if (submitting) return;
    setSaveError('');
    if (isBusinessesError || !businessesData || businessesData.total > businessesData.list.length) {
      setFormErrors({ businessPermissionBusinessIds: '业务线未完整加载，请重新加载后再保存' });
      return;
    }
    if (editingGroup && !formInitialized.current) {
      setSaveError('群组资料或成员未完整加载，请关闭后重新打开再保存');
      return;
    }
    const values = {
      ...formValues,
      businessPermissionBusinessIds: expandGroupBusinessBindingIds(
        formValues.businessPermissionBusinessIds,
        businessesData?.list ?? [],
      ),
    };
    // 校验错误显示在字段下方，不用全局通知。
    const errors = validateGroupForm(values);
    if (Object.keys(errors).length > 0) {
      setFormErrors(errors);
      return;
    }
    setFormErrors({});
    const businessPermissionBusinessIds = Array.from(
      new Set(
        values.businessPermissionBusinessIds
          .map((id) => id.trim())
          .filter(Boolean),
      ),
    );
    const payload = {
      name: values.name.trim(),
      description: values.description?.trim() || undefined,
      groupType: values.groupType,
      businessPermissions: businessPermissionBusinessIds.map((businessId) => (
        { businessId } satisfies UserGroupBusinessPermission
      )),
    };
    const nextMemberIds = values.memberIds;
    let groupSaved = false;
    let membersSynced = false;
    setSaving(true);
    try {
      let userGroupId: string;
      let currentMemberIds: string[] = [];
      if (editingGroup) {
        // 重试前读取实际成员，避免重复提交上一次已成功的部分操作。
        const members = await refetchGroupMembers();
        if (members.isError || !members.data || members.data.total > members.data.list.length) {
          setSaveError('群组成员未完整加载，请稍后重试');
          return;
        }
        currentMemberIds = members.data.list.map((item) => item.userId);
        userGroupId = editingGroup.id;
        // 先完成业务线校验和保存，校验失败时不修改成员。
        await patchGroupMutation.mutateAsync({
          id: userGroupId,
          patch: payload,
        });
      } else {
        const created = await createGroupMutation.mutateAsync({
          ...payload,
          spaceId: currentSpaceId || undefined,
        });
        userGroupId = created.id;
        // 创建后的成员同步失败时，重试更新同一群组。
        formInitialized.current = true;
        setEditingGroup({ ...created, ...payload, spaceId: currentSpaceId });
      }
      groupSaved = true;
      const membersChanged = await syncGroupMembers(userGroupId, nextMemberIds, currentMemberIds);
      membersSynced = true;
      if (membersChanged) {
        // 最后 PATCH 生成完整成员的权限快照，不再重复写入和校验业务线。
        await patchGroupMutation.mutateAsync({ id: userGroupId, patch: { name: payload.name } });
      }
      showNotification({ type: 'success', message: editingGroup ? '群组更新成功' : '群组创建成功' });
    } catch {
      if (groupSaved) {
        setSaveError(membersSynced
          ? '群组资料、业务线和成员已保存，最终同步失败，请点击保存重试'
          : '群组资料和业务线已保存，成员未全部同步，请点击保存重试');
      }
      return;
    } finally {
      setSaving(false);
    }
    handleClose();
  };

  const handleDelete = async () => {
    if (!deleteTarget) return;
    try {
      await deleteGroupMutation.mutateAsync(deleteTarget.id);
    } catch {
      return;
    }
    showNotification({ type: 'success', message: '群组删除成功' });
    setDeleteTarget(null);
  };

  // 各列与需求/空间列表共用单元格：标题、人员、业务线、时间的字号、图标、空值和悬浮行为一致。
  const columns: DataTableColumnDef<UserGroup>[] = [
    {
      id: 'name',
      header: '群组名称',
      cell: ({ row }) => <ListTitleCell title={row.original.name} icon={<IconUsers size={16} stroke={1.5} aria-hidden />} />,
      meta: { width: 220, cellClassName: MANAGEMENT_LIST_CELL_CLASS_NAME },
    },
    {
      id: 'spaceName',
      header: '所属空间',
      cell: ({ row }) => (
        <span className="block min-w-0 truncate text-[13px] font-normal text-[var(--color-text-text-primary)]">
          {row.original.spaceName || currentSpace?.name || '系统级用户组'}
        </span>
      ),
      meta: { width: 120, ellipsis: true, cellClassName: MANAGEMENT_LIST_CELL_CLASS_NAME },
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
      id: 'groupType',
      header: '类型',
      cell: ({ row }) => (
        <RequirementMultiValueCell
          label="类型"
          tone="neutral"
          values={[{ id: row.original.groupType, label: formatGroupType(row.original.groupType) }]}
        />
      ),
      meta: { width: 110, cellClassName: MANAGEMENT_LIST_OVERFLOW_CELL_CLASS_NAME },
    },
    {
      id: 'businessPermissions',
      header: '绑定业务线',
      cell: ({ row }) => (
        <ListBusinessLineCell
          label="绑定业务线"
          values={(row.original.businessPermissions ?? []).map((binding) => ({
            id: binding.businessId,
            label: formatGroupBusinessBindingLabel(binding),
          }))}
        />
      ),
      meta: { width: 200, cellClassName: MANAGEMENT_LIST_OVERFLOW_CELL_CLASS_NAME },
    },
    {
      id: 'memberCount',
      header: '成员数',
      cell: ({ row }) => row.original.memberCount != null
        ? <span className="text-[13px] font-normal text-[var(--color-text-text-primary)]">{row.original.memberCount}</span>
        : <span className="text-[13px] font-normal text-[var(--color-text-text-tertiary)]">-</span>,
      meta: { width: 80, cellClassName: MANAGEMENT_LIST_CELL_CLASS_NAME },
    },
    {
      id: 'createdBy',
      header: '创建人',
      cell: ({ row }) => {
        const creatorName = row.original.createdByName || (row.original.createdBy ? '未知用户' : '');
        // 与需求列表人员列一致：可点击（悬停下划线），点击即打开编辑。
        return <ListPeopleCell readOnly={false} detailLabel="编辑群组" roleKey="创建人"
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
      cell: ({ row }) => (
        <div className="flex flex-nowrap items-center justify-end gap-1">
          <EditButton aria-label={`编辑 ${row.original.name}`} tooltip="编辑" onClick={() => handleEdit(row.original)} />
          <DeleteButton iconOnly aria-label={`删除 ${row.original.name}`} tooltip="删除" disabled={deleteGroupMutation.isPending} onClick={() => setDeleteTarget(row.original)} />
        </div>
      ),
      meta: {
        width: 88,
        align: 'right',
        headerAlign: 'right',
        sticky: 'right',
        stopRowClick: true,
        cellClassName: MANAGEMENT_LIST_OVERFLOW_CELL_CLASS_NAME,
      },
    },
  ];

  const groupTypeLocked = isGroupTypeLocked(editingGroup?.groupType);

  // 结构与需求管理一致：搜索 → 表格 → 底栏总数与分页；新建按钮在 Tab 行右侧。首屏骨架行，刷新保留现有数据。
  return (
    <div className={`flex min-h-0 min-w-0 flex-1 flex-col ${tableStyles.table}`}>
      <section className="flex min-h-0 min-w-0 flex-1 flex-col gap-3 overflow-hidden">
        <div className="flex shrink-0 items-center gap-3">
          <SearchInput
            iconVariant="management-list"
            size="xs"
            h={32}
            styles={MANAGEMENT_LIST_SEARCH_INPUT_STYLES}
            onClear={() => setSearchValue('')}
            value={searchValue}
            onChange={(event) => setSearchValue(event.target.value)}
            placeholder="搜索群组"
            aria-label="搜索群组"
            className={MANAGEMENT_LIST_SEARCH_INPUT_CLASS_NAME}
          />
          <ManagementPrimaryAction><CreateButton
            iconSize={14}
            size="xs"
            h={32}
            px={12}
            radius={99}
            onClick={handleCreate}
            disabled={isSpacesLoading || !currentSpaceId}
          >
            新建群组
          </CreateButton></ManagementPrimaryAction>
        </div>

        {isGroupsError && !groupsData ? (
          <GateAlert
            type="error"
            title="群组列表加载失败"
            rightSection={(
              <Button type="secondary" size="xs" loading={isGroupsFetching} onClick={() => void refetchGroups()}>
                重试
              </Button>
            )}
          >
            {groupsError instanceof Error ? groupsError.message : '请稍后重试'}
          </GateAlert>
        ) : (
          <DataTable
            data={pagedGroups}
            columns={columns}
            getRowId={(group) => group.id}
            loading={isGroupsPending}
            loadingVariant="skeleton"
            empty={<EmptyState label={deferredSearchValue ? '暂无匹配的群组' : '暂无群组'} />}
            onRowClick={({ row }) => handleEdit(row.original)}
            rowClassName={() => 'cursor-pointer'}
            minTableWidth={1288}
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
        <ManagementListPagination
          total={visibleGroups.length}
          unit="个群组"
          page={safePage}
          pageSize={pageSize}
          compact={narrowViewport}
          onPageChange={setPage}
          onPageSizeChange={(next) => { setPage(1); setPageSize(next); }}
        />
      </section>

      <AdminFormDialog
        open={modalOpen}
        title={editingGroup ? '编辑群组' : '新建群组'}
        width={960}
        submitText={editingGroup ? '保存' : '创建'}
        submitting={submitting}
        onClose={handleClose}
        onSubmit={() => void handleSubmit()}
      >
        <div className={ADMIN_FORM_FIELDS_CLASS_NAME}>
          {saveError && <GateAlert type="error" title="群组尚未全部保存">{saveError}</GateAlert>}
          <AdminFormField label="群组名称" required error={formErrors.name}>
            <Input
              maxLength={128}
              value={formValues.name}
              error={Boolean(formErrors.name)}
              aria-invalid={Boolean(formErrors.name) || undefined}
              onChange={(event) => updateForm({ name: event.currentTarget.value })}
              placeholder="请输入群组名称"
              className={ADMIN_FORM_CONTROL_CLASS_NAME}
              styles={ADMIN_FORM_CONTROL_STYLES}
            />
          </AdminFormField>

          <AdminFormField label="描述" required error={formErrors.description}>
            <Textarea
              minRows={3}
              autosize
              maxLength={GROUP_DESCRIPTION_LIMIT}
              value={formValues.description}
              error={Boolean(formErrors.description)}
              aria-invalid={Boolean(formErrors.description) || undefined}
              onChange={(event) => updateForm({ description: event.currentTarget.value })}
              placeholder="输入群组描述，帮助识别职责边界"
              className={ADMIN_FORM_CONTROL_CLASS_NAME}
              styles={ADMIN_FORM_CONTROL_STYLES}
            />
          </AdminFormField>

          <AdminFormField
            label="群组类型"
            required
            help={groupTypeLocked ? 'Owner 组由角色管理自动维护，群组类型不可修改。' : undefined}
          >
            <Select
              classNames={ADMIN_FORM_SELECT_CLASS_NAMES}
              data={groupTypeOptionsForForm(editingGroup?.groupType)}
              value={formValues.groupType}
              allowDeselect={false}
              onChange={(value: string | null) => { if (value) updateForm({ groupType: value as UserGroupType }); }}
              disabled={groupTypeLocked}
              className={ADMIN_FORM_CONTROL_CLASS_NAME}
              styles={ADMIN_FORM_CONTROL_STYLES}
            />
          </AdminFormField>

          <AdminFormField
            label="绑定业务线"
            required
            error={formErrors.businessPermissionBusinessIds}
            help={currentSpaceId ? '只能绑定启用中的最后一级。有下级时绑定具体下级，没有下级时绑定本级。保存时按当前列表全量更新。' : '未选择空间时不可绑定业务线。'}
          >
            <BusinessLineMultiCascader
              options={businessOptions}
              value={formValues.businessPermissionBusinessIds}
              onChange={(value) => updateForm({ businessPermissionBusinessIds: value ?? [] })}
              selectParentAsValue={false}
              selectParentChildren={false}
              disabled={!currentSpaceId || isBusinessesLoading}
              loading={isBusinessesLoading}
              searchable
              placeholder={
                !currentSpaceId
                  ? '请先选择空间'
                  : isBusinessesLoading
                    ? '业务线加载中...'
                    : '请选择业务线'
              }
              className={ADMIN_FORM_CONTROL_CLASS_NAME}
            />
            {(isBusinessesError || (businessesData && businessesData.total > businessesData.list.length)) && (
              <Button type="secondary" size="xs" onClick={() => void refetchBusinesses()}>重新加载业务线</Button>
            )}
          </AdminFormField>

          <AdminFormField label="群组成员" help="左侧搜索成员并加入群组，右侧展示当前已绑定成员。">
            <div className="grid gap-3 md:grid-cols-[1fr_1fr]">
              <div className="rounded-[12px] bg-[var(--color-bg-secondary)] p-3">
                <div className="flex items-center justify-between gap-3">
                  <div>
                    <div className={MEMBER_PANEL_TITLE_CLASS}>候选成员</div>
                    <div className={MEMBER_PANEL_HINT_CLASS}>支持按姓名、部门、角色搜索</div>
                  </div>
                  <span className={MEMBER_COUNT_CLASS}>
                    {memberSearchPending || isMembersFetching ? '正在加载…'
                      : isMembersError ? '加载失败'
                      : hasMemberKeyword ? `${memberTotal} 条结果` : `${memberTotal} 人`}
                  </span>
                </div>

                <Input
                  value={memberSearch}
                  onChange={(event) => {
                    setMemberSearch(event.currentTarget.value);
                    setMemberPage(1);
                  }}
                  leftSection={<IconSearch size={14} stroke={1.5} />}
                  placeholder="搜索用户和部门"
                  aria-label="搜索用户和部门"
                  className="mt-3 w-full"
                  styles={{ input: { borderRadius: 6, background: 'var(--color-bg-primary)' } }}
                />

                <div key={`${debouncedMemberKeyword}-${memberPage}`} className="mt-3 flex max-h-[360px] flex-col gap-2 overflow-y-auto pr-1">
                  {memberSearchPending || isMembersFetching ? (
                    <div role="status" className="py-8 text-center text-[12px] text-[var(--color-text-text-tertiary)]">
                      正在加载成员…
                    </div>
                  ) : isMembersError ? (
                    <GateAlert type="error" title="成员列表加载失败" rightSection={(
                      <Button type="secondary" size="xs" onClick={() => void refetchMembers()}>重试</Button>
                    )}>请稍后重试</GateAlert>
                  ) : memberOptions.length === 0 ? (
                    <EmptyState
                      label={hasMemberKeyword ? '没有匹配的成员' : '暂无可选成员'}
                      className="py-8"
                    />
                  ) : (
                    memberOptions.map((member) => (
                      <MemberListItem
                        key={member.id}
                        member={member}
                        selected={selectedMemberIds.includes(member.id)}
                        onToggle={handleToggleMember}
                      />
                    ))
                  )}
                </div>
                {memberTotal > USERS_PAGE_SIZE && !isMembersError && (
                  <nav aria-label="候选成员分页" className="mt-3 flex justify-center">
                    <Pagination
                      total={Math.ceil(memberTotal / USERS_PAGE_SIZE)}
                      value={memberPage}
                      onChange={setMemberPage}
                      disabled={isMembersFetching || memberSearchPending}
                      size={28}
                    />
                  </nav>
                )}
              </div>

              <div className="rounded-[12px] bg-[var(--color-bg-secondary)] p-3">
                <div className="flex items-center justify-between gap-3">
                  <div>
                    <div className={MEMBER_PANEL_TITLE_CLASS}>已选择成员</div>
                    <div className={MEMBER_PANEL_HINT_CLASS}>当前将同步绑定到该群组</div>
                  </div>
                  <span className={MEMBER_COUNT_CLASS}>已选择 {selectedMembers.length}</span>
                </div>

                <div className="mt-3 flex max-h-[414px] flex-col gap-2 overflow-y-auto pr-1">
                  {isGroupMembersFetching ? (
                    <div className="py-12 text-center text-[12px] text-[var(--color-text-text-tertiary)]">
                      正在加载已选成员…
                    </div>
                  ) : selectedMembers.length === 0 ? (
                    <EmptyState label="暂无已选成员" className="py-8" />
                  ) : (
                    selectedMembers.map((member) => (
                      <div key={member.id} className={MEMBER_ROW_CLASS}>
                        <div className="flex min-w-0 items-center gap-2">
                          <MemberAvatar member={member} />
                          <MemberText member={member} />
                        </div>

                        <Button
                          type="secondary"
                          size="xs"
                          h={28}
                          px={10}
                          radius={99}
                          onClick={() => handleToggleMember(member.id)}
                        >
                          移除
                        </Button>
                      </div>
                    ))
                  )}
                </div>
              </div>
            </div>
          </AdminFormField>
        </div>
      </AdminFormDialog>
      <DangerConfirmDialog
        open={Boolean(deleteTarget)}
        onOpenChange={(open) => {
          if (!open && !deleteGroupMutation.isPending) setDeleteTarget(null);
        }}
        title="删除群组"
        description={deleteTarget ? `确认删除「${deleteTarget.name}」？删除后不可恢复。` : ''}
        confirmText="删除"
        cancelText="取消"
        loading={deleteGroupMutation.isPending}
        onConfirm={() => void handleDelete()}
      />
    </div>
  );
}
