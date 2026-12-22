import { RequirementListTimeCell } from '@/components/advanced-entity/RequirementListCells';
import { ManagementPrimaryAction } from '@/components/advanced-entity/ManagementPrimaryAction';
import { ListTitleCell } from '@/components/advanced-entity/ListTitleCell';
import { RequirementMultiValueCell } from '@/components/advanced-entity/RequirementMultiValueCell';
import { EntityPropertyValue } from '@/components/advanced-entity/EntityPropertyValue';
import { Alert as GateAlert, Button, Input, Textarea, showNotification } from '@gate/gate-ui';
import tableStyles from '@/components/advanced-entity/ManagementTableHeader.module.css';
import { useDeferredValue, useEffect, useMemo, useState } from 'react';
import { useSearchParams } from 'react-router-dom';
import {
    fetchBusinessDeleteConflictCounts,
    type BusinessIterationMode,
    type BusinessChild,
    type BusinessStatus,
    type ParentBusiness,
    useCreateParentBusinessMutation,
    useDeleteParentBusinessMutation,
    useEnsureBusinessNexusWikiMutation,
    useConfigurableParentBusinessesQuery,
    usePatchParentBusinessMutation,
} from '@/api/parentBusinessApi';
import {
    fetchBusinessModuleDeleteConflictCounts,
    getBusinessModuleDeleteConflictCounts,
    type BusinessModule,
    type BusinessModuleStatus,
    useCreateBusinessModuleMutation,
    useDeleteBusinessModuleMutation,
    usePatchBusinessModuleMutation,
} from '@/api/businessModuleApi';
import { useSpacesQuery } from '@/api/spaceApi';
import { BusinessRepositoryModal } from './BusinessRepositoryModal';
import { CreateButton, DangerConfirmDialog, DataTable, DeleteButton, EditButton, ROW_TEXT_ACTION_BUTTON_PROPS, SearchInput, Tag, type DataTableColumnDef } from '@/ui';
import { EmptyState } from '@/ui/EmptyState';
import { IconChevronDown, IconChevronRight, IconCircleCheck, IconCircleMinus, IconSitemap } from '@/ui/icons';
import {
    MANAGEMENT_LIST_CELL_CLASS_NAME,
    MANAGEMENT_LIST_OVERFLOW_CELL_CLASS_NAME,
    MANAGEMENT_LIST_SEARCH_INPUT_CLASS_NAME,
    MANAGEMENT_LIST_SEARCH_INPUT_STYLES,
} from '@/components/advanced-entity/managementListStyles';
import {
    ADMIN_FORM_SELECT_CLASS_NAMES,
    ADMIN_FORM_CONTROL_CLASS_NAME,
    ADMIN_FORM_CONTROL_STYLES,
    ADMIN_FORM_FIELDS_CLASS_NAME,
    AdminFormDialog,
    AdminFormField,
    AdminFormSelect as Select,
} from './AdminFormDialog';

interface BusinessLineFormValues {
    name: string;
    description?: string;
    iterationType: BusinessIterationMode;
    status: BusinessStatus;
}

type BusinessLineModalContext =
    | { mode: 'create-parent' }
    | { mode: 'create-child'; parent: ParentBusiness }
    | { mode: 'edit-parent'; record: ParentBusiness }
    | { mode: 'edit-child'; parent: ParentBusiness; record: BusinessChild };

interface BusinessModuleFormValues {
    name: string;
    description?: string;
    status: BusinessModuleStatus;
    businessId: string;
}


type BusinessLineFormErrors = Partial<Record<'name', string>>;
type BusinessModuleFormErrors = Partial<Record<'name' | 'businessId', string>>;

// 缩进需大于「展开位 + 半个图标」，子级展开按钮才不会压在父级图标下的连接线上。
const TREE_INDENT_SIZE = 40;
const TREE_EXPAND_SLOT_SIZE = 28;
const TREE_NODE_ICON_SIZE = 16;
/** 与管理列表行高一致；首个子级的竖线向上补到父级图标下沿。 */
const TREE_ROW_HEIGHT = 44;

type TreeGuide = { level: number; isFirst: boolean; isLast: boolean; hasChildren: boolean; ancestorContinues: boolean[] };

/** 为每行算出层级、是否同级最后一项，以及各祖先层是否还有后续兄弟（决定竖线是否贯穿）。 */
function buildTreeGuides(rows: BusinessLineTreeRow[]) {
    const guides = new Map<string, TreeGuide>();
    const walk = (items: BusinessLineTreeRow[], level: number, ancestorContinues: boolean[]) => {
        items.forEach((row, index) => {
            const isLast = index === items.length - 1;
            guides.set(row.key, { level, isFirst: index === 0, isLast, hasChildren: Boolean(row.children?.length), ancestorContinues });
            if (row.children?.length) walk(row.children, level + 1, level === 0 ? [] : [...ancestorContinues, !isLast]);
        });
    };
    walk(rows, 0, []);
    return guides;
}

function TreeGuideLines({ guide }: { guide?: TreeGuide }) {
    if (!guide || guide.level === 0) return null;
    // 竖线对齐父级节点图标中心（展开位之后），坐标以名称单元格内容区为原点。
    const lineX = (depth: number) => depth * TREE_INDENT_SIZE + TREE_EXPAND_SLOT_SIZE + TREE_NODE_ICON_SIZE / 2;
    const ownX = lineX(guide.level - 1);
    const rowStart = guide.level * TREE_INDENT_SIZE;
    // 有下级时横线止于展开按钮左侧，否则延伸到图标前。
    const branchEnd = guide.hasChildren ? rowStart : rowStart + TREE_EXPAND_SLOT_SIZE - 4;
    const lineClass = 'pointer-events-none absolute bg-[var(--color-line-border-strong)]';
    return (
        <>
            {guide.ancestorContinues.map((continues, depth) => continues ? (
                <span key={depth} aria-hidden className={`${lineClass} inset-y-0 w-px`} style={{ left: lineX(depth) }} />
            ) : null)}
            {/* 首个子级向上延伸到父级图标下方，避免与父级之间留空。 */}
            <span aria-hidden className={`${lineClass} w-px`} style={{ left: ownX, top: guide.isFirst ? -(TREE_ROW_HEIGHT - TREE_NODE_ICON_SIZE) / 2 : 0, bottom: guide.isLast ? '50%' : 0 }} />
            <span aria-hidden className={`${lineClass} top-1/2 h-px`} style={{ left: ownX, width: branchEnd - ownX }} />
        </>
    );
}

interface BusinessLineTreeRow {
    key: string;
    id: string;
    nodeType: 'parent' | 'child' | 'module';
    name: string;
    description?: string;
    status: BusinessStatus | BusinessModuleStatus;
    updatedAt?: number;
    iterationType?: BusinessIterationMode | null;
    ownerBusiness: ParentBusiness | BusinessChild;
    parent?: ParentBusiness;
    module?: BusinessModule;
    childCount?: number;
    moduleCount?: number;
    children?: BusinessLineTreeRow[];
}

type BusinessModuleModalContext =
    | { mode: 'create'; business: ParentBusiness | BusinessChild; parent?: ParentBusiness }
    | { mode: 'edit'; business: ParentBusiness | BusinessChild; parent?: ParentBusiness; module: BusinessModule };

function filterBusinessLineTree(rows: BusinessLineTreeRow[], query: string): BusinessLineTreeRow[] {
    if (!query) return rows;
    return rows.flatMap((row) => {
        if (row.name.toLowerCase().includes(query)) return [row];
        const children = filterBusinessLineTree(row.children ?? [], query);
        return children.length > 0 ? [{ ...row, children }] : [];
    });
}

function expandedBusinessLineTreeKeys(rows: BusinessLineTreeRow[]): string[] {
    return rows.flatMap((row) => {
        if (!row.children?.length) return [];
        return [row.key, ...expandedBusinessLineTreeKeys(row.children)];
    });
}

/** 按展开状态把树压平成表格行，层级与连接线由名称列自己绘制。 */
function flattenBusinessLineTree(rows: BusinessLineTreeRow[], expandedKeys: ReadonlySet<string>): BusinessLineTreeRow[] {
    return rows.flatMap((row) => [
        row,
        ...(row.children?.length && expandedKeys.has(row.key) ? flattenBusinessLineTree(row.children, expandedKeys) : []),
    ]);
}

const INITIAL_FORM_VALUES: BusinessLineFormValues = {
    name: '',
    description: '',
    iterationType: 'week',
    status: 'ACTIVE',
};
const INITIAL_MODULE_FORM_VALUES: BusinessModuleFormValues = {
    name: '',
    description: '',
    status: 'ACTIVE',
    businessId: '',
};
const ITERATION_TYPE_LABELS: Record<BusinessIterationMode, string> = {
    none: '不启用迭代',
    week: '单周迭代',
    biweek: '双周迭代',
};
const STATUS_OPTIONS = [
    { value: 'ACTIVE', label: '启用' },
    { value: 'INACTIVE', label: '停用' },
];
const ITERATION_TYPE_OPTIONS = (Object.keys(ITERATION_TYPE_LABELS) as BusinessIterationMode[])
    .map((value) => ({ value, label: ITERATION_TYPE_LABELS[value] }));
const EMPTY_CELL = <span className="text-[13px] font-normal text-[var(--color-text-text-tertiary)]">-</span>;
const notifySuccess = (content: string) => showNotification({ type: 'success', message: content });
const notifyError = (content: string) => showNotification({ type: 'error', message: content });

function validateBusinessLineForm(values: BusinessLineFormValues): BusinessLineFormErrors {
    const name = values.name.trim();
    if (!name) return { name: '请输入业务线名称' };
    if (name.length > 128) return { name: '业务线名称最多 128 字符' };
    return {};
}

function validateModuleForm(values: BusinessModuleFormValues): BusinessModuleFormErrors {
    const errors: BusinessModuleFormErrors = {};
    const name = values.name.trim();
    if (!values.businessId) errors.businessId = '请选择所属业务线';
    if (!name) errors.name = '请填写模块名称';
    else if (name.length > 40) errors.name = '模块名称最多 40 字符';
    return errors;
}

export function BusinessLinesPage({ repositoryOnly = false }: { repositoryOnly?: boolean } = {}) {
    const [searchParams] = useSearchParams();
    const { data: spacesData, isLoading: isSpacesLoading } = useSpacesQuery({ page: 1, pageSize: 100 });
    const createMutation = useCreateParentBusinessMutation();
    const patchMutation = usePatchParentBusinessMutation();
    const deleteMutation = useDeleteParentBusinessMutation();
    const createModuleMutation = useCreateBusinessModuleMutation();
    const patchModuleMutation = usePatchBusinessModuleMutation();
    const deleteModuleMutation = useDeleteBusinessModuleMutation();
    const [searchValue, setSearchValue] = useState('');
    const [modalContext, setModalContext] = useState<BusinessLineModalContext | null>(null);
    const [formValues, setFormValues] = useState<BusinessLineFormValues>(INITIAL_FORM_VALUES);
    const [formErrors, setFormErrors] = useState<BusinessLineFormErrors>({});
    const [moduleModalContext, setModuleModalContext] = useState<BusinessModuleModalContext | null>(null);
    const [moduleFormValues, setModuleFormValues] = useState<BusinessModuleFormValues>(INITIAL_MODULE_FORM_VALUES);
    const [moduleFormErrors, setModuleFormErrors] = useState<BusinessModuleFormErrors>({});
    const [expandedRowKeys, setExpandedRowKeys] = useState<string[]>([]);
    const [confirmDeleteRow, setConfirmDeleteRow] = useState<BusinessLineTreeRow | null>(null);
    const [checkingDeleteKey, setCheckingDeleteKey] = useState<string | null>(null);
    const [repositoryContext, setRepositoryContext] = useState<{ parent: ParentBusiness | null; business: ParentBusiness | BusinessChild } | null>(null);

    const editingBusinessId =
        modalContext?.mode === 'edit-parent' || modalContext?.mode === 'edit-child'
            ? modalContext.record.id
            : undefined;
    const ensureWikiMutation = useEnsureBusinessNexusWikiMutation(editingBusinessId);

    const spaces = spacesData?.list ?? [];
    const selectedSpaceId = searchParams.get('spaceId');
    const currentSpace = spaces.find((item) => item.id === selectedSpaceId) ?? spaces[0];
    const currentSpaceId = currentSpace?.id ?? selectedSpaceId ?? '';
    const { data, isLoading, isFetching, isError, error, refetch } = useConfigurableParentBusinessesQuery(
        currentSpaceId ? { spaceId: currentSpaceId, page: 1, pageSize: 100 } : undefined,
        { enabled: Boolean(currentSpaceId) },
    );
    const businessLines = data?.list ?? [];
    const deferredSearchValue = useDeferredValue(searchValue.trim().toLowerCase());
    const treeRows = useMemo<BusinessLineTreeRow[]>(() => {
        const makeModuleRows = (business: ParentBusiness | BusinessChild, parent?: ParentBusiness): BusinessLineTreeRow[] =>
            (business.modules ?? []).map((module) => ({
                key: `module:${module.id}`,
                id: module.id,
                nodeType: 'module',
                name: module.name,
                description: module.description,
                status: module.status,
                ownerBusiness: business,
                parent,
                module,
            }));

        return businessLines.map((business) => {
            const childRows = business.children.map((child): BusinessLineTreeRow => {
                const modules = makeModuleRows(child, business);
                return {
                    key: `child:${child.id}`,
                    id: child.id,
                    nodeType: 'child',
                    name: child.name,
                    description: child.description,
                    status: child.status,
                    updatedAt: child.updatedAt,
                    iterationType: child.iterationType ?? business.iterationType,
                    ownerBusiness: child,
                    parent: business,
                    moduleCount: modules.length,
                    children: modules,
                };
            });
            const parentModules = makeModuleRows(business);
            return {
                key: `parent:${business.id}`,
                id: business.id,
                nodeType: 'parent',
                name: business.name,
                description: business.description,
                status: business.status,
                updatedAt: business.updatedAt,
                iterationType: business.iterationType,
                ownerBusiness: business,
                childCount: childRows.length,
                moduleCount: parentModules.length + childRows.reduce((sum, child) => sum + (child.moduleCount ?? 0), 0),
                children: [...childRows, ...parentModules],
            };
        });
    }, [businessLines]);
    const visibleTreeRows = useMemo(
        () => filterBusinessLineTree(treeRows, deferredSearchValue),
        [treeRows, deferredSearchValue],
    );
    const treeGuides = useMemo(() => buildTreeGuides(visibleTreeRows), [visibleTreeRows]);
    const tableRows = useMemo(
        () => flattenBusinessLineTree(visibleTreeRows, new Set(expandedRowKeys)),
        [expandedRowKeys, visibleTreeRows],
    );
    const submitting = createMutation.isPending || patchMutation.isPending;
    const moduleSubmitting = createModuleMutation.isPending || patchModuleMutation.isPending;
    const deletePending = deleteMutation.isPending || deleteModuleMutation.isPending;

    useEffect(() => {
        if (!deferredSearchValue) return;
        setExpandedRowKeys(expandedBusinessLineTreeKeys(visibleTreeRows));
    }, [deferredSearchValue, visibleTreeRows]);

    const updateForm = (patch: Partial<BusinessLineFormValues>) => {
        setFormValues((current) => ({ ...current, ...patch }));
        if ('name' in patch) setFormErrors({});
    };

    const updateModuleForm = (patch: Partial<BusinessModuleFormValues>) => {
        setModuleFormValues((current) => ({ ...current, ...patch }));
        setModuleFormErrors((current) => {
            const next = { ...current };
            for (const key of Object.keys(patch)) delete next[key as keyof BusinessModuleFormErrors];
            return next;
        });
    };

    const openBusinessLineForm = (context: BusinessLineModalContext, values: BusinessLineFormValues) => {
        if (repositoryOnly) return;
        setFormValues(values);
        setFormErrors({});
        setModalContext(context);
    };

    const handleCreate = () => openBusinessLineForm({ mode: 'create-parent' }, INITIAL_FORM_VALUES);

    const handleEdit = (record: ParentBusiness) => openBusinessLineForm({ mode: 'edit-parent', record }, {
        name: record.name,
        description: record.description ?? '',
        iterationType: record.iterationType ?? 'none',
        status: record.status,
    });

    const handleAddChild = (parent: ParentBusiness) => openBusinessLineForm({ mode: 'create-child', parent }, {
        ...INITIAL_FORM_VALUES,
        iterationType: parent.iterationType ?? 'none',
    });

    const handleEditChild = (parent: ParentBusiness, record: BusinessChild) => openBusinessLineForm({ mode: 'edit-child', parent, record }, {
        name: record.name,
        description: record.description ?? '',
        iterationType: record.iterationType ?? parent.iterationType ?? 'none',
        status: record.status,
    });

    const handleClose = () => {
        setModalContext(null);
        setFormValues(INITIAL_FORM_VALUES);
        setFormErrors({});
    };

    const handleCreateModule = (business: ParentBusiness | BusinessChild, parent?: ParentBusiness) => {
        if (repositoryOnly) return;
        setModuleFormValues({ ...INITIAL_MODULE_FORM_VALUES, businessId: business.id });
        setModuleFormErrors({});
        setModuleModalContext({ mode: 'create', business, parent });
    };

    const handleEditModule = (row: BusinessLineTreeRow) => {
        if (repositoryOnly || !row.module) return;
        setModuleFormValues({
            name: row.module.name,
            description: row.module.description ?? '',
            status: row.module.status,
            businessId: row.ownerBusiness.id,
        });
        setModuleFormErrors({});
        setModuleModalContext({ mode: 'edit', business: row.ownerBusiness, parent: row.parent, module: row.module });
    };

    const handleModuleClose = () => {
        setModuleModalContext(null);
        setModuleFormValues(INITIAL_MODULE_FORM_VALUES);
        setModuleFormErrors({});
    };

    const handleModuleSubmit = async () => {
        if (!moduleModalContext) return;
        const values = moduleFormValues;
        const errors = validateModuleForm(values);
        if (Object.keys(errors).length > 0) {
            setModuleFormErrors(errors);
            return;
        }
        try {
            const payload = {
                name: values.name.trim(),
                description: values.description?.trim() || undefined,
            };
            if (moduleModalContext.mode === 'create') {
                await createModuleMutation.mutateAsync({
                    businessId: moduleModalContext.business.id,
                    body: { ...payload, status: 'ACTIVE' },
                });
                notifySuccess(`已在『${moduleModalContext.business.name}』下增加模块『${payload.name}』`);
            } else {
                await patchModuleMutation.mutateAsync({
                    businessId: moduleModalContext.business.id,
                    moduleId: moduleModalContext.module.id,
                    patch: { ...payload, status: values.status, businessId: values.businessId },
                });
                notifySuccess(`模块『${payload.name}』已更新`);
            }
            const ownerKey = moduleModalContext.mode === 'create' ? moduleModalContext.business.id : values.businessId;
            const targetParent = businessLines.find((business) =>
                business.id === ownerKey || business.children.some((child) => child.id === ownerKey),
            );
            const parentKey = targetParent?.id ?? ownerKey;
            setExpandedRowKeys((current) => [...new Set([...current, `parent:${parentKey}`, `child:${ownerKey}`])]);
            handleModuleClose();
        } catch (error) {
            notifyError(error instanceof Error ? error.message : '模块保存失败，请稍后重试');
        }
    };

    const handleEnsureWiki = async () => {
        if (!editingBusinessId) return;
        try {
            const result = await ensureWikiMutation.mutateAsync();
            setModalContext((current) => {
                if (!current || !result.wikiId) return current;
                if (current.mode === 'edit-parent') {
                    return { ...current, record: { ...current.record, wikiId: result.wikiId } };
                }
                if (current.mode === 'edit-child') {
                    return { ...current, record: { ...current.record, wikiId: result.wikiId } };
                }
                return current;
            });
            notifySuccess(result.created ? 'Wiki 创建并绑定成功' : 'Wiki 已关联');
        } catch (error) {
            notifyError(error instanceof Error ? error.message : 'Wiki 创建失败');
        }
    };

    const handleSubmit = async () => {
        if (!modalContext) return;
        const values = formValues;
        // 校验错误显示在字段下方，不用全局通知。
        const errors = validateBusinessLineForm(values);
        if (Object.keys(errors).length > 0) {
            setFormErrors(errors);
            return;
        }
        const payloadBase = {
            name: values.name.trim(),
            description: values.description?.trim() || undefined,
            iterationMode: values.iterationType,
            status: values.status,
        };

        if (modalContext.mode === 'create-parent' && !currentSpaceId) {
            notifyError('请先选择空间');
            return;
        }

        // 失败原因由请求层统一提示；弹窗保持打开并保留已填内容，可直接重试。
        try {
            if (modalContext.mode === 'edit-parent' || modalContext.mode === 'edit-child') {
                await patchMutation.mutateAsync({
                    id: modalContext.record.id,
                    patch: payloadBase,
                });
                notifySuccess('业务线更新成功');
            } else if (modalContext.mode === 'create-child') {
                await createMutation.mutateAsync({
                    parentId: modalContext.parent.id,
                    ...payloadBase,
                });
                notifySuccess('二级业务线创建成功');
            } else {
                await createMutation.mutateAsync({
                    spaceId: currentSpaceId,
                    ...payloadBase,
                });
                notifySuccess('业务线创建成功');
            }
        } catch {
            return;
        }
        handleClose();
    };

    const toggleTreeExpanded = (rowKey: string) => {
        setExpandedRowKeys((current) => (
            current.includes(rowKey) ? current.filter((key) => key !== rowKey) : [...current, rowKey]
        ));
    };

    const handleRequestDelete = async (row: BusinessLineTreeRow) => {
        if (repositoryOnly || checkingDeleteKey) return;
        setCheckingDeleteKey(row.key);
        try {
            if (row.nodeType === 'module' && row.module) {
                const counts = await fetchBusinessModuleDeleteConflictCounts(row.ownerBusiness.id, row.module.id);
                if (counts.personnelModuleReferencesCount > 0) {
                    notifyError(`模块『${row.name}』已被 ${counts.personnelModuleReferencesCount} 人使用，请先在资源池中清除后再删除`);
                    return;
                }
            } else {
                const counts = await fetchBusinessDeleteConflictCounts(row.id);
                const modulesCount = row.nodeType === 'parent' && (row.childCount ?? 0) > 0
                    ? row.moduleCount ?? counts.modulesCount
                    : counts.modulesCount;
                if (row.nodeType === 'parent' && (counts.childrenCount > 0 || modulesCount > 0)) {
                    notifyError(`『${row.name}』下还有 ${counts.childrenCount} 个子业务线、${modulesCount} 个模块，请先移走后再删除`);
                    return;
                }
                if (row.nodeType === 'child' && counts.modulesCount > 0) {
                    notifyError(`『${row.name}』下还有 ${counts.modulesCount} 个模块，请先移走后再删除`);
                    return;
                }
            }
            setConfirmDeleteRow(row);
        } catch (error) {
            notifyError(error instanceof Error ? error.message : '删除前检查失败，请稍后重试');
        } finally {
            setCheckingDeleteKey(null);
        }
    };

    const handleConfirmDelete = async (row: BusinessLineTreeRow) => {
        try {
            if (row.nodeType === 'module' && row.module) {
                await deleteModuleMutation.mutateAsync({ businessId: row.ownerBusiness.id, moduleId: row.module.id });
                notifySuccess(`模块『${row.name}』已删除`);
            } else {
                await deleteMutation.mutateAsync(row.id);
                notifySuccess('业务线删除成功');
            }
            setConfirmDeleteRow(null);
        } catch (error) {
            setConfirmDeleteRow(null);
            const counts = getBusinessModuleDeleteConflictCounts(error);
            if (row.nodeType === 'module' && counts?.personnelModuleReferencesCount) {
                notifyError(`模块『${row.name}』已被 ${counts.personnelModuleReferencesCount} 人使用，请先在资源池中清除后再删除`);
            } else {
                notifyError(error instanceof Error ? error.message : '删除失败，请稍后重试');
            }
        }
    };

    const handleEditRow = (record: BusinessLineTreeRow) => {
        if (record.nodeType === 'module') handleEditModule(record);
        else if (record.nodeType === 'parent') handleEdit(record.ownerBusiness as ParentBusiness);
        else handleEditChild(record.parent!, record.ownerBusiness as BusinessChild);
    };

    const repositoryLabel = (count: number) => count > 0 ? `${count} 个仓库` : '添加仓库';

    const moduleOwnerChoices = businessLines.flatMap((business) => [
        ...(business.children.length === 0 ? [{ id: business.id, name: business.name }] : []),
        ...business.children.map((child) => ({ id: child.id, name: `${business.name} / ${child.name}` })),
    ]);

    // 各列与需求/空间列表共用单元格：标题、状态、标签、时间的字号、图标、空值和悬浮行为一致。
    const columns: DataTableColumnDef<BusinessLineTreeRow>[] = [
        {
            id: 'name',
            header: '业务线',
            cell: ({ row }) => {
                const record = row.original;
                const guide = treeGuides.get(record.key);
                const expanded = expandedRowKeys.includes(record.key);
                return (
                    <div
                        className="relative flex h-[44px] min-w-0 items-center"
                        style={{ paddingInlineStart: (guide?.level ?? 0) * TREE_INDENT_SIZE }}
                        title={record.nodeType === 'module' && record.description ? `${record.name}：${record.description}` : undefined}
                    >
                        <TreeGuideLines guide={guide} />
                        {record.children?.length ? (
                            <Button
                                type="text"
                                size="xs"
                                h={TREE_EXPAND_SLOT_SIZE}
                                w={TREE_EXPAND_SLOT_SIZE}
                                p={0}
                                radius={99}
                                aria-label={expanded ? `收起 ${record.name} 的下级` : `展开 ${record.name} 的下级`}
                                aria-expanded={expanded}
                                title={expanded ? '收起下级' : '展开下级'}
                                className="!shrink-0 !text-[var(--color-text-text-secondary)]"
                                onClick={(event) => {
                                    event.stopPropagation();
                                    toggleTreeExpanded(record.key);
                                }}
                            >
                                {expanded ? <IconChevronDown size={14} stroke={1.5} /> : <IconChevronRight size={14} stroke={1.5} />}
                            </Button>
                        ) : (
                            // 无下级时占住展开按钮的位置，让同级名称左对齐、层级只由缩进区分。
                            <span className="shrink-0" style={{ width: TREE_EXPAND_SLOT_SIZE, height: TREE_EXPAND_SLOT_SIZE }} aria-hidden />
                        )}
                        <span className="flex min-w-0 items-center gap-2">
                            <ListTitleCell title={record.name} icon={<IconSitemap size={TREE_NODE_ICON_SIZE} stroke={1.5} aria-hidden />} />
                            {record.nodeType !== 'parent' ? (
                                <Tag variant="status" tone="muted" className="shrink-0">
                                    {record.nodeType === 'child' ? '子业务线' : '模块'}
                                </Tag>
                            ) : null}
                        </span>
                    </div>
                );
            },
            meta: { width: 280, sticky: 'left', cellClassName: MANAGEMENT_LIST_OVERFLOW_CELL_CLASS_NAME },
        },
        {
            id: 'counts',
            header: '子模块统计',
            cell: ({ row }) => {
                const record = row.original;
                if (record.nodeType === 'module') return EMPTY_CELL;
                return (
                    <span className="whitespace-nowrap text-[13px] font-normal text-[var(--color-text-text-primary)]">
                        {record.nodeType === 'parent'
                            ? `子 ${record.childCount ?? 0} · 模块 ${record.moduleCount ?? 0}`
                            : `模块 ${record.moduleCount ?? 0}`}
                    </span>
                );
            },
            meta: { width: 110, cellClassName: MANAGEMENT_LIST_CELL_CLASS_NAME },
        },
        {
            id: 'spaceName',
            header: '所属空间',
            cell: ({ row }) => row.original.ownerBusiness.spaceName
                ? <span className="block min-w-0 truncate text-[13px] font-normal text-[var(--color-text-text-primary)]">{row.original.ownerBusiness.spaceName}</span>
                : EMPTY_CELL,
            meta: { minWidth: 100, ellipsis: true, cellClassName: MANAGEMENT_LIST_CELL_CLASS_NAME },
        },
        {
            id: 'status',
            header: '状态',
            cell: ({ row }) => row.original.status === 'ACTIVE'
                ? <EntityPropertyValue icon={<IconCircleCheck size={14} stroke={1.5} className="shrink-0 text-[var(--color-text-text-success,var(--app-success))]" aria-hidden />}>启用</EntityPropertyValue>
                : <EntityPropertyValue icon={<IconCircleMinus size={14} stroke={1.5} className="shrink-0 text-[var(--color-text-text-tertiary)]" aria-hidden />}>停用</EntityPropertyValue>,
            meta: { width: 88, cellClassName: MANAGEMENT_LIST_CELL_CLASS_NAME },
        },
        {
            id: 'repositories',
            header: '关联仓库',
            cell: ({ row }) => {
                const record = row.original;
                if (record.nodeType === 'module') return EMPTY_CELL;
                const business = record.ownerBusiness;
                const parent = record.nodeType === 'parent' ? business as ParentBusiness : record.parent;
                const hasActiveChildren = record.nodeType === 'parent'
                    && (parent?.children ?? []).some((child) => child.status === 'ACTIVE');
                const count = hasActiveChildren
                    ? (parent?.children ?? []).reduce((sum, child) => sum + (child.repositories?.length ?? 0), 0)
                    : (business.repositories?.length ?? 0);
                return (
                    <Button
                        type="text"
                        size="xs"
                        px={0}
                        className="!h-auto !text-[13px] !font-normal !text-[var(--color-text-text-brand)] hover:!underline hover:!underline-offset-[3px] hover:!bg-transparent"
                        aria-label={repositoryLabel(count)}
                        onClick={() => {
                            if (hasActiveChildren) {
                                // 有启用的子业务线时仓库挂在子级上，展开下级而不是打开父级仓库。
                                if (!expandedRowKeys.includes(record.key)) toggleTreeExpanded(record.key);
                                return;
                            }
                            setRepositoryContext({ parent: record.nodeType === 'child' ? parent ?? null : null, business });
                        }}
                    >
                        {repositoryLabel(count)}
                    </Button>
                );
            },
            meta: { width: 96, stopRowClick: true, cellClassName: MANAGEMENT_LIST_CELL_CLASS_NAME },
        },
        {
            id: 'iterationType',
            header: '迭代方式',
            cell: ({ row }) => {
                const { iterationType, nodeType } = row.original;
                if (nodeType === 'module') return EMPTY_CELL;
                return (
                    <RequirementMultiValueCell
                        label="迭代方式"
                        tone="neutral"
                        values={iterationType ? [{ id: iterationType, label: ITERATION_TYPE_LABELS[iterationType] ?? iterationType }] : []}
                    />
                );
            },
            meta: { width: 110, cellClassName: MANAGEMENT_LIST_OVERFLOW_CELL_CLASS_NAME },
        },
        {
            id: 'updatedAt',
            header: '更新时间',
            cell: ({ row }) => <RequirementListTimeCell value={row.original.updatedAt} includeTime enhanced />,
            meta: { width: 140, cellClassName: MANAGEMENT_LIST_CELL_CLASS_NAME },
        },
        ...(!repositoryOnly ? [{
            id: 'actions',
            header: '操作',
            cell: ({ row }) => {
                const record = row.original;
                const deleteButton = (
                    <DeleteButton
                        iconOnly
                        aria-label={`删除 ${record.name}`}
                        tooltip="删除"
                        loading={checkingDeleteKey === record.key}
                        disabled={deletePending}
                        onClick={() => void handleRequestDelete(record)}
                    />
                );
                const editButton = <EditButton aria-label={`编辑 ${record.name}`} tooltip="编辑" onClick={() => handleEditRow(record)} />;
                if (record.nodeType === 'module') {
                    return (
                        <div className="flex flex-nowrap items-center justify-end gap-1">
                            {editButton}
                            {deleteButton}
                        </div>
                    );
                }
                const isParent = record.nodeType === 'parent';
                const business = record.ownerBusiness;
                return (
                    <div className="flex flex-nowrap items-center justify-end gap-1">
                        {editButton}
                        {isParent ? (
                            <Button {...ROW_TEXT_ACTION_BUTTON_PROPS} onClick={() => handleAddChild(business as ParentBusiness)}>
                                添加子业务线
                            </Button>
                        ) : null}
                        {(!isParent || (business as ParentBusiness).children.length === 0) ? (
                            <Button {...ROW_TEXT_ACTION_BUTTON_PROPS} onClick={() => handleCreateModule(business, record.parent)}>
                                添加模块
                            </Button>
                        ) : null}
                        {deleteButton}
                    </div>
                );
            },
            meta: {
                width: 230,
                align: 'right',
                headerAlign: 'right',
                sticky: 'right',
                stopRowClick: true,
                cellClassName: MANAGEMENT_LIST_OVERFLOW_CELL_CLASS_NAME,
            },
        } satisfies DataTableColumnDef<BusinessLineTreeRow>] : []),
    ];
    const currentModuleBusiness = moduleModalContext?.business;
    const moduleEditOptions = [
        ...moduleOwnerChoices.map((business) => ({ value: business.id, label: business.name })),
        ...(currentModuleBusiness && !moduleOwnerChoices.some((business) => business.id === currentModuleBusiness.id)
            ? [{ value: currentModuleBusiness.id, label: currentModuleBusiness.name, disabled: true }]
            : []),
    ];
    const isEditingModule = moduleModalContext?.mode === 'edit';

    const modalTitle = (() => {
        switch (modalContext?.mode) {
            case 'create-child':
                return '新增二级业务线';
            case 'edit-parent':
                return '编辑业务线';
            case 'edit-child':
                return '编辑二级业务线';
            default:
                return '新增业务线';
        }
    })();
    const modalParent =
        modalContext?.mode === 'create-child' || modalContext?.mode === 'edit-child'
            ? modalContext.parent
            : null;
    const isChildModal = Boolean(modalParent);
    const isEditingModal = modalContext?.mode === 'edit-parent' || modalContext?.mode === 'edit-child';
    const editingWikiId =
        modalContext?.mode === 'edit-parent' || modalContext?.mode === 'edit-child'
            ? modalContext.record.wikiId
            : undefined;

    const renderList = () => {
        if (!currentSpaceId && !isSpacesLoading) return <EmptyState label="请先创建或选择空间后再管理业务线" />;
        if (isError && !data) {
            return (
                <GateAlert
                    type="error"
                    title="业务线列表加载失败"
                    rightSection={(
                        <Button type="secondary" size="xs" loading={isFetching} onClick={() => void refetch()}>
                            重试
                        </Button>
                    )}
                >
                    {error instanceof Error ? error.message : '请稍后重试'}
                </GateAlert>
            );
        }
        return (
            <DataTable
                data={tableRows}
                columns={columns}
                getRowId={(row) => row.key}
                loading={isLoading || isSpacesLoading}
                loadingVariant="skeleton"
                empty={<EmptyState label={deferredSearchValue ? '没有匹配的业务线' : '暂无业务线'} />}
                onRowClick={repositoryOnly ? undefined : ({ row }) => handleEditRow(row.original)}
                rowClassName={repositoryOnly ? undefined : () => 'cursor-pointer'}
                // 列宽合计（所属空间取最小宽度）；窄屏在表格内横向滚动。
                minTableWidth={repositoryOnly ? 924 : 1154}
                // 表头固定在滚动区外，滚动条只在内容区（同需求管理），表头右端与按钮对齐。
                fixedHeader
                hoverable
                bordered={false}
                surface={false}
                className="!flex !h-full !min-h-0 !flex-1 !flex-col !rounded-none !border-0 [--color-bg-card:transparent]"
                bodyClassName="!min-h-0 !flex-1 !overflow-auto"
                tableClassName={`${tableStyles.table} border-separate border-spacing-0`}
            />
        );
    };

    // 结构与需求管理一致：搜索 → 表格；新建按钮在 Tab 行右侧。首屏骨架行，刷新保留现有数据。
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
                        placeholder="搜索业务线或模块"
                        aria-label="搜索业务线"
                        className={MANAGEMENT_LIST_SEARCH_INPUT_CLASS_NAME}
                    />
                    {!repositoryOnly ? (
                        <ManagementPrimaryAction><CreateButton iconSize={14} size="xs" h={32} px={12} radius={99} disabled={!currentSpaceId || isSpacesLoading} onClick={handleCreate}>
                            新建业务线
                        </CreateButton></ManagementPrimaryAction>
                    ) : null}
                </div>
                {renderList()}
            </section>

            <AdminFormDialog
                open={Boolean(modalContext)}
                title={modalTitle}
                width={720}
                submitText={isEditingModal ? '保存' : '确认'}
                submitting={submitting}
                onClose={handleClose}
                onSubmit={() => void handleSubmit()}
            >
                <div className={ADMIN_FORM_FIELDS_CLASS_NAME}>
                    <AdminFormField label="所属空间">
                        <Input disabled value={currentSpace?.name ?? currentSpaceId} className={ADMIN_FORM_CONTROL_CLASS_NAME} styles={ADMIN_FORM_CONTROL_STYLES} />
                    </AdminFormField>

                    {isChildModal ? (
                        <AdminFormField label="所属一级业务线">
                            <Input disabled value={modalParent?.name ?? ''} className={ADMIN_FORM_CONTROL_CLASS_NAME} styles={ADMIN_FORM_CONTROL_STYLES} />
                        </AdminFormField>
                    ) : null}

                    <AdminFormField label={isChildModal ? '二级业务线名称' : '业务线名称'} required error={formErrors.name}>
                        <Input
                            maxLength={128}
                            value={formValues.name}
                            error={Boolean(formErrors.name)}
                            aria-invalid={Boolean(formErrors.name) || undefined}
                            onChange={(event) => updateForm({ name: event.currentTarget.value })}
                            placeholder={isChildModal ? '例如：海外支付' : '例如：支付业务线'}
                            className={ADMIN_FORM_CONTROL_CLASS_NAME}
                            styles={ADMIN_FORM_CONTROL_STYLES}
                        />
                    </AdminFormField>

                    <AdminFormField label="业务线描述">
                        <Textarea
                            maxLength={500}
                            minRows={3}
                            autosize
                            value={formValues.description}
                            onChange={(event) => updateForm({ description: event.currentTarget.value })}
                            placeholder="请输入业务线描述"
                            className={ADMIN_FORM_CONTROL_CLASS_NAME}
                            styles={ADMIN_FORM_CONTROL_STYLES}
                        />
                    </AdminFormField>

                    <AdminFormField label="迭代方式" required>
                        <Select
                            classNames={ADMIN_FORM_SELECT_CLASS_NAMES}
                            data={ITERATION_TYPE_OPTIONS}
                            value={formValues.iterationType}
                            allowDeselect={false}
                            onChange={(value: string | null) => { if (value) updateForm({ iterationType: value as BusinessIterationMode }); }}
                            className={ADMIN_FORM_CONTROL_CLASS_NAME}
                            styles={ADMIN_FORM_CONTROL_STYLES}
                        />
                    </AdminFormField>

                    <AdminFormField label="状态" required>
                        <Select
                            classNames={ADMIN_FORM_SELECT_CLASS_NAMES}
                            data={STATUS_OPTIONS}
                            value={formValues.status}
                            allowDeselect={false}
                            onChange={(value: string | null) => { if (value) updateForm({ status: value as BusinessStatus }); }}
                            className={ADMIN_FORM_CONTROL_CLASS_NAME}
                            styles={ADMIN_FORM_CONTROL_STYLES}
                        />
                    </AdminFormField>

                    {isEditingModal ? (
                        <AdminFormField label="Wiki ID">
                            <div className="flex min-h-10 items-center justify-between gap-3 rounded-[6px] bg-[var(--color-cmpt-input)] px-3 py-2">
                                {editingWikiId ? (
                                    <span className="min-w-0 break-all font-mono text-[12px] text-[var(--color-text-text-primary)]" title={editingWikiId}>
                                        {editingWikiId}
                                    </span>
                                ) : (
                                    <span className="text-[12px] text-[var(--color-text-text-secondary)]">当前业务线未关联 Wiki</span>
                                )}
                                {!editingWikiId ? (
                                    <Button type="text" size="xs" loading={ensureWikiMutation.isPending} onClick={handleEnsureWiki}>
                                        创建 Wiki
                                    </Button>
                                ) : null}
                            </div>
                        </AdminFormField>
                    ) : null}
                </div>
            </AdminFormDialog>
            <AdminFormDialog
                open={Boolean(moduleModalContext)}
                title={isEditingModule ? '编辑模块' : '增加模块'}
                width={560}
                submitText="确认"
                submitting={moduleSubmitting}
                onClose={handleModuleClose}
                onSubmit={() => void handleModuleSubmit()}
            >
                <div className={ADMIN_FORM_FIELDS_CLASS_NAME}>
                    <AdminFormField label="所属业务线" required error={moduleFormErrors.businessId}>
                        <Select
                            classNames={ADMIN_FORM_SELECT_CLASS_NAMES}
                            disabled={!isEditingModule}
                            inlineSearchable
                            data={moduleEditOptions}
                            value={moduleFormValues.businessId || null}
                            allowDeselect={false}
                            onChange={(value: string | null) => updateModuleForm({ businessId: value ?? '' })}
                            placeholder="请选择所属业务线"
                            className={ADMIN_FORM_CONTROL_CLASS_NAME}
                            styles={ADMIN_FORM_CONTROL_STYLES}
                        />
                    </AdminFormField>
                    <AdminFormField label="模块名称" required error={moduleFormErrors.name}>
                        <Input
                            maxLength={40}
                            value={moduleFormValues.name}
                            error={Boolean(moduleFormErrors.name)}
                            aria-invalid={Boolean(moduleFormErrors.name) || undefined}
                            onChange={(event) => updateModuleForm({ name: event.currentTarget.value })}
                            placeholder="请输入模块名称"
                            className={ADMIN_FORM_CONTROL_CLASS_NAME}
                            styles={ADMIN_FORM_CONTROL_STYLES}
                        />
                    </AdminFormField>
                    <AdminFormField label="模块描述">
                        <Textarea
                            maxLength={200}
                            minRows={3}
                            autosize
                            value={moduleFormValues.description}
                            onChange={(event) => updateModuleForm({ description: event.currentTarget.value })}
                            placeholder="请输入模块描述（选填）"
                            className={ADMIN_FORM_CONTROL_CLASS_NAME}
                            styles={ADMIN_FORM_CONTROL_STYLES}
                        />
                    </AdminFormField>
                    {isEditingModule ? (
                        <AdminFormField label="状态" required>
                            <Select
                                classNames={ADMIN_FORM_SELECT_CLASS_NAMES}
                                data={STATUS_OPTIONS}
                                value={moduleFormValues.status}
                                allowDeselect={false}
                                onChange={(value: string | null) => { if (value) updateModuleForm({ status: value as BusinessModuleStatus }); }}
                                className={ADMIN_FORM_CONTROL_CLASS_NAME}
                                styles={ADMIN_FORM_CONTROL_STYLES}
                            />
                        </AdminFormField>
                    ) : null}
                </div>
            </AdminFormDialog>
            <DangerConfirmDialog
                open={Boolean(confirmDeleteRow)}
                onOpenChange={(open) => {
                    if (!open && !deletePending) setConfirmDeleteRow(null);
                }}
                title={confirmDeleteRow?.nodeType === 'module' ? '删除模块' : '删除业务线'}
                description={confirmDeleteRow ? `确认删除「${confirmDeleteRow.name}」？删除后不可恢复。` : ''}
                confirmText="删除"
                cancelText="取消"
                loading={deletePending}
                onConfirm={() => {
                    if (confirmDeleteRow) void handleConfirmDelete(confirmDeleteRow);
                }}
            />
            <BusinessRepositoryModal
                open={Boolean(repositoryContext)}
                parent={repositoryContext?.parent ?? null}
                business={repositoryContext?.business ?? null}
                onClose={() => setRepositoryContext(null)}
            />
        </div>
    );
}
