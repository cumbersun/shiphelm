import { ManagementPrimaryAction } from '@/components/advanced-entity/ManagementPrimaryAction';
import { ListTitleCell } from '@/components/advanced-entity/ListTitleCell';
import { EntityPropertyValue } from '@/components/advanced-entity/EntityPropertyValue';
import { ManagementListPagination } from '@/components/advanced-entity/ManagementListPagination';
import tableStyles from '@/components/advanced-entity/ManagementTableHeader.module.css';
import {
    MANAGEMENT_LIST_CELL_CLASS_NAME,
    MANAGEMENT_LIST_OVERFLOW_CELL_CLASS_NAME,
    MANAGEMENT_LIST_SEARCH_INPUT_CLASS_NAME,
    MANAGEMENT_LIST_SEARCH_INPUT_STYLES,
} from '@/components/advanced-entity/managementListStyles';
import { useRolesQuery } from '@/api/rolesApi';
import { buildTemplatePreset, cloneTemplatePhases, TEMPLATE_PRESET_OPTIONS, templatePresetForSource } from './templatePresets';
import { useDeferredValue, useEffect, useMemo, useState, useRef, useLayoutEffect } from 'react';
import { useMediaQuery } from '@mantine/hooks';
import { Alert as GateAlert, Button, Input, Skeleton, Textarea, Tooltip, showNotification } from '@gate/gate-ui';
import { CreateButton, DangerConfirmDialog, DataTable, DeleteButton, EditButton, SearchInput, SectionLoading, Tag as CodriveTag, type DataTableColumnDef } from '@/ui';
import { EmptyState } from '@/ui/EmptyState';
import { IconArchive, IconChevronDown, IconChevronRight, IconCircleCheck, IconCircleDashed, IconTemplate } from '@/ui/icons';
import {
    ADMIN_FORM_SELECT_CLASS_NAMES,
    ADMIN_FORM_CONTROL_CLASS_NAME,
    ADMIN_FORM_CONTROL_STYLES,
    ADMIN_FORM_FIELDS_CLASS_NAME,
    AdminFormDialog,
    AdminFormField,
    AdminFormSelect as Select,
} from '@/views/admin/AdminFormDialog';
import type { TemplateSummary } from '@/api/requirementTemplateApi';
import { TemplateEditorView } from './TemplateEditorView';
import {
    useTemplatesQuery,
    useTemplateDetailQuery,
    useCreateTemplateMutation,
    useDeleteTemplateMutation,
} from '@/api/requirementTemplateApi';
import { MindMapView } from '@/views/requirement-lifecycle/MindMapView';
import type { WorkflowCardState } from '@/types/requirementWorkflow';
import type { TemplateDetail } from '@/api/requirementTemplateApi';
import { showErrorToast } from '@/utils/errorToast';
import { templateDetailVisibilityForMode } from './templateDetailVisibility';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';

const TEMPLATE_MANAGE_DENIED_TIP = '仅系统管理员可新建、编辑或删除模板';

// ─── Auto-scale wrapper ────────────────────────────────────────────────────────

type MindMapPhases = Array<[string, { title: string; phaseOrder: number; cards: { id: string; title: string; series?: string }[] }]>;

function ScaledMindMapView({ phases, cardStates }: { phases: MindMapPhases; cardStates: Record<string, WorkflowCardState> }) {
    const containerRef = useRef<HTMLDivElement>(null);
    const [contentScale, setContentScale] = useState(1);
    const [shouldMeasure, setShouldMeasure] = useState(true);

    useLayoutEffect(() => {
        // Reset zoom to 1 first so offsetWidth reads the natural content width, not scaled width
        setContentScale(1);
        setShouldMeasure(true);
    }, [phases]);

    // Fires synchronously before paint — no visible flash or animation
    useLayoutEffect(() => {
        if (!shouldMeasure || !containerRef.current) return;
        setShouldMeasure(false);
        // Query the innermost content element where zoom will be applied
        const minWMaxEl = containerRef.current.querySelector('.min-w-max') as HTMLElement | null;
        if (!minWMaxEl) return;
        const naturalContentWidth = minWMaxEl.offsetWidth;
        const PADDING = 40; // px-5 on each side inside MindMapView (20px * 2)
        const available = containerRef.current.clientWidth - PADDING;
        setContentScale(naturalContentWidth > available ? available / naturalContentWidth : 1);
    }, [shouldMeasure]);

    return (
        <div ref={containerRef} className="w-full">
            <MindMapView phases={phases} cardStates={cardStates} noBorder contentScale={contentScale} appearance="template-preview" />
        </div>
    );
}

// ─── Data transform ────────────────────────────────────────────────────────────

function buildMindMapData(template: TemplateDetail) {
    const phases = [...(template.phases ?? [])]
        .sort((a, b) => a.phaseOrder - b.phaseOrder)
        .map((phase) => {
            const cards = [...(phase.nodes ?? [])]
                .sort((a, b) => a.sortOrder - b.sortOrder)
                .map((node) => ({ id: node.nodeCode, title: node.title, series: node.series }));
            return [phase.phaseCode, { title: phase.phaseName, phaseOrder: phase.phaseOrder, cards }] as const;
        });

    const cardStates: Record<string, WorkflowCardState> = {};
    for (const phase of template.phases ?? []) {
        for (const node of phase.nodes ?? []) {
            cardStates[node.nodeCode] = {
                status: 'active',
                title: node.title,
                series: node.series as WorkflowCardState['series'],
                phaseCode: phase.phaseCode,
                phaseName: phase.phaseName,
                phaseOrder: phase.phaseOrder,
                sortOrder: node.sortOrder,
            };
        }
    }

    return { phases: phases as Array<[string, { title: string; phaseOrder: number; cards: { id: string; title: string; series?: string }[] }]>, cardStates };
}

// ─── Template detail panel ─────────────────────────────────────────────────────

function TemplateDetailPanel({ id }: { id: string }) {
    const { data, isLoading, isError, refetch } = useTemplateDetailQuery(id, templateDetailVisibilityForMode('preview'));

    if (isLoading) return <SectionLoading />;

    if (isError || !data) {
        return (
            <GateAlert
                type="error"
                title="模板详情加载失败"
                rightSection={<Button type="secondary" size="xs" onClick={() => void refetch()}>重试</Button>}
            >
                请稍后重试
            </GateAlert>
        );
    }

    if (!data.phases || data.phases.length === 0) return <EmptyState label="该模板暂无流程阶段" />;

    const { phases, cardStates } = buildMindMapData(data);

    return (
        <div className="flex flex-col gap-2 rounded-[12px] bg-[var(--color-bg-primary)] p-4" data-node-id="94:14676">
            {data.description && (
                <p className="text-[13px] text-[var(--color-text-text-secondary)]">{data.description}</p>
            )}
            <div className="text-[12px] font-medium leading-[1.3] text-[var(--color-text-text-secondary)]">流程预览</div>
            <ScaledMindMapView phases={phases} cardStates={cardStates} />
        </div>
    );
}

// ─── Skeletons ─────────────────────────────────────────────────────────────────

/** 模板编辑器首屏：顶部操作栏 + 画布区域占位。 */
function TemplateEditorSkeleton() {
    return (
        <div className="flex h-full min-h-0 flex-col gap-4" aria-busy="true" aria-label="模板加载中">
            <div className="flex items-center justify-between">
                <Skeleton h={28} w={240} />
                <Skeleton h={32} w={160} radius={99} />
            </div>
            <Skeleton h="100%" mih={320} radius={12} className="flex-1" />
        </div>
    );
}

// ─── Create template modal ─────────────────────────────────────────────────────

const CUSTOM_KEY = '__custom__';

interface BasicFormValues {
    name: string;
    templateKey: string;
    description?: string;
}

interface CreateTemplateModalProps {
    open: boolean;
    onClose: () => void;
    onCreated: (id: string) => void;
    templateList: TemplateSummary[];
}

type BasicFormErrors = Partial<Record<'name' | 'templateKey', string>>;

const INITIAL_BASIC_FORM_VALUES: BasicFormValues = { name: '', templateKey: '', description: '' };

function validateBasicForm(values: BasicFormValues): BasicFormErrors {
    const errors: BasicFormErrors = {};
    if (!values.name.trim()) errors.name = '请输入模板名称';
    if (!values.templateKey) errors.templateKey = '请输入模板标识';
    else if (!/^[a-z0-9_]+$/.test(values.templateKey)) errors.templateKey = '只允许小写字母、数字和下划线';
    return errors;
}

export function CreateTemplateModal({ open, onClose, onCreated, templateList }: CreateTemplateModalProps) {
    const [baseId, setBaseId] = useState<string>(CUSTOM_KEY);
    const [formValues, setFormValues] = useState<BasicFormValues>(INITIAL_BASIC_FORM_VALUES);
    const [formErrors, setFormErrors] = useState<BasicFormErrors>({});
    const { mutateAsync: createTemplate, isPending } = useCreateTemplateMutation();
    const isCustom = baseId === CUSTOM_KEY;
    const preset = templatePresetForSource(baseId);
    const { data: roles, isFetching: isRolesLoading } = useRolesQuery();

    useEffect(() => {
        if (!open) return;
        setBaseId(CUSTOM_KEY);
        setFormValues(INITIAL_BASIC_FORM_VALUES);
        setFormErrors({});
    }, [open]);

    const { data: baseDetail, isFetching: isBaseLoading } = useTemplateDetailQuery(
        isCustom || preset ? null : baseId,
        templateDetailVisibilityForMode('cloneSource'),
    );

    const updateForm = (patch: Partial<BasicFormValues>) => {
        setFormValues((current) => ({ ...current, ...patch }));
        setFormErrors((current) => {
            const next = { ...current };
            for (const key of Object.keys(patch)) delete next[key as keyof BasicFormErrors];
            return next;
        });
    };

    const handleOk = async () => {
        if (isPending) return;
        const values = formValues;
        // 校验错误显示在字段下方，不用全局通知。
        const errors = validateBasicForm(values);
        if (Object.keys(errors).length > 0) {
            setFormErrors(errors);
            return;
        }
        try {
            if (preset && (isRolesLoading || !roles)) throw new Error('角色信息尚未加载，请稍后重试');
            if (!isCustom && !preset && (isBaseLoading || !baseDetail)) throw new Error('源模板尚未加载，请稍后重试');
            const phases = preset ? buildTemplatePreset(preset, roles!)
                : isCustom ? [] : cloneTemplatePhases(baseDetail!);
            const { id } = await createTemplate({
                templateKey: values.templateKey,
                name: values.name,
                description: values.description || '',
                status: 'DRAFT',
                isDefault: false,
                phases,
            });
            showNotification({ type: 'success', message: '模板创建成功' });
            onClose();
            onCreated(id);
        } catch (err: unknown) {
            showErrorToast(err, '创建失败，请重试');
        }
    };

    const selectorOptions = [
        { value: CUSTOM_KEY, label: '自定义（空白模板）' },
        ...TEMPLATE_PRESET_OPTIONS,
        ...templateList.map((tpl) => ({ value: tpl.id, label: tpl.name })),
    ];

    return (
        <AdminFormDialog
            open={open}
            title="新增需求流程模板"
            width={480}
            submitText="创建"
            submitting={isPending}
            submitDisabled={isBaseLoading || (!!preset && isRolesLoading)}
            onClose={onClose}
            onSubmit={() => void handleOk()}
        >
            <div className={`${ADMIN_FORM_FIELDS_CLASS_NAME} pt-2`}>
                <AdminFormField
                    label="流程模板"
                    help={isCustom ? undefined : preset ? '自动生成节点、状态和默认任务规则，创建为草稿后可继续调整' : '将基于所选模板复制一份，创建后可在编辑器中自由调整'}
                >
                    <Select
                        classNames={ADMIN_FORM_SELECT_CLASS_NAMES}
                        value={baseId}
                        data={selectorOptions}
                        allowDeselect={false}
                        onChange={(value: string | null) => setBaseId(value ?? CUSTOM_KEY)}
                        className={ADMIN_FORM_CONTROL_CLASS_NAME}
                        styles={ADMIN_FORM_CONTROL_STYLES}
                    />
                </AdminFormField>
                <AdminFormField label="模板名称" required error={formErrors.name}>
                    <Input
                        value={formValues.name}
                        error={Boolean(formErrors.name)}
                        aria-invalid={Boolean(formErrors.name) || undefined}
                        onChange={(event) => updateForm({ name: event.currentTarget.value })}
                        placeholder="例：标准研发流程"
                        className={ADMIN_FORM_CONTROL_CLASS_NAME}
                        styles={ADMIN_FORM_CONTROL_STYLES}
                    />
                </AdminFormField>
                <AdminFormField label="模板标识" required error={formErrors.templateKey}>
                    <Input
                        value={formValues.templateKey}
                        error={Boolean(formErrors.templateKey)}
                        aria-invalid={Boolean(formErrors.templateKey) || undefined}
                        onChange={(event) => updateForm({ templateKey: event.currentTarget.value })}
                        placeholder="例：standard_dev_flow"
                        className={ADMIN_FORM_CONTROL_CLASS_NAME}
                        styles={ADMIN_FORM_CONTROL_STYLES}
                    />
                </AdminFormField>
                <AdminFormField label="描述">
                    <Textarea
                        value={formValues.description}
                        onChange={(event) => updateForm({ description: event.currentTarget.value })}
                        placeholder="可选，简要说明模板用途"
                        minRows={2}
                        autosize
                        className={ADMIN_FORM_CONTROL_CLASS_NAME}
                        styles={ADMIN_FORM_CONTROL_STYLES}
                    />
                </AdminFormField>
            </div>
        </AdminFormDialog>
    );
}

// ─── Editor wrapper (fetches detail then renders editor) ───────────────────────

function TemplateEditorLoader({ id, onBack }: { id: string; onBack: () => void }) {
    const { data, isLoading, isError } = useTemplateDetailQuery(id, templateDetailVisibilityForMode('editor'));

    if (isLoading) return <TemplateEditorSkeleton />;
    if (isError || !data) {
        return (
            <GateAlert
                type="error"
                title="模板加载失败"
                rightSection={<Button type="secondary" size="xs" onClick={onBack}>返回</Button>}
            >
                请返回列表后重试
            </GateAlert>
        );
    }
    return <TemplateEditorView template={data} onBack={onBack} />;
}

// ─── Page ──────────────────────────────────────────────────────────────────────

type DeleteTemplateTarget = Pick<TemplateSummary, 'id' | 'name' | 'status'>;

const TEMPLATE_STATUS_ORDER: Record<string, number> = { PUBLISHED: 0, DRAFT: 1 };

function TemplateStatusValue({ status }: { status: string }) {
    if (status === 'PUBLISHED') {
        return <EntityPropertyValue icon={<IconCircleCheck size={14} stroke={1.5} className="shrink-0 text-[var(--color-text-text-success,var(--app-success))]" aria-hidden />}>已发布</EntityPropertyValue>;
    }
    if (status === 'ARCHIVED') {
        return <EntityPropertyValue icon={<IconArchive size={14} stroke={1.5} className="shrink-0 text-[var(--color-text-text-tertiary)]" aria-hidden />}>已归档</EntityPropertyValue>;
    }
    return <EntityPropertyValue icon={<IconCircleDashed size={14} stroke={1.5} className="shrink-0 text-[var(--color-text-text-secondary)]" aria-hidden />}>草稿</EntityPropertyValue>;
}

export function ProjectSpaceTemplatesPage() {
    const canManageTemplates = useCurrentUserStore((s) => s.user?.is_super_admin === true);
    const { data: templates, isLoading, isFetching, isError, refetch } = useTemplatesQuery();
    const { mutate: deleteTemplate, isPending: isDeletingTemplate } = useDeleteTemplateMutation();
    const [expandedId, setExpandedId] = useState<string | null>(null);
    const [createModalOpen, setCreateModalOpen] = useState(false);
    const [editingId, setEditingId] = useState<string | null>(null);
    const [deleteTarget, setDeleteTarget] = useState<DeleteTemplateTarget | null>(null);
    const [searchValue, setSearchValue] = useState('');
    const [page, setPage] = useState(1);
    const [pageSize, setPageSize] = useState(20);
    const narrowViewport = useMediaQuery('(max-width: 768px)');
    const deferredSearchValue = useDeferredValue(searchValue.trim().toLowerCase());

    const templateList = useMemo(() => templates ?? [], [templates]);
    const visibleTemplates = useMemo(() => {
        const sorted = [...templateList].sort((a, b) => (TEMPLATE_STATUS_ORDER[a.status] ?? 2) - (TEMPLATE_STATUS_ORDER[b.status] ?? 2));
        if (!deferredSearchValue) return sorted;
        return sorted.filter((tpl) => `${tpl.name} ${tpl.templateKey ?? ''} ${tpl.description ?? ''}`.toLowerCase().includes(deferredSearchValue));
    }, [deferredSearchValue, templateList]);

    // 搜索条件变化回到第一页；删除导致总页数变少时停在最后一页。
    useEffect(() => { setPage(1); }, [deferredSearchValue]);
    const pageCount = Math.max(1, Math.ceil(visibleTemplates.length / pageSize));
    const safePage = Math.min(page, pageCount);
    const pagedTemplates = useMemo(
        () => visibleTemplates.slice((safePage - 1) * pageSize, safePage * pageSize),
        [pageSize, safePage, visibleTemplates],
    );

    // ── Editor view (replaces list) ──
    if (editingId) {
        return (
            <TemplateEditorLoader
                id={editingId}
                onBack={() => setEditingId(null)}
            />
        );
    }

    const handleDeleteTemplate = async () => {
        if (!deleteTarget) return;
        deleteTemplate(deleteTarget.id, {
            onSuccess: () => {
                showNotification({ type: 'success', message: '模板已删除' });
                setExpandedId(null);
                setDeleteTarget(null);
            },
            onError: (err: Error) => showErrorToast(err, '删除失败'),
        });
    };

    const toggleExpanded = (id: string) => setExpandedId((current) => (current === id ? null : id));

    // 各列与需求/空间列表共用单元格：标题、状态、操作的字号、图标、空值和悬浮行为一致；点击行展开流程预览。
    const columns: DataTableColumnDef<TemplateSummary>[] = [
        {
            id: 'name',
            header: '模板名称',
            cell: ({ row }) => {
                const tpl = row.original;
                const expanded = expandedId === tpl.id;
                return (
                    <div className="flex min-w-0 items-center gap-1">
                        <Button
                            type="text"
                            size="xs"
                            h={28}
                            w={28}
                            p={0}
                            radius={99}
                            aria-label={expanded ? `收起 ${tpl.name} 的流程预览` : `展开 ${tpl.name} 的流程预览`}
                            aria-expanded={expanded}
                            className="!shrink-0 !text-[var(--color-text-text-secondary)]"
                            onClick={(event) => {
                                event.stopPropagation();
                                toggleExpanded(tpl.id);
                            }}
                        >
                            {expanded ? <IconChevronDown size={14} stroke={1.5} /> : <IconChevronRight size={14} stroke={1.5} />}
                        </Button>
                        <ListTitleCell title={tpl.name} icon={<IconTemplate size={16} stroke={1.5} aria-hidden />} />
                        {tpl.isDefault ? <CodriveTag variant="priority" tone="p2" className="shrink-0">默认</CodriveTag> : null}
                    </div>
                );
            },
            meta: { width: 300, cellClassName: MANAGEMENT_LIST_OVERFLOW_CELL_CLASS_NAME },
        },
        {
            id: 'templateKey',
            header: '模板标识',
            cell: ({ row }) => row.original.templateKey
                ? <span className="block min-w-0 truncate text-[13px] font-normal text-[var(--color-text-text-primary)]">{row.original.templateKey}</span>
                : <span className="text-[13px] font-normal text-[var(--color-text-text-tertiary)]">-</span>,
            meta: { width: 200, ellipsis: true, cellClassName: MANAGEMENT_LIST_CELL_CLASS_NAME },
        },
        {
            id: 'description',
            header: '描述',
            cell: ({ row }) => row.original.description
                ? <span className="block min-w-0 truncate text-[13px] font-normal text-[var(--color-text-text-primary)]">{row.original.description}</span>
                : <span className="text-[13px] font-normal text-[var(--color-text-text-tertiary)]">-</span>,
            meta: { minWidth: 200, ellipsis: true, cellClassName: MANAGEMENT_LIST_CELL_CLASS_NAME },
        },
        {
            id: 'version',
            header: '版本',
            cell: ({ row }) => row.original.version
                ? <span className="text-[13px] font-normal text-[var(--color-text-text-primary)]">v{row.original.version}</span>
                : <span className="text-[13px] font-normal text-[var(--color-text-text-tertiary)]">-</span>,
            meta: { width: 80, cellClassName: MANAGEMENT_LIST_CELL_CLASS_NAME },
        },
        {
            id: 'status',
            header: '状态',
            cell: ({ row }) => <TemplateStatusValue status={row.original.status} />,
            meta: { width: 100, cellClassName: MANAGEMENT_LIST_CELL_CLASS_NAME },
        },
        {
            id: 'actions',
            header: '操作',
            cell: ({ row }) => {
                const tpl = row.original;
                const deleteDisabled = !canManageTemplates || tpl.status === 'PUBLISHED';
                const deleteTooltip = !canManageTemplates
                    ? TEMPLATE_MANAGE_DENIED_TIP
                    : tpl.status === 'PUBLISHED' ? '已发布的模板不允许删除' : '删除';
                return (
                    <div className="flex flex-nowrap items-center justify-end gap-1">
                        <EditButton
                            aria-label={`编辑${tpl.name}`}
                            tooltip={canManageTemplates ? '编辑' : TEMPLATE_MANAGE_DENIED_TIP}
                            disabled={!canManageTemplates}
                            onClick={() => setEditingId(tpl.id)}
                        />
                        <DeleteButton
                            iconOnly
                            aria-label={`删除${tpl.name}`}
                            tooltip={deleteTooltip}
                            disabled={deleteDisabled}
                            onClick={() => setDeleteTarget(tpl)}
                        />
                    </div>
                );
            },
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
                        placeholder="搜索模板名称 / 标识"
                        aria-label="搜索模板名称、标识或描述"
                        className={MANAGEMENT_LIST_SEARCH_INPUT_CLASS_NAME}
                    />
                    <ManagementPrimaryAction><Tooltip label={TEMPLATE_MANAGE_DENIED_TIP} disabled={canManageTemplates}>
                        <span className="inline-flex">
                            <CreateButton iconSize={14} size="xs" h={32} px={12} radius={99} disabled={!canManageTemplates} onClick={() => setCreateModalOpen(true)}>
                                新建模板
                            </CreateButton>
                        </span>
                    </Tooltip></ManagementPrimaryAction>
                </div>

                {isError && !templates ? (
                    <GateAlert
                        type="error"
                        title="模板列表加载失败"
                        rightSection={<Button type="secondary" size="xs" loading={isFetching} onClick={() => void refetch()}>重试</Button>}
                    >
                        请稍后重试
                    </GateAlert>
                ) : (
                    <DataTable
                        data={pagedTemplates}
                        columns={columns}
                        getRowId={(tpl) => tpl.id}
                        loading={isLoading}
                        loadingVariant="skeleton"
                        empty={<EmptyState label={deferredSearchValue ? '暂无匹配的模板' : '暂无需求流程模板'} />}
                        onRowClick={({ row }) => toggleExpanded(row.original.id)}
                        rowClassName={() => 'cursor-pointer'}
                        expandable={{
                            hideExpandColumn: true,
                            expanded: expandedId ? { [expandedId]: true } : {},
                            onExpandedChange: () => undefined,
                            renderExpanded: (row) => (
                                // 预览区沿用原卡片的浅底，与表格行区分。
                                <div className="mb-2 rounded-[8px] bg-[var(--color-bg-secondary)] p-2">
                                    <TemplateDetailPanel id={row.original.id} />
                                </div>
                            ),
                        }}
                        minTableWidth={968}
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
                    total={visibleTemplates.length}
                    unit="个模板"
                    page={safePage}
                    pageSize={pageSize}
                    compact={narrowViewport}
                    onPageChange={setPage}
                    onPageSizeChange={(next) => { setPage(1); setPageSize(next); }}
                />
            </section>

            <CreateTemplateModal open={createModalOpen} onClose={() => setCreateModalOpen(false)} onCreated={(id) => { setCreateModalOpen(false); setEditingId(id); }} templateList={templateList} />
            <DangerConfirmDialog
                open={Boolean(deleteTarget)}
                onOpenChange={(open) => {
                    if (!open && !isDeletingTemplate) setDeleteTarget(null);
                }}
                title="删除模板"
                description={deleteTarget ? `确认删除「${deleteTarget.name}」？删除后该模板不会再出现在创建需求模板选项中。` : ''}
                confirmText="删除"
                cancelText="取消"
                loading={isDeletingTemplate}
                onConfirm={handleDeleteTemplate}
            />
        </div>
    );
}
