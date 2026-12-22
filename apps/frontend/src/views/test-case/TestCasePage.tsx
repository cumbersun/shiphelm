import { usePublishPageSnapshot } from '@/views/codrive-agent/context/pageSnapshot';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useNavigate, useSearchParams } from 'react-router-dom';
import { useDebounce } from 'ahooks';
import { Button, Input, Modal, Select, Tooltip, showNotification } from '@gate/gate-ui';
import tableStyles from '@/components/advanced-entity/ManagementTableHeader.module.css';
import {
    MANAGEMENT_DATA_TABLE_CLASS_NAME,
    MANAGEMENT_LIST_SEARCH_INPUT_CLASS_NAME,
    MANAGEMENT_LIST_SEARCH_INPUT_STYLES,
    MANAGEMENT_STICKY_ACTION_COLUMN_PADDING_CLASS_NAME,
    MANAGEMENT_TOOLBAR_BUTTON_CLASS_NAME,
    managementFilterSelectClassNames,
} from '@/components/advanced-entity/managementListStyles';
import { Form } from 'antd';
import { MANAGEMENT_FORM_CLASS_NAME, MANAGEMENT_FORM_GATE_CONTROL_CLASS_NAMES } from '@/components/advanced-entity/managementFormStyles';
import { FeedbackFormItem, RequiredFieldLabel } from '@/ui/FormFieldFeedback';
import { scrollToFirstFormError } from '@/utils/formScroll';
import { getApiErrorCode } from '@/utils/request';
import { ListPeopleCell } from '@/components/advanced-entity/ListPeopleCell';
import { ListTitleCell } from '@/components/advanced-entity/ListTitleCell';
import { ManagementFilterIcon } from '@/components/advanced-entity/ManagementToolbarIcons';
import { ManagementListPagination } from '@/components/advanced-entity/ManagementListPagination';
import { ManagementTabs } from '@/components/advanced-entity/ManagementTabs';
import styles from '@/views/project-space/ProjectSpaceManagementRenewal.module.css';
import {
    CreateButton,
    DangerConfirmDialog,
    DataTable,
    PageHeader,
    PopupMenu,
    SearchInput,
    Tag,
    type DataTableColumnDef,
} from '@/ui';
import { useListPagination } from '@/ui/useListPagination';
import { EmptyState } from '@/ui/EmptyState';
import { IconBuilding, IconDots, IconTrash, IconUpload } from '@/ui/icons';
import { useNavigationCapabilitiesQuery } from '@/api/globalNavigationApi';
import { useSpacesQuery } from '@/api/spaceApi';
import { useParentBusinessesQuery, type ParentBusiness } from '@/api/parentBusinessApi';
import { useAllUsersQuery } from '@/api/requirementApi';
import { readSelectedProjectSpaceId } from '@/store/selectedProjectSpaceId';
import {
    useCaseModulesQuery,
    useCaseSetsQuery,
    useDeleteCaseSetMutation,
    usePatchCaseSetMutation,
    type CaseCatalogType,
    type CaseSetItem,
    type CaseSetStatus,
} from '@/api/testCase';
import { CaseModuleTree } from './CaseModuleTree';
import { aggregateSubtreeSetCounts } from './caseModuleCounts';
import { CreateCaseSetDialog } from './CreateCaseSetDialog';

export interface BusinessOption {
    value: string;
    label: string;
}
import { CaseRecycleDrawer } from './CaseRecycleDrawer';
import { CaseMarkdownImportDialog } from './CaseMarkdownImportDialog';
import {
    CASE_CATALOG_TYPES,
    getBlockingOpLabel,
    getCaseErrorMessage,
    getCatalogTypeLabel,
    getReviewStatusLabel,
    getReviewStatusTag,
    getSetStatusLabel,
} from './enums';
import { formatCaseDateTime } from './format';

const PAGE_SIZE = 20;
/** 状态筛选项：界面上没有归档入口（后端 archive 接口没接按钮），「已归档」筛不出东西，先不列（2026-11-18）。 */
const SET_STATUS_OPTIONS: CaseSetStatus[] = ['DRAFT', 'ACTIVE'];
/** 页头放在左栏里（对齐消息中心）：44px 高、上 12px 内边距、透明底，左缘由 body 的 32px 内边距对齐。 */
const CASE_PAGE_HEADER_CLASS_NAME = '!h-11 !min-h-11 shrink-0 !bg-transparent !px-0 !pt-3 !pb-0';
/** 模块树计数聚合单页上限（空间×业务线×分类内的集合数，超出部分计数会偏小）。 */
const MODULE_COUNT_PAGE_SIZE = 500;

/** 列表筛选快照（sessionStorage）：进脑图再返回时还原模块选择与筛选（TC_M01_034）。 */
interface CaseListSnapshot {
    catalogType: CaseCatalogType;
    businessId: string;
    moduleId?: string;
    keyword: string;
    statusFilter: CaseSetStatus | '';
    /** 返回列表时恢复的分页页码（TC_M01_034）。 */
    page?: number;
}

function caseListSnapshotKey(spaceId: string): string {
    return `caseManagement.listState.${spaceId}`;
}

function readCaseListSnapshot(spaceId: string): CaseListSnapshot | null {
    if (!spaceId) return null;
    try {
        const raw = sessionStorage.getItem(caseListSnapshotKey(spaceId));
        return raw ? (JSON.parse(raw) as CaseListSnapshot) : null;
    } catch {
        return null;
    }
}

function writeCaseListSnapshot(spaceId: string, snapshot: CaseListSnapshot): void {
    if (!spaceId) return;
    try {
        sessionStorage.setItem(caseListSnapshotKey(spaceId), JSON.stringify(snapshot));
    } catch {
        // sessionStorage 不可用时静默跳过
    }
}

/** 业务线扁平选项：有启用子线时取子线（父/子 标签），否则取父线；按能力位 available_business_ids 裁剪。 */
export function buildBusinessOptions(businessLines: ParentBusiness[], availableBusinessIds: string[]): BusinessOption[] {
    const options: BusinessOption[] = [];
    for (const parent of businessLines) {
        if (parent.status !== 'ACTIVE') continue;
        const activeChildren = (parent.children ?? []).filter((child) => child.status === 'ACTIVE');
        if (activeChildren.length > 0) {
            for (const child of activeChildren) {
                options.push({ value: child.id, label: `${parent.name} / ${child.name}` });
            }
        } else {
            options.push({ value: parent.id, label: parent.name });
        }
    }
    if (availableBusinessIds.length === 0) return options;
    const allowed = new Set(availableBusinessIds);
    return options.filter((option) => allowed.has(option.value));
}

/** 用例管理列表页：tab（需求/基线）+ 左侧模块树 + 右侧用例集表格 + 新建/导入/回收站。 */
export function TestCasePage() {
    const { t } = useTranslation();
    const [searchParams] = useSearchParams();
    const navigate = useNavigate();
    // 对齐 BUG 管理（ProjectSpaceLayout）：store 里的 spaceId 即时可用，不等 /api/spaces
    // （平台既有 5s+ 慢接口）；空间列表仅在没有任何已选空间时作兜底。
    // 失效 spaceId 由服务端兜底（列表按 space 过滤自然为空）。
    const requestedSpaceId = searchParams.get('spaceId') ?? readSelectedProjectSpaceId();
    const { data: spacesData } = useSpacesQuery({ page: 1, pageSize: 100 }, !requestedSpaceId);
    const spaceId = requestedSpaceId || spacesData?.list?.[0]?.id || '';

    // 无参调用：与 Layout 共享同一份缓存（testCaseAccess 与空间无关）。
    const capabilitiesQuery = useNavigationCapabilitiesQuery();
    const testCaseAccess = capabilitiesQuery.data?.testCaseAccess;
    const availableBusinessIds = useMemo(() => testCaseAccess?.available_business_ids ?? [], [testCaseAccess]);

    // 初值从会话快照还原：脑图「返回列表」后保留模块选择与筛选（TC_M01_034）
    const [snapshot] = useState(() => readCaseListSnapshot(spaceId));
    const [catalogType, setCatalogType] = useState<CaseCatalogType>(snapshot?.catalogType ?? 'REQUIREMENT');
    const [businessId, setBusinessId] = useState(snapshot?.businessId ?? '');
    const [moduleId, setModuleId] = useState<string | undefined>(snapshot?.moduleId);
    const [keyword, setKeyword] = useState(snapshot?.keyword ?? '');
    const [statusFilter, setStatusFilter] = useState<CaseSetStatus | ''>(() => {
        // 旧快照可能还存着已下线的筛选值，不在选项里的回落「全部」
        const saved = snapshot?.statusFilter;
        return saved && SET_STATUS_OPTIONS.includes(saved) ? saved : '';
    });
    const [createOpen, setCreateOpen] = useState(false);
    const [importOpen, setImportOpen] = useState(false);
    const [recycleOpen, setRecycleOpen] = useState(false);
    const [deleteTarget, setDeleteTarget] = useState<CaseSetItem | null>(null);
    const [renameTarget, setRenameTarget] = useState<CaseSetItem | null>(null);
    const [renameForm] = Form.useForm<{ name: string }>();
    const [rowMenuSetId, setRowMenuSetId] = useState<string | null>(null);

    const businessesQuery = useParentBusinessesQuery({ spaceId, pageSize: 200 }, { enabled: Boolean(spaceId) });
    const businessOptions = useMemo(
        () => [
            { value: '', label: t('caseManagement.list.allBusinesses') },
            ...buildBusinessOptions(businessesQuery.data?.list ?? [], availableBusinessIds),
        ],
        [availableBusinessIds, businessesQuery.data?.list, t],
    );
    // 缺省「全部业务线」（与 BUG 列表一致）：列表请求不等业务线选项加载，可见范围由后端 scope 收敛。
    // 快照里记住的业务线在选项加载完之前先照用，不然头 2~3 秒会先按「全部业务线」拉一遍模块树与合计数再切回来。
    const businessOptionsReady = Boolean(businessesQuery.data) && capabilitiesQuery.data !== undefined;
    const effectiveBusinessId = businessOptionsReady
        ? (businessId && businessOptions.some((option) => option.value === businessId) ? businessId : '')
        : businessId;

    const debouncedKeyword = useDebounce(keyword.trim(), { wait: 300 });
    const paginationScope = `${spaceId}|${effectiveBusinessId}|${catalogType}|${moduleId ?? ''}|${debouncedKeyword}|${statusFilter}`;
    const setsQueryInput = {
        space_id: spaceId,
        business_id: effectiveBusinessId || undefined,
        catalog_type: catalogType,
        module_id: moduleId,
        keyword: debouncedKeyword || undefined,
        status: statusFilter || undefined,
    };
    const pagination = useListPagination(paginationScope, undefined, PAGE_SIZE);
    const setListArgs = { ...setsQueryInput, module_id: moduleId || undefined, page: pagination.page, page_size: pagination.pageSize };
    usePublishPageSnapshot({ filters: setListArgs, read: { tool: 'codrive.case_set.list', args: setListArgs } });
    const setsQuery = useCaseSetsQuery(
        { ...setsQueryInput, page: pagination.page, page_size: pagination.pageSize },
        Boolean(spaceId) && testCaseAccess?.enabled === true,
    );
    const total = setsQuery.data?.total ?? 0;
    const { syncTotal } = pagination;
    useEffect(() => {
        if (setsQuery.data) syncTotal(setsQuery.data.total);
    }, [setsQuery.data, syncTotal]);

    // 列表状态快照（含页码，TC_M01_034）：进脑图再返回时还原筛选与页码
    useEffect(() => {
        writeCaseListSnapshot(spaceId, { catalogType, businessId, moduleId, keyword, statusFilter, page: pagination.page });
    }, [spaceId, catalogType, businessId, moduleId, keyword, statusFilter, pagination.page]);

    // 返回列表时恢复上次页码：仅挂载时按快照回跳一次，筛选变化后由 scope 自然重置为第 1 页
    const pageRestoredRef = useRef(false);
    useEffect(() => {
        if (pageRestoredRef.current) return;
        pageRestoredRef.current = true;
        if (snapshot?.page && snapshot.page > 1) pagination.onChange(snapshot.page, pagination.pageSize);
    }, [snapshot, pagination]);

    const modulesQuery = useCaseModulesQuery(
        { space_id: spaceId, business_id: effectiveBusinessId || undefined, catalog_type: catalogType },
        Boolean(spaceId) && testCaseAccess?.enabled === true,
    );
    const moduleNameById = useMemo(() => {
        const map = new Map<string, string>();
        for (const module of modulesQuery.data ?? []) map.set(module.id, module.name);
        return map;
    }, [modulesQuery.data]);
    /** 模块名：列表没加载完前显示空（刷新页面时标题和模块列会闪一下 UUID），加载完仍查不到才回退到 id */
    const moduleLabel = useCallback(
        (id: string) => moduleNameById.get(id) ?? (modulesQuery.data ? id : ''),
        [moduleNameById, modulesQuery.data],
    );

    useEffect(() => {
        // 业务线/分类/空间变化后按新模块树校验选择：失效才清（保留快照还原的有效选择）
        if (moduleId && modulesQuery.data && !modulesQuery.data.some((module) => module.id === moduleId)) {
            setModuleId(undefined);
        }
    }, [moduleId, modulesQuery.data]);

    // 模块树计数（TC_M01_008/031）：模块接口无 count 字段，前端按当前（空间×业务线×分类）
    // 的集合列表聚合（单页 500 上限，超出时计数偏小；后端补 count 字段后可移除）。
    const moduleCountsQuery = useCaseSetsQuery(
        { space_id: spaceId, business_id: effectiveBusinessId || undefined, catalog_type: catalogType, page: 1, page_size: MODULE_COUNT_PAGE_SIZE },
        Boolean(spaceId) && testCaseAccess?.enabled === true,
    );
    // 父节点数 = 自身直挂 + 全部后代模块直挂之和（子树合计，TC_M01_008）
    const setCountByModuleId = useMemo(() => {
        if (!moduleCountsQuery.data) return undefined;
        const direct = new Map<string, number>();
        for (const item of moduleCountsQuery.data.items) {
            direct.set(item.module_id, (direct.get(item.module_id) ?? 0) + 1);
        }
        return aggregateSubtreeSetCounts(modulesQuery.data ?? [], direct);
    }, [moduleCountsQuery.data, modulesQuery.data]);
    const allSetCount = moduleCountsQuery.data?.total;

    const { data: allUsers } = useAllUsersQuery({ status: 'ACTIVE' }, { enabled: Boolean(spaceId) });
    const userById = useMemo(() => {
        const map = new Map<string, { name: string; avatarUrl?: string }>();
        for (const user of allUsers ?? []) {
            const name = user.username?.trim() || user.userKey?.trim() || user.id;
            map.set(user.id, { name, avatarUrl: user.avatarUrl || undefined });
            if (user.userId) map.set(user.userId, { name, avatarUrl: user.avatarUrl || undefined });
        }
        return map;
    }, [allUsers]);

    const deleteMutation = useDeleteCaseSetMutation();
    const handleDelete = async () => {
        if (!deleteTarget) return;
        try {
            await deleteMutation.mutateAsync(deleteTarget.id);
            showNotification({ type: 'success', message: t('caseManagement.list.deleteSuccess') });
            setDeleteTarget(null);
        } catch (error) {
            showNotification({ type: 'error', message: getCaseErrorMessage(error) });
        }
    };

    // 脑图里改根节点名会提示「集合名称请在列表页修改」，这里就是那个入口；带 base_version 乐观锁，重名由后端回建议名
    const patchMutation = usePatchCaseSetMutation();
    // 必填由表单规则校验（错误显示在字段下方）；重名由后端回建议名，报在名称字段下并提示
    const handleRename = async (values: { name: string }) => {
        if (!renameTarget) return;
        const name = values.name.trim();
        if (name === renameTarget.name) {
            setRenameTarget(null);
            return;
        }
        try {
            await patchMutation.mutateAsync({ id: renameTarget.id, patch: { name, base_version: renameTarget.version } });
            showNotification({ type: 'success', message: t('caseManagement.list.renameSuccess') });
            setRenameTarget(null);
        } catch (error) {
            const message = getCaseErrorMessage(error);
            if (getApiErrorCode(error) === 'CASE_NAME_DUPLICATE') renameForm.setFields([{ name: 'name', errors: [message] }]);
            showNotification({ type: 'error', message });
        }
    };

    // 集合脑图页地址：名称列链接、整行点击、复制链接共用
    const setHref = useCallback(
        (item: CaseSetItem) => `/test-cases/sets/${encodeURIComponent(item.id)}${spaceId ? `?spaceId=${encodeURIComponent(spaceId)}` : ''}`,
        [spaceId],
    );

    const columns = useMemo<DataTableColumnDef<CaseSetItem>[]>(() => [
        {
            id: 'name',
            header: t('caseManagement.list.colName'),
            cell: ({ row }) => (
                <span className="flex min-w-0 items-center gap-2">
                    {/* 与需求列表标题列同一组件：常规字重、不加下划线、悬停可复制链接；普通点击走路由，中键 / ⌘ 点击按链接新开 */}
                    <span className="min-w-0 flex-1">
                        <ListTitleCell
                            title={row.original.name}
                            href={setHref(row.original)}
                            entityLabel={t('caseManagement.list.entityLabel')}
                            onOpen={() => navigate(setHref(row.original))}
                        />
                    </span>
                    {row.original.blocking_op ? (
                        <Tag variant="status" tone="warning">{getBlockingOpLabel(row.original.blocking_op)}</Tag>
                    ) : null}
                    {row.original.status !== 'ACTIVE' ? (
                        <Tag variant="status" tone="muted">{getSetStatusLabel(row.original.status)}</Tag>
                    ) : null}
                </span>
            ),
            // 名称列固定在左、操作列固定在右：1600px 以下表格要横向滚动，点操作列时名称列不能被滚出视野
            meta: { minWidth: 220, ellipsis: true, sticky: 'left', cellClassName: 'bg-[var(--color-bg-card,var(--app-surface,#fff))]' },
        },
        {
            id: 'module',
            header: t('caseManagement.list.colModule'),
            cell: ({ row }) => (
                <span className="min-w-0 truncate text-[13px] leading-[18px] text-[var(--color-text-text-primary,var(--app-text))]">
                    {moduleLabel(row.original.module_id)}
                </span>
            ),
            meta: { width: 140, ellipsis: true },
        },
        {
            // 需求 Tab 显示关联需求（编号 > 标题 > id 兜底）；基线 Tab 无关联需求，改列业务线名
            id: 'requirement',
            header: catalogType === 'BASELINE' ? t('caseManagement.list.colBusiness') : t('caseManagement.list.colRequirement'),
            cell: ({ row }) => {
                const text = catalogType === 'BASELINE'
                    ? row.original.business_name || row.original.business_id
                    : row.original.requirement_no || row.original.requirement_title || row.original.requirement_id;
                return (
                    <span className="min-w-0 truncate text-[13px] leading-[18px] text-[var(--color-text-text-primary,var(--app-text))]" title={text || undefined}>
                        {text || t('caseManagement.common.none')}
                    </span>
                );
            },
            meta: { width: 150, ellipsis: true },
        },
        {
            id: 'caseCount',
            header: t('caseManagement.list.colCaseCount'),
            cell: ({ row }) => {
                const active = row.original.active_case_count;
                const total = row.original.total_case_count ?? active;
                // 有效 / 总数（总数含草稿与废弃，与脑图节点数一致，TC_M01_026）
                return (
                    <Tooltip label={t('caseManagement.list.caseCountTooltip', { active, total })} disabled={total <= active}>
                        <span className="text-[13px] tabular-nums text-[var(--color-text-text-primary,var(--app-text))]">
                            {total > active ? t('caseManagement.list.caseCountWithTotal', { active, total }) : active}
                        </span>
                    </Tooltip>
                );
            },
            meta: { width: 100 },
        },
        {
            id: 'owner',
            header: t('caseManagement.list.colOwner'),
            cell: ({ row }) => {
                const ownerId = row.original.owner_id;
                if (!ownerId) return <span className="text-[13px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">{t('caseManagement.common.none')}</span>;
                const owner = userById.get(ownerId);
                const name = owner?.name ?? row.original.owner_name ?? ownerId;
                // 与需求列表人员列同一组件（20px 头像 + 姓名）
                return (
                    <ListPeopleCell
                        items={[{ id: ownerId, name, avatarUrl: owner?.avatarUrl ?? null }]}
                        roleKey="owner"
                        readOnly
                        emptyText={t('caseManagement.common.none')}
                    />
                );
            },
            meta: { width: 130, ellipsis: true },
        },
        {
            id: 'reviewStatus',
            header: t('caseManagement.list.colReviewStatus'),
            cell: ({ row }) => {
                const style = getReviewStatusTag(row.original.effective_review_status);
                return <Tag variant={style.variant} tone={style.tone}>{getReviewStatusLabel(row.original.effective_review_status)}</Tag>;
            },
            meta: { width: 100 },
        },
        {
            id: 'unpublished',
            header: t('caseManagement.list.colUnpublished'),
            cell: ({ row }) => {
                if (row.original.markdown_version) {
                    // md 真源集合（§21）：无发布环节，版本即推送次数
                    return (
                        <span className="text-[13px] tabular-nums text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                            {t('caseManagement.markdown.versionBadge', { version: row.original.markdown_version })}
                        </span>
                    );
                }
                const unpublishedCount = Math.max(row.original.commit_seq - row.original.last_published_commit_seq, 0);
                return (
                    <span className="inline-flex items-center gap-2 text-[13px]">
                        <span className="tabular-nums text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                            {t('caseManagement.list.headVersion', { version: row.original.head_version })}
                        </span>
                        {row.original.has_unpublished_changes ? (
                            <span className="inline-flex items-center gap-1 text-[12px] text-[var(--color-function-warning,#f79009)]">
                                <span aria-hidden className="inline-block size-[6px] rounded-full bg-[var(--color-function-warning,#f79009)]" />
                                {t('caseManagement.list.unpublishedVersions', { count: Math.max(unpublishedCount, 1) })}
                            </span>
                        ) : null}
                    </span>
                );
            },
            meta: { width: 160 },
        },
        {
            id: 'updatedAt',
            header: t('caseManagement.list.colUpdatedAt'),
            cell: ({ row }) => (
                <span className="text-[13px] leading-[18px] text-[var(--color-text-text-primary,var(--app-text))]">
                    {formatCaseDateTime(row.original.updated_at)}
                </span>
            ),
            meta: { width: 150 },
        },
        {
            id: 'actions',
            header: t('caseManagement.list.colActions'),
            cell: ({ row }) => (
                <PopupMenu
                    open={rowMenuSetId === row.original.id}
                    onOpenChange={(open) => setRowMenuSetId(open ? row.original.id : null)}
                >
                    <PopupMenu.Trigger>
                        <button
                            type="button"
                            aria-label={t('caseManagement.list.colActions')}
                            className="flex size-[26px] cursor-pointer items-center justify-center rounded-[6px] border-0 bg-transparent p-0 text-[var(--color-text-text-secondary,var(--app-text-muted))] hover:bg-[var(--color-bg-secondary,rgba(0,0,0,0.05))]"
                        >
                            <IconDots size={16} stroke={1.5} aria-hidden />
                        </button>
                    </PopupMenu.Trigger>
                    <PopupMenu.Content
                        size="sm"
                        align="end"
                        menu={[{
                            key: 'rename',
                            label: t('caseManagement.list.renameAction'),
                            onClick: () => {
                                renameForm.resetFields();
                                renameForm.setFieldsValue({ name: row.original.name });
                                setRenameTarget(row.original);
                            },
                        }, {
                            key: 'delete',
                            label: t('caseManagement.list.deleteAction'),
                            onClick: () => setDeleteTarget(row.original),
                        }]}
                    />
                </PopupMenu>
            ),
            meta: { width: 72, align: 'right', headerAlign: 'right', stopRowClick: true, sticky: 'right', cellClassName: `bg-[var(--color-bg-card,var(--app-surface,#fff))] ${MANAGEMENT_STICKY_ACTION_COLUMN_PADDING_CLASS_NAME}` },
        },
    ], [catalogType, moduleLabel, navigate, renameForm, rowMenuSetId, setHref, t, userById]);

    const capabilitiesReady = !capabilitiesQuery.isLoading;
    const accessDenied = capabilitiesReady && testCaseAccess?.enabled !== true;

    return (
        <div className={`relative flex min-h-0 min-w-0 flex-1 flex-col ${styles.page} project-space-renewal-page`}>
            <div className={styles.surface}>
                <div className={`${styles.body} ${tableStyles.table}`}>
                    {accessDenied ? (
                        <>
                            <PageHeader title={t('caseManagement.nav')} showIcon={false} variant="management" className={CASE_PAGE_HEADER_CLASS_NAME} />
                            <div className="flex min-h-[320px] flex-1 items-center justify-center">
                                <EmptyState label={t('caseManagement.list.noPermission')} />
                            </div>
                        </>
                    ) : (
                        <div className="flex min-h-0 flex-1 gap-4">
                            {/* 左栏（对齐消息中心）：页头 → 分类页签 → 业务线筛选 + 新建模块 → 模块树；自己滚动不带动右栏。
                                页头放在左栏里，分界线从内容区顶边一直画到底边（负下边距吃掉 body 的底部内边距） */}
                            <aside className="-mb-[10px] flex w-[240px] shrink-0 flex-col gap-2 overflow-hidden border-y-0 border-l-0 border-r border-solid border-[var(--color-line-divider-strong,var(--app-border))] pb-[10px] pr-3">
                                <PageHeader title={t('caseManagement.nav')} showIcon={false} variant="management" className={CASE_PAGE_HEADER_CLASS_NAME} />
                                <ManagementTabs
                                    ariaLabel={t('caseManagement.nav')}
                                    items={CASE_CATALOG_TYPES.map((item) => ({ value: item, label: getCatalogTypeLabel(item) }))}
                                    value={catalogType}
                                    onChange={(value) => {
                                        if (value !== catalogType) {
                                            setCatalogType(value as CaseCatalogType);
                                            setModuleId(undefined);
                                        }
                                    }}
                                />
                                <div className="min-h-0 flex-1">
                                    <CaseModuleTree
                                        spaceId={spaceId}
                                        businessId={effectiveBusinessId || undefined}
                                        catalogType={catalogType}
                                        selectedModuleId={moduleId}
                                        onSelect={setModuleId}
                                        setCountByModuleId={setCountByModuleId}
                                        totalSetCount={allSetCount}
                                        businessOptions={businessOptions}
                                        headerSlot={(
                                            <Select
                                                data={businessOptions}
                                                value={effectiveBusinessId}
                                                onChange={(value: string | null) => {
                                                    setBusinessId(value ?? '');
                                                    setModuleId(undefined);
                                                }}
                                                placeholder={t('caseManagement.list.businessPlaceholder')}
                                                allowDeselect={false}
                                                // 与右侧「搜索用例集名称」同款：32px 胶囊、输入底色、左侧图标
                                                size="xs"
                                                h={32}
                                                classNames={managementFilterSelectClassNames(Boolean(effectiveBusinessId))}
                                                leftSection={<IconBuilding size={14} stroke={1.5} aria-hidden />}
                                                className="w-full"
                                            />
                                        )}
                                    />
                                </div>
                            </aside>
                            <section className="flex min-h-0 min-w-0 flex-1 flex-col gap-3 overflow-hidden">
                                {/* 当前选中模块标题（TC_M01_008 ③）：未选时为「全部模块」；右侧提示因无权限未显示的集合数。行高与左栏页头一致 */}
                                <div className="box-border flex h-11 shrink-0 items-center justify-between gap-2 pt-3">
                                    <div
                                        className="min-w-0 truncate text-[13px] font-semibold text-[var(--color-text-text-primary,var(--app-text))]"
                                        title={moduleId ? moduleLabel(moduleId) : t('caseManagement.tree.all')}
                                    >
                                        {moduleId ? moduleLabel(moduleId) : t('caseManagement.tree.all')}
                                    </div>
                                    {typeof setsQuery.data?.restricted_count === 'number' && setsQuery.data.restricted_count > 0 ? (
                                        <span className="shrink-0 text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">
                                            {t('caseManagement.list.restrictedCount', { count: setsQuery.data.restricted_count })}
                                        </span>
                                    ) : null}
                                </div>
                                {/* 工具栏与需求列表同一套：200px 搜索框 + 筛选胶囊靠左、4px 间距，动作按钮带 Tabler 图标靠右 */}
                                <div className="flex flex-wrap items-center gap-1">
                                    <SearchInput
                                        className={MANAGEMENT_LIST_SEARCH_INPUT_CLASS_NAME}
                                        styles={MANAGEMENT_LIST_SEARCH_INPUT_STYLES}
                                        iconVariant="management-list"
                                        size="xs"
                                        h={32}
                                        value={keyword}
                                        onChange={(event) => setKeyword(event.target.value)}
                                        onClear={() => setKeyword('')}
                                        placeholder={t('caseManagement.list.searchPlaceholder')}
                                        aria-label={t('caseManagement.list.searchPlaceholder')}
                                    />
                                    <Select
                                        data={[
                                            { value: '', label: t('caseManagement.list.statusAll') },
                                            ...SET_STATUS_OPTIONS.map((status) => ({ value: status, label: getSetStatusLabel(status) })),
                                        ]}
                                        value={statusFilter}
                                        onChange={(value: string | null) => setStatusFilter((value as CaseSetStatus) || '')}
                                        allowDeselect={false}
                                        size="xs"
                                        h={32}
                                        // 未筛选（全部状态）时按搜索框 placeholder 的字号字色展示，选了具体值才用正文色
                                        classNames={managementFilterSelectClassNames(statusFilter !== '')}
                                        leftSection={<ManagementFilterIcon />}
                                        className="w-[140px]"
                                    />
                                    <div className="ms-auto flex min-w-0 flex-wrap items-center gap-1">
                                        <Button
                                            type="secondary"
                                            size="xs"
                                            h={32}
                                            px={12}
                                            radius={99}
                                            leftSection={<IconTrash size={14} stroke={1.5} aria-hidden />}
                                            className={MANAGEMENT_TOOLBAR_BUTTON_CLASS_NAME}
                                            onClick={() => setRecycleOpen(true)}
                                        >
                                            {t('caseManagement.list.recycleButton')}
                                        </Button>
                                        {/* md 导入只会建需求用例集（后端写死分类，选中基线模块会报不匹配），基线 Tab 不给入口；基线集合走「新建」 */}
                                        {catalogType === 'REQUIREMENT' ? (
                                            <Button
                                                type="secondary"
                                                size="xs"
                                                h={32}
                                                px={12}
                                                radius={99}
                                                leftSection={<IconUpload size={14} stroke={1.5} aria-hidden />}
                                                className={MANAGEMENT_TOOLBAR_BUTTON_CLASS_NAME}
                                                onClick={() => setImportOpen(true)}
                                            >
                                                {t('caseManagement.list.importButton')}
                                            </Button>
                                        ) : null}
                                        <CreateButton className="self-center shrink-0" iconSize={14} size="xs" h={32} px={12} radius={99} onClick={() => setCreateOpen(true)}>
                                            {t('caseManagement.list.createButton')}
                                        </CreateButton>
                                    </div>
                                </div>
                                {setsQuery.isError ? (
                                    <div className="flex min-h-[240px] flex-1 items-center justify-center">
                                        <EmptyState label={getCaseErrorMessage(setsQuery.error)} />
                                    </div>
                                ) : (
                                    <>
                                        <DataTable
                                            data={setsQuery.data?.items ?? []}
                                            columns={columns}
                                            getRowId={(item) => item.id}
                                            loading={setsQuery.isFetching}
                                            loadingVariant="skeleton"
                                            empty={<EmptyState label={t('caseManagement.list.empty')} className="py-12" />}
                                            stickyHeader
                                            // 名称列无固定宽，固定列合计 1002px：不设表格 min-width 时窄屏下名称列会被
                                            // 压成 0 宽且点不到（TC_M01_024）。1220 = 固定列 + 名称列 218px 下限。
                                            minTableWidth={1220}
                                            bordered={false}
                                            // 与需求列表同一套表格几何：表头 32px / 行 44px / 单元格 8px 内边距；整行点击进脑图（操作列已 stopRowClick）
                                            tableClassName={MANAGEMENT_DATA_TABLE_CLASS_NAME}
                                            onRowClick={({ row }) => navigate(setHref(row.original))}
                                            // 表格在右栏内部滚动（表头 sticky），不带动左栏；分页固定在右栏底部
                                            className="flex min-h-0 flex-1 flex-col"
                                            bodyClassName="min-h-0 flex-1 !overflow-auto"
                                        />
                                        {/* 分页与需求列表同款（左总数、中页码、右每页条数）；总数为 0 时组件自行不渲染 */}
                                        <ManagementListPagination
                                            total={total}
                                            unit={t('caseManagement.list.paginationUnit')}
                                            page={pagination.page}
                                            pageSize={pagination.pageSize}
                                            onPageChange={(page) => pagination.onChange(page, pagination.pageSize)}
                                            onPageSizeChange={(size) => pagination.onChange(1, size)}
                                        />
                                    </>
                                )}
                            </section>
                        </div>
                    )}
                </div>
            </div>

            <CreateCaseSetDialog
                open={createOpen}
                onClose={() => setCreateOpen(false)}
                spaceId={spaceId}
                availableBusinessIds={availableBusinessIds}
                defaultCatalog={catalogType}
                defaultBusinessId={effectiveBusinessId || undefined}
                defaultModuleId={moduleId}
            />
            {/* 导入 = 用 md 建集合（§21；旧「导入到集合」向导隐藏入口、代码保留） */}
            <CaseMarkdownImportDialog
                open={importOpen}
                onClose={() => setImportOpen(false)}
                spaceId={spaceId}
                businessId={effectiveBusinessId || undefined}
                moduleId={moduleId}
                availableBusinessIds={availableBusinessIds}
            />
            <CaseRecycleDrawer open={recycleOpen} onOpenChange={setRecycleOpen} spaceId={spaceId} />
            <Form
                form={renameForm}
                name="caseSetRename"
                component={false}
                layout="vertical"
                requiredMark={false}
                onFinish={(values) => void handleRename(values)}
                onFinishFailed={(errorInfo) => scrollToFirstFormError(renameForm, errorInfo)}
            >
            <Modal
                opened={Boolean(renameTarget)}
                title={t('caseManagement.list.renameTitle')}
                onClose={() => setRenameTarget(null)}
                closeOnClickOutside={!patchMutation.isPending}
                closeOnEscape={!patchMutation.isPending}
                type="xs"
            >
                <div className={`${MANAGEMENT_FORM_CLASS_NAME} px-1 py-2`}>
                    <FeedbackFormItem
                        name="name"
                        label={<RequiredFieldLabel>{t('caseManagement.create.nameLabel')}</RequiredFieldLabel>}
                        rules={[{ required: true, whitespace: true, message: t('caseManagement.create.nameRequired') }]}
                        className="!mb-0"
                    >
                        <Input
                            size="md"
                            maxLength={120}
                            classNames={MANAGEMENT_FORM_GATE_CONTROL_CLASS_NAMES}
                            placeholder={t('caseManagement.create.namePlaceholder')}
                            className="w-full"
                        />
                    </FeedbackFormItem>
                </div>
                <Modal.Footer>
                    <div className="flex w-full justify-end gap-2">
                        <Button type="secondary" size="md" h={40} disabled={patchMutation.isPending} onClick={() => setRenameTarget(null)}>
                            {t('caseManagement.common.cancel')}
                        </Button>
                        <Button type="primary" size="md" h={40} loading={patchMutation.isPending} onClick={() => renameForm.submit()}>
                            {t('caseManagement.common.confirm')}
                        </Button>
                    </div>
                </Modal.Footer>
            </Modal>
            </Form>
            <DangerConfirmDialog
                open={Boolean(deleteTarget)}
                onOpenChange={(open) => {
                    if (!open) setDeleteTarget(null);
                }}
                title={t('caseManagement.list.deleteTitle')}
                description={deleteTarget
                    ? t('caseManagement.list.deleteDescriptionWithCount', {
                        name: deleteTarget.name,
                        count: deleteTarget.total_case_count ?? deleteTarget.active_case_count,
                    })
                    : ''}
                confirmText={t('caseManagement.list.deleteAction')}
                cancelText={t('caseManagement.common.cancel')}
                loading={deleteMutation.isPending}
                onConfirm={() => void handleDelete()}
            />
        </div>
    );
}
