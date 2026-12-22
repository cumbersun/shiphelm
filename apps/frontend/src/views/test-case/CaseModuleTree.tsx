import { useMemo, useState, type ReactNode } from 'react';
import { Form } from 'antd';
import { MANAGEMENT_FORM_CLASS_NAME, MANAGEMENT_FORM_GATE_CONTROL_CLASS_NAMES } from '@/components/advanced-entity/managementFormStyles';
import { FeedbackFormItem, RequiredFieldLabel } from '@/ui/FormFieldFeedback';
import { scrollToFirstFormError } from '@/utils/formScroll';
import { getApiErrorCode } from '@/utils/request';
import { useTranslation } from 'react-i18next';
import { ChevronRight, FolderClosed, FolderOpen, MoreHorizontal, Plus } from 'lucide-react';
import { Button, Input, Modal, Select, Tooltip, showNotification } from '@gate/gate-ui';
import { DangerConfirmDialog, PopupMenu, SectionLoading, Tag } from '@/ui';
import { EmptyState } from '@/ui/EmptyState';
import {
    fetchCaseModuleDeleteCheck,
    useCaseModulesQuery,
    useCreateCaseModuleMutation,
    useDeleteCaseModuleMutation,
    useMoveCaseModuleMutation,
    useRenameCaseModuleMutation,
    type CaseCatalogType,
    type CaseModuleDeleteCheck,
    type CaseModuleNode,
} from '@/api/testCase';
import { getCaseErrorMessage } from './enums';

const cx = (...parts: (string | false | undefined)[]) => parts.filter(Boolean).join(' ');

interface CaseModuleTreeProps {
    spaceId: string;
    businessId?: string;
    catalogType: CaseCatalogType;
    selectedModuleId?: string;
    onSelect: (moduleId?: string) => void;
    /** 各模块的用例集数（子树合计：自身直挂 + 全部后代模块直挂，由页面按列表数据聚合）。 */
    setCountByModuleId?: Map<string, number>;
    /** 「全部模块」后缀的集合总数。 */
    totalSetCount?: number;
    /** 业务线选项（与页面筛选同源，空值项自动剔除）：筛选「全部业务线」时新建一级模块在弹窗里选业务线。 */
    businessOptions?: { value: string; label: string }[];
    /** 头部左侧内容（页面放业务线筛选），与「新建模块」按钮同一行。 */
    headerSlot?: ReactNode;
}

interface ModuleTreeNode extends CaseModuleNode {
    children: ModuleTreeNode[];
}

function buildModuleTree(modules: CaseModuleNode[]): ModuleTreeNode[] {
    const nodeById = new Map<string, ModuleTreeNode>();
    for (const module of modules) {
        nodeById.set(module.id, { ...module, children: [] });
    }
    const roots: ModuleTreeNode[] = [];
    for (const module of modules) {
        const node = nodeById.get(module.id)!;
        const parent = module.parent_id ? nodeById.get(module.parent_id) : undefined;
        if (parent) {
            parent.children.push(node);
        } else {
            roots.push(node);
        }
    }
    return roots;
}

/** target 是否在 source 的子树内（移动时禁止选自己或后代为目标父）。 */
function isDescendant(nodes: ModuleTreeNode[], sourceId: string, targetId: string): boolean {
    const findNode = (list: ModuleTreeNode[]): ModuleTreeNode | undefined => {
        for (const node of list) {
            if (node.id === sourceId) return node;
            const found = findNode(node.children);
            if (found) return found;
        }
        return undefined;
    };
    const source = findNode(nodes);
    if (!source) return false;
    const walk = (node: ModuleTreeNode): boolean => {
        if (node.id === targetId) return true;
        return node.children.some(walk);
    };
    return walk(source);
}

type ModuleDialogState =
    | { kind: 'create'; parent?: CaseModuleNode }
    | { kind: 'rename'; module: CaseModuleNode }
    | { kind: 'move'; module: CaseModuleNode }
    | { kind: 'delete'; module: CaseModuleNode }
    | { kind: 'delete-blocked'; module: CaseModuleNode; check: CaseModuleDeleteCheck }
    | null;

/**
 * 左侧模块树：按（空间 × 业务线 × 目录类型）整树拉取后前端建树；
 * 节点操作（hover ⋯ / 右键）：新建子模块 / 改名 / 移动 / 删除（删除前走 delete-check，
 * 非空模块弹确认框列出影响并禁用删除——后端仅允许删除空模块，本期无迁移/级联删除接口）。
 */
export function CaseModuleTree({ spaceId, businessId, catalogType, selectedModuleId, onSelect, setCountByModuleId, totalSetCount, businessOptions, headerSlot }: CaseModuleTreeProps) {
    const { t } = useTranslation();
    const modulesQuery = useCaseModulesQuery({ space_id: spaceId, business_id: businessId, catalog_type: catalogType });
    const createMutation = useCreateCaseModuleMutation();
    const renameMutation = useRenameCaseModuleMutation();
    const moveMutation = useMoveCaseModuleMutation();
    const deleteMutation = useDeleteCaseModuleMutation();

    const [expandedIds, setExpandedIds] = useState<Set<string>>(new Set());
    const [menuOpenId, setMenuOpenId] = useState<string | null>(null);
    const [dialog, setDialog] = useState<ModuleDialogState>(null);
    // 弹窗表单与需求新建同一套校验：错误显示在字段下方并标红，不弹全局提示
    const [nameForm] = Form.useForm<{ name: string; businessId?: string }>();
    const [moveForm] = Form.useForm<{ targetId?: string }>();
    const businessChoices = useMemo(() => (businessOptions ?? []).filter((option) => option.value), [businessOptions]);

    const modules = useMemo(() => modulesQuery.data ?? [], [modulesQuery.data]);
    const tree = useMemo(() => buildModuleTree(modules), [modules]);
    const submitting = createMutation.isPending || renameMutation.isPending || moveMutation.isPending;

    const toggleExpand = (id: string) => {
        setExpandedIds((current) => {
            const next = new Set(current);
            if (next.has(id)) {
                next.delete(id);
            } else {
                next.add(id);
            }
            return next;
        });
    };

    const openCreateDialog = (parent?: CaseModuleNode) => {
        nameForm.resetFields();
        setDialog({ kind: 'create', parent });
    };

    const openRenameDialog = (module: CaseModuleNode) => {
        nameForm.resetFields();
        nameForm.setFieldsValue({ name: module.name });
        setDialog({ kind: 'rename', module });
    };

    const openMoveDialog = (module: CaseModuleNode) => {
        moveForm.resetFields();
        moveForm.setFieldsValue({ targetId: module.parent_id ?? undefined });
        setDialog({ kind: 'move', module });
    };

    // 删除前先调 delete-check：非空模块弹确认框列出影响（子模块/集合数）并禁用删除。
    // 集合数取「子树合计」：delete-check 若只回直挂数，用前端按模块树聚合的子树数兜底补全（TC_M01_021）。
    const openDeleteDialog = async (module: CaseModuleNode) => {
        try {
            const check = await fetchCaseModuleDeleteCheck(module.id);
            const subtreeSets = setCountByModuleId?.get(module.id);
            const caseSetCount = subtreeSets !== undefined
                ? Math.max(subtreeSets, check.case_set_count)
                : check.case_set_count;
            if (check.children_count > 0 || caseSetCount > 0) {
                setDialog({ kind: 'delete-blocked', module, check: { ...check, case_set_count: caseSetCount } });
                return;
            }
            setDialog({ kind: 'delete', module });
        } catch (error) {
            showNotification({ type: 'error', message: getCaseErrorMessage(error) });
        }
    };

    const closeDialog = () => setDialog(null);

    // 必填项由表单规则校验；这里只处理服务端错误：同级重名报在名称字段下并提示，其余只提示
    const handleNameSubmit = async (values: { name: string; businessId?: string }) => {
        if (!dialog || (dialog.kind !== 'create' && dialog.kind !== 'rename')) return;
        const name = values.name.trim();
        try {
            if (dialog.kind === 'create') {
                // 「全部业务线」下也能建：子模块取父模块的业务线（服务端要求父子同业务线），一级模块取弹窗里选的（表单必填）
                const targetBusinessId = dialog.parent?.business_id || businessId || values.businessId || '';
                await createMutation.mutateAsync({
                    space_id: spaceId,
                    business_id: targetBusinessId,
                    catalog_type: catalogType,
                    parent_id: dialog.parent?.id ?? null,
                    name,
                });
                showNotification({ type: 'success', message: t('caseManagement.tree.createSuccess') });
                if (dialog.parent) {
                    setExpandedIds((current) => new Set(current).add(dialog.parent!.id));
                }
            } else {
                await renameMutation.mutateAsync({ id: dialog.module.id, name, base_version: dialog.module.version });
                showNotification({ type: 'success', message: t('caseManagement.tree.renameSuccess') });
            }
            closeDialog();
        } catch (error) {
            const message = getCaseErrorMessage(error);
            if (getApiErrorCode(error) === 'CASE_NAME_DUPLICATE') nameForm.setFields([{ name: 'name', errors: [message] }]);
            showNotification({ type: 'error', message });
        }
    };

    const handleMoveSubmit = async (values: { targetId?: string }) => {
        if (!dialog || dialog.kind !== 'move' || !values.targetId) return;
        try {
            await moveMutation.mutateAsync({
                id: dialog.module.id,
                new_parent_id: values.targetId,
                base_version: dialog.module.version,
            });
            showNotification({ type: 'success', message: t('caseManagement.tree.moveSuccess') });
            closeDialog();
        } catch (error) {
            showNotification({ type: 'error', message: getCaseErrorMessage(error) });
        }
    };

    const handleDeleteConfirm = async () => {
        if (!dialog || dialog.kind !== 'delete') return;
        try {
            await deleteMutation.mutateAsync(dialog.module.id);
            showNotification({ type: 'success', message: t('caseManagement.tree.deleteSuccess') });
            if (selectedModuleId === dialog.module.id) onSelect(undefined);
            closeDialog();
        } catch (error) {
            showNotification({ type: 'error', message: getCaseErrorMessage(error) });
        }
    };

    const moveTargetOptions = useMemo(() => {
        if (!dialog || dialog.kind !== 'move') return [];
        // 只能挪到别的模块下面，不提供「挪成一级模块」（2026-11-17 决议去掉「（一级模块）」项）
        const options: { value: string; label: string }[] = [];
        const walk = (nodes: ModuleTreeNode[], depth: number) => {
            for (const node of nodes) {
                if (node.id === dialog.module.id || isDescendant(tree, dialog.module.id, node.id)) continue;
                options.push({ value: node.id, label: `${'　'.repeat(depth)}${node.name}` });
                walk(node.children, depth + 1);
            }
        };
        walk(tree, 0);
        return options;
    }, [dialog, t, tree]);

    const renderNode = (node: ModuleTreeNode, depth: number) => {
        const expanded = expandedIds.has(node.id);
        const selected = selectedModuleId === node.id;
        const hasChildren = node.children.length > 0;
        const setCount = setCountByModuleId?.get(node.id) ?? (setCountByModuleId ? 0 : undefined);
        const menuItems = [
            { key: 'create-child', label: t('caseManagement.tree.createChild'), disabled: depth >= 4, onClick: () => openCreateDialog(node) },
            { key: 'rename', label: t('caseManagement.tree.rename'), onClick: () => openRenameDialog(node) },
            { key: 'move', label: t('caseManagement.tree.move'), disabled: node.is_system, onClick: () => openMoveDialog(node) },
            { key: 'delete', label: t('caseManagement.tree.delete'), disabled: node.is_system, onClick: () => void openDeleteDialog(node) },
        ];
        return (
            <div key={node.id}>
                <div
                    className={cx(
                        'group flex w-full cursor-pointer items-center gap-1 rounded-[6px] py-[5px] pr-1 transition-colors',
                        selected
                            ? 'bg-[var(--color-bg-tertiary,var(--app-hover,rgba(0,0,0,0.06)))] text-[var(--color-text-text-primary,var(--app-text))]'
                            : 'text-[var(--color-text-text-secondary,var(--app-text-muted))] hover:bg-[var(--color-bg-secondary,var(--app-hover,rgba(0,0,0,0.04)))] hover:text-[var(--color-text-text-primary,var(--app-text))]',
                    )}
                    style={{ paddingLeft: depth * 14 + 6 }}
                    onClick={() => onSelect(node.id)}
                    onContextMenu={(event) => {
                        event.preventDefault();
                        setMenuOpenId(node.id);
                    }}
                >
                    <button
                        type="button"
                        aria-label={node.name}
                        className={cx('flex size-4 shrink-0 cursor-pointer items-center justify-center border-0 bg-transparent p-0 text-inherit', !hasChildren && 'invisible')}
                        onClick={(event) => {
                            event.stopPropagation();
                            toggleExpand(node.id);
                        }}
                    >
                        <ChevronRight size={12} className={cx('transition-transform', expanded && 'rotate-90')} />
                    </button>
                    {expanded && hasChildren
                        ? <FolderOpen size={14} className="shrink-0" />
                        : <FolderClosed size={14} className="shrink-0" />}
                    <span className="min-w-0 flex-1 truncate text-[13px]" title={node.name}>{node.name}</span>
                    {setCount !== undefined ? (
                        <Tooltip label={t('caseManagement.tree.setCount', { count: setCount })}>
                            <span className="shrink-0 text-[12px] tabular-nums text-[var(--color-text-text-tertiary,var(--app-text-muted))]">
                                {setCount}
                            </span>
                        </Tooltip>
                    ) : null}
                    {node.is_system ? <Tag variant="status" tone="muted">{t('caseManagement.tree.systemTag')}</Tag> : null}
                    <PopupMenu
                        open={menuOpenId === node.id}
                        onOpenChange={(open) => setMenuOpenId(open ? node.id : null)}
                    >
                        <PopupMenu.Trigger>
                            <button
                                type="button"
                                aria-label={t('caseManagement.tree.actionsLabel')}
                                className={cx(
                                    'flex size-[22px] shrink-0 cursor-pointer items-center justify-center rounded-[4px] border-0 bg-transparent p-0 text-inherit hover:bg-[var(--color-bg-tertiary,rgba(0,0,0,0.06))]',
                                    menuOpenId === node.id ? '' : 'opacity-0 group-hover:opacity-100 focus-visible:opacity-100',
                                )}
                                onClick={(event) => event.stopPropagation()}
                            >
                                <MoreHorizontal size={14} />
                            </button>
                        </PopupMenu.Trigger>
                        <PopupMenu.Content size="sm" menu={menuItems} />
                    </PopupMenu>
                </div>
                {expanded && hasChildren ? node.children.map((child) => renderNode(child, depth + 1)) : null}
            </div>
        );
    };

    return (
        <div className="flex h-full min-h-0 flex-col">
            {/* 业务线筛选（页面传入）与「新建模块」同一行 */}
            <div className="flex shrink-0 items-center gap-2 pb-2">
                <div className="min-w-0 flex-1">{headerSlot}</div>
                <Tooltip label={t('caseManagement.tree.createRoot')}>
                <span className="inline-flex">
                <button
                    type="button"
                    aria-label={t('caseManagement.tree.createRoot')}
                    disabled={!businessId && businessChoices.length === 0}
                    className="flex size-[22px] cursor-pointer items-center justify-center rounded-[4px] border-0 bg-transparent p-0 text-[var(--color-text-text-secondary,var(--app-text-muted))] hover:bg-[var(--color-bg-secondary,rgba(0,0,0,0.04))] hover:text-[var(--color-text-text-primary,var(--app-text))] disabled:cursor-not-allowed disabled:opacity-40"
                    onClick={() => openCreateDialog(undefined)}
                >
                    <Plus size={14} />
                </button>
                </span>
                </Tooltip>
            </div>
            <div className="min-h-0 flex-1 overflow-y-auto">
                <button
                    type="button"
                    className={cx(
                        'flex w-full cursor-pointer items-center gap-1 rounded-[6px] border-0 bg-transparent px-[6px] py-[5px] text-left text-[13px]',
                        selectedModuleId === undefined
                            ? 'bg-[var(--color-bg-tertiary,var(--app-hover,rgba(0,0,0,0.06)))] text-[var(--color-text-text-primary,var(--app-text))]'
                            : 'text-[var(--color-text-text-secondary,var(--app-text-muted))] hover:bg-[var(--color-bg-secondary,rgba(0,0,0,0.04))] hover:text-[var(--color-text-text-primary,var(--app-text))]',
                    )}
                    onClick={() => onSelect(undefined)}
                >
                    <span className="min-w-0 flex-1 truncate">{t('caseManagement.tree.all')}</span>
                    {totalSetCount !== undefined ? (
                        <Tooltip label={t('caseManagement.tree.setCount', { count: totalSetCount })}>
                            <span className="shrink-0 pr-1 text-[12px] tabular-nums text-[var(--color-text-text-tertiary,var(--app-text-muted))]">
                                {totalSetCount}
                            </span>
                        </Tooltip>
                    ) : null}
                </button>
                {modulesQuery.isLoading ? (
                    <SectionLoading />
                ) : modulesQuery.isError ? (
                    <EmptyState variant="compact" label={getCaseErrorMessage(modulesQuery.error)} className="px-[6px]" />
                ) : tree.length === 0 ? (
                    <EmptyState variant="compact" label={t('caseManagement.tree.empty')} className="px-[6px]" />
                ) : (
                    tree.map((node) => renderNode(node, 0))
                )}
            </div>

            <Form
                form={nameForm}
                name="caseModuleName"
                component={false}
                layout="vertical"
                requiredMark={false}
                onFinish={(values) => void handleNameSubmit(values)}
                onFinishFailed={(errorInfo) => scrollToFirstFormError(nameForm, errorInfo)}
            >
            <Modal
                opened={dialog?.kind === 'create' || dialog?.kind === 'rename'}
                title={dialog?.kind === 'rename' ? t('caseManagement.tree.renameTitle') : t('caseManagement.tree.createTitle')}
                onClose={closeDialog}
                closeOnClickOutside={!submitting}
                closeOnEscape={!submitting}
                type="xs"
            >
                <div className={`${MANAGEMENT_FORM_CLASS_NAME} gap-6 px-1 py-2`}>
                    {dialog?.kind === 'create' && !dialog.parent && !businessId ? (
                        // 筛选「全部业务线」时一级模块没有默认业务线，在弹窗里选
                        <FeedbackFormItem
                            name="businessId"
                            label={<RequiredFieldLabel>{t('caseManagement.create.businessLabel')}</RequiredFieldLabel>}
                            rules={[{ required: true, message: t('caseManagement.tree.businessRequired') }]}
                            className="!mb-0"
                        >
                            <Select
                                data={businessChoices}
                                placeholder={t('caseManagement.list.businessPlaceholder')}
                                allowDeselect={false}
                                withinPortal
                                zIndex={300}
                                classNames={MANAGEMENT_FORM_GATE_CONTROL_CLASS_NAMES}
                                className="w-full"
                            />
                        </FeedbackFormItem>
                    ) : null}
                    <FeedbackFormItem
                        name="name"
                        label={<RequiredFieldLabel>{t('caseManagement.tree.nameLabel')}</RequiredFieldLabel>}
                        rules={[{ required: true, whitespace: true, message: t('caseManagement.tree.nameRequired') }]}
                        className="!mb-0"
                    >
                        <Input
                            size="md"
                            maxLength={60}
                            placeholder={t('caseManagement.tree.namePlaceholder')}
                            classNames={MANAGEMENT_FORM_GATE_CONTROL_CLASS_NAMES}
                            className="w-full"
                        />
                    </FeedbackFormItem>
                </div>
                <Modal.Footer>
                    <div className="flex w-full justify-end gap-2">
                        <Button type="secondary" size="md" h={40} onClick={closeDialog}>{t('caseManagement.common.cancel')}</Button>
                        <Button type="primary" size="md" h={40} loading={submitting} onClick={() => nameForm.submit()}>
                            {t('caseManagement.common.confirm')}
                        </Button>
                    </div>
                </Modal.Footer>
            </Modal>
            </Form>

            <Form
                form={moveForm}
                name="caseModuleMove"
                component={false}
                layout="vertical"
                requiredMark={false}
                onFinish={(values) => void handleMoveSubmit(values)}
                onFinishFailed={(errorInfo) => scrollToFirstFormError(moveForm, errorInfo)}
            >
            <Modal
                opened={dialog?.kind === 'move'}
                title={t('caseManagement.tree.moveTitle')}
                onClose={closeDialog}
                closeOnClickOutside={!submitting}
                closeOnEscape={!submitting}
                type="xs"
            >
                <div className={`${MANAGEMENT_FORM_CLASS_NAME} px-1 py-2`}>
                    <FeedbackFormItem
                        name="targetId"
                        label={<RequiredFieldLabel>{t('caseManagement.tree.moveTargetLabel')}</RequiredFieldLabel>}
                        rules={[{ required: true, message: t('caseManagement.tree.moveTargetRequired') }]}
                        className="!mb-0"
                    >
                        <Select
                            data={moveTargetOptions}
                            placeholder={t('caseManagement.tree.moveTargetPlaceholder')}
                            allowDeselect={false}
                            // 下拉挂 portal 并抬到弹窗遮罩（z-index 200）之上，否则点不到（TC_M01_016）
                            withinPortal
                            zIndex={300}
                            classNames={MANAGEMENT_FORM_GATE_CONTROL_CLASS_NAMES}
                            className="w-full"
                        />
                    </FeedbackFormItem>
                </div>
                <Modal.Footer>
                    <div className="flex w-full justify-end gap-2">
                        <Button type="secondary" size="md" h={40} onClick={closeDialog}>{t('caseManagement.common.cancel')}</Button>
                        <Button type="primary" size="md" h={40} loading={submitting} onClick={() => moveForm.submit()}>
                            {t('caseManagement.common.confirm')}
                        </Button>
                    </div>
                </Modal.Footer>
            </Modal>
            </Form>

            {/* 非空模块：列出影响并禁用删除（后端仅允许删除空模块，无迁移/级联删除接口） */}
            <Modal
                opened={dialog?.kind === 'delete-blocked'}
                title={t('caseManagement.tree.deleteTitle')}
                onClose={closeDialog}
                type="xs"
            >
                {dialog?.kind === 'delete-blocked' ? (
                    <div className="flex flex-col gap-2 px-1 py-2 text-[13px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                        <div>
                            {t('caseManagement.tree.deleteCheckDescription', {
                                name: dialog.module.name,
                                children: dialog.check.children_count,
                                sets: dialog.check.case_set_count,
                            })}
                        </div>
                        <div className="text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">
                            {t('caseManagement.tree.deleteBlockedHint')}
                        </div>
                    </div>
                ) : null}
                <Modal.Footer>
                    <div className="flex w-full justify-end gap-2">
                        <Button type="secondary" size="md" h={40} onClick={closeDialog}>{t('caseManagement.common.cancel')}</Button>
                        <Tooltip label={t('caseManagement.tree.deleteBlockedHint')}>
                            <span className="inline-flex">
                                <Button type="primary" size="md" h={40} disabled>
                                    {t('caseManagement.tree.delete')}
                                </Button>
                            </span>
                        </Tooltip>
                    </div>
                </Modal.Footer>
            </Modal>

            <DangerConfirmDialog
                open={dialog?.kind === 'delete'}
                onOpenChange={(open) => {
                    if (!open) closeDialog();
                }}
                title={t('caseManagement.tree.deleteTitle')}
                description={dialog?.kind === 'delete' ? t('caseManagement.tree.deleteDescription', { name: dialog.module.name }) : ''}
                confirmText={t('caseManagement.tree.delete')}
                cancelText={t('caseManagement.common.cancel')}
                loading={deleteMutation.isPending}
                onConfirm={() => void handleDeleteConfirm()}
            />
        </div>
    );
}
