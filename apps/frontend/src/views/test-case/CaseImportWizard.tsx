import { useEffect, useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router-dom';
import {
    RelatedRequirementsSidebarField,
    type RelatedRequirementSelectionItem,
} from '@/views/requirement-lifecycle/RelatedRequirementsSidebarField';
import { AlertTriangle } from 'lucide-react';
import { Form } from 'antd';
import { Button, Input, Modal, Radio, Select, Textarea, Tooltip, showNotification } from '@gate/gate-ui';
import { DataTable, InlineLoading, SectionLoading, Tag, type DataTableColumnDef } from '@/ui';
import { EmptyState } from '@/ui/EmptyState';
import { FeedbackFormItem } from '@/ui/FormFieldFeedback';
import { getApiErrorCode } from '@/utils/request';
import {
    getSelectableBusinessTreeCascaderOptions,
    resolveBusinessLineOptionSelection,
    useBusinessTreeQuery,
} from '@/api/parentBusinessApi';
import { BusinessLineCascader } from '@/components/BusinessLineCascader';
import {
    createCaseImport,
    useCaseImportPreviewQuery,
    useCaseImportStatusQuery,
    useCaseSetsQuery,
    useConfirmCaseImportMutation,
    usePublishCaseSetMutation,
    type CaseCatalogType,
    type CaseImportConfirmResult,
    type CaseImportPreviewItem,
    type CaseImportSource,
} from '@/api/testCase';
import { getCaseErrorMessage, getImportResultLabel, getImportResultTag, getImportSourceLabel, isPublishNoChangesError } from './enums';
import { pruneBusinessCascadeByAvailable } from './businessCascade';
import { getCaseImportTargetErrors, type CaseImportTargetField } from './caseImportTarget';
import { detectImportSource } from './caseImportSource';

const MAX_IMPORT_FILE_SIZE = 20 * 1024 * 1024;
const IMPORT_SOURCES: CaseImportSource[] = ['MARKDOWN', 'MEEGLE', 'QCINFRA'];

type WizardStep = 'source' | 'preview' | 'result';
/** 第一步各字段的校验错误：显示在对应控件下方并标红（与需求新建同口径），不弹全局提示。 */
type SourceErrors = Partial<Record<'content' | CaseImportTargetField, string>>;

interface CaseImportWizardProps {
    open: boolean;
    onClose: () => void;
    spaceId: string;
    /** 列表筛选 / 当前集合的业务线：既有集合按此过滤，新建集合以此为默认业务线。 */
    businessId?: string;
    /** 能力位 available_business_ids：新建集合的业务线级联按此裁剪（与新建集合弹窗一致）。 */
    availableBusinessIds: string[];
    catalogType: CaseCatalogType;
    defaultModuleId?: string;
    /** 预选的既有目标集合（脑图空集合起步卡片等入口传入）。 */
    defaultTargetSetId?: string;
}

/**
 * 导入向导三步弹窗：①来源（粘贴任何东西 + 拖入 .md 文件，轻量识别可手动切换；目标选已有集合或新建）
 * → ②提交后轮询至 PREVIEW，展示「识别为 XX，N 条用例」+ stats + items（CONFLICT 行提示本期转冲突待处理）
 * → ③「仅导入 / 导入并发布」后展示 created/conflicts/pending_fix 与「打开脑图」。
 * 选「新建集合」时后端在开始解析时即建集合：解析失败/取消时明确提示残留集合。
 */
export function CaseImportWizard({ open, onClose, spaceId, businessId, availableBusinessIds, catalogType, defaultModuleId, defaultTargetSetId }: CaseImportWizardProps) {
    const { t } = useTranslation();
    const navigate = useNavigate();
    const confirmMutation = useConfirmCaseImportMutation();
    const publishMutation = usePublishCaseSetMutation();

    const [step, setStep] = useState<WizardStep>('source');
    const [content, setContent] = useState('');
    const [sourceOverride, setSourceOverride] = useState<CaseImportSource | null>(null);
    const [targetMode, setTargetMode] = useState<'existing' | 'new'>('existing');
    const [targetSetId, setTargetSetId] = useState('');
    const [newSetName, setNewSetName] = useState('');
    const [newSetBusinessId, setNewSetBusinessId] = useState(businessId ?? '');
    const [newSetRequirementItems, setNewSetRequirementItems] = useState<RelatedRequirementSelectionItem[]>([]);
    const [batchId, setBatchId] = useState('');
    const [submitting, setSubmitting] = useState(false);
    const [confirmMode, setConfirmMode] = useState<'only' | 'publish' | null>(null);
    /** 后端已受理后台提交（返回 IMPORTING）：此后 FAILED 视为导入失败而非解析失败。 */
    const [commitStarted, setCommitStarted] = useState(false);
    const [confirmResult, setConfirmResult] = useState<CaseImportConfirmResult | null>(null);
    /** 本次向导新建且尚未成功导入的集合名（解析失败/取消时提示残留，TC_M03_013） */
    const [createdSetName, setCreatedSetName] = useState('');
    const fileInputRef = useRef<HTMLInputElement | null>(null);
    const [sourceErrors, setSourceErrors] = useState<SourceErrors>({});
    const clearSourceError = (field: keyof SourceErrors) => setSourceErrors((prev) => (prev[field] ? { ...prev, [field]: undefined } : prev));
    const fieldStatus = (field: keyof SourceErrors) => (sourceErrors[field] ? { validateStatus: 'error' as const, help: sourceErrors[field] } : {});

    useEffect(() => {
        if (!open) return;
        setStep('source');
        setSourceErrors({});
        setContent('');
        setSourceOverride(null);
        setTargetMode('existing');
        setTargetSetId(defaultTargetSetId ?? '');
        setNewSetName('');
        setNewSetBusinessId(businessId ?? '');
        setNewSetRequirementItems([]);
        setBatchId('');
        setSubmitting(false);
        setConfirmMode(null);
        setCommitStarted(false);
        setConfirmResult(null);
        setCreatedSetName('');
    }, [businessId, defaultTargetSetId, open]);

    const detectedSource = useMemo(() => detectImportSource(content), [content]);
    const source = sourceOverride ?? detectedSource;

    const setsQuery = useCaseSetsQuery(
        { space_id: spaceId, business_id: businessId, catalog_type: catalogType, page: 1, page_size: 100 },
        open,
    );
    const targetSetOptions = useMemo(
        () => (setsQuery.data?.items ?? []).map((item) => ({ value: item.id, label: item.name })),
        [setsQuery.data?.items],
    );
    // 新建集合的业务线级联（与新建集合弹窗同源：useBusinessTreeQuery + Selectable 树），按能力位裁剪。
    const { data: businessTreeData, isLoading: isBusinessTreeLoading } = useBusinessTreeQuery(spaceId, { enabled: open && targetMode === 'new' });
    const businessCascadeOptions = useMemo(
        () => pruneBusinessCascadeByAvailable(
            getSelectableBusinessTreeCascaderOptions(businessTreeData?.list ?? []),
            availableBusinessIds,
        ),
        [availableBusinessIds, businessTreeData?.list],
    );

    const statusQuery = useCaseImportStatusQuery(batchId || undefined, {
        enabled: step === 'preview' && Boolean(batchId),
        // 解析与后台提交都靠轮询收敛（确认导入已改为后台执行，不再受 30s 请求超时限制）。
        refetchInterval: (query) => {
            const status = query.state.data?.status;
            return status === 'PARSING' || status === 'IMPORTING' || !query.state.data ? 1500 : false;
        },
    });
    const batchStatus = statusQuery.data?.status;
    const previewQuery = useCaseImportPreviewQuery(batchId || undefined, step === 'preview' && batchStatus === 'PREVIEW');

    const readDroppedFile = async (file: File) => {
        if (file.size > MAX_IMPORT_FILE_SIZE) {
            showNotification({ type: 'error', message: t('caseManagement.import.fileTooLarge') });
            return;
        }
        try {
            const text = await file.text();
            setContent(text);
            setSourceOverride(null);
            clearSourceError('content');
        } catch {
            showNotification({ type: 'error', message: t('caseManagement.import.readFileFailed') });
        }
    };

    const handleSubmitSource = async () => {
        const trimmed = content.trim();
        const normalizedNewName = newSetName.trim();
        // 内容与目标一次全校验，错误逐字段显示在控件下方
        const errors: SourceErrors = {};
        if (!trimmed) errors.content = t('caseManagement.import.contentRequired');
        else if (new Blob([trimmed]).size > MAX_IMPORT_FILE_SIZE) errors.content = t('caseManagement.import.fileTooLarge');
        const targetErrors = getCaseImportTargetErrors({
            targetMode,
            targetSetId,
            newSetName: normalizedNewName,
            newSetBusinessId,
            catalogType,
            newSetRequirementId: newSetRequirementItems[0]?.id,
        });
        for (const [field, key] of Object.entries(targetErrors)) errors[field as CaseImportTargetField] = t(key);
        if (Object.keys(errors).length > 0) {
            setSourceErrors(errors);
            return;
        }
        // 与新建集合同口径：树加载完成后原选择不可用（停用/不可见）→ 字段报错、清掉原选择并提示重选。
        if (targetMode === 'new' && businessTreeData && !resolveBusinessLineOptionSelection(businessCascadeOptions, newSetBusinessId)) {
            const message = t('caseManagement.create.businessUnavailable');
            setNewSetBusinessId('');
            setSourceErrors({ newSetBusinessId: message });
            showNotification({ type: 'warning', message });
            return;
        }
        setSourceErrors({});
        setSubmitting(true);
        try {
            const batch = await createCaseImport({
                source,
                content: source === 'MARKDOWN' ? trimmed : undefined,
                source_ref: source === 'MARKDOWN' ? undefined : trimmed,
                set_id: targetMode === 'existing' ? targetSetId : undefined,
                new_set: targetMode === 'new'
                    ? {
                        space_id: spaceId,
                        business_id: newSetBusinessId,
                        catalog_type: catalogType,
                        module_id: defaultModuleId,
                        requirement_id: newSetRequirementItems[0]?.id || undefined,
                        name: normalizedNewName,
                    }
                    : undefined,
            });
            setBatchId(batch.id);
            if (targetMode === 'new') setCreatedSetName(normalizedNewName);
            setStep('preview');
        } catch (error) {
            const message = getCaseErrorMessage(error);
            // 新集合重名：报在名称输入框下方（后端回建议名），同时提示
            if (targetMode === 'new' && getApiErrorCode(error) === 'CASE_NAME_DUPLICATE') setSourceErrors({ newSetName: message });
            showNotification({ type: 'error', message });
        } finally {
            setSubmitting(false);
        }
    };

    /** 导入完成后的收尾：进结果页，按需发布（发布 = confirm 完成后再调 publish，TC_M03_022）。 */
    const finishConfirm = async (result: CaseImportConfirmResult, publishAfter: boolean) => {
        try {
            setConfirmResult(result);
            setCreatedSetName('');
            setStep('result');
            if (publishAfter) {
                const setId = statusQuery.data?.set_id;
                if (setId) {
                    try {
                        const published = await publishMutation.mutateAsync({ id: setId });
                        showNotification({ type: 'success', message: t('caseManagement.mindmap.publishSuccess', { version: published.version }) });
                    } catch (error) {
                        showNotification({
                            type: isPublishNoChangesError(error) ? 'information' : 'warning',
                            message: isPublishNoChangesError(error)
                                ? t('caseManagement.mindmap.publishNoChanges')
                                : t('caseManagement.import.publishAfterFailed', { message: getCaseErrorMessage(error) }),
                        });
                    }
                }
            }
        } finally {
            setConfirmMode(null);
        }
    };

    /** 仅导入 / 导入并发布：后端在短等待内完成即直接返回结果；超时返回 IMPORTING 转后台提交，收敛由下方轮询 effect 接手。 */
    const handleConfirm = async (publishAfter: boolean) => {
        if (!batchId || confirmMode) return;
        setConfirmMode(publishAfter ? 'publish' : 'only');
        try {
            const result = await confirmMutation.mutateAsync(batchId);
            if (result.status === 'IMPORTING') {
                setCommitStarted(true);
                void statusQuery.refetch();
                return;
            }
            await finishConfirm(result, publishAfter);
        } catch (error) {
            showNotification({ type: 'error', message: getCaseErrorMessage(error) });
            setConfirmMode(null);
        }
    };

    // 后台提交收敛：批次离开 IMPORTING 后进结果页（或提示失败），同一批次只收尾一次。
    const finishedBatchRef = useRef('');
    useEffect(() => {
        const data = statusQuery.data;
        if (!confirmMode || !commitStarted || !batchId || !data || data.id !== batchId) return;
        if (data.status === 'PARSING' || data.status === 'PREVIEW' || data.status === 'IMPORTING') return;
        if (finishedBatchRef.current === batchId) return;
        finishedBatchRef.current = batchId;
        if (data.status === 'FAILED') {
            showNotification({ type: 'error', message: `${t('caseManagement.import.importFailed')}${data.stats?.error ? `：${data.stats.error}` : ''}` });
            setConfirmMode(null);
            return;
        }
        void finishConfirm(
            { id: data.id, status: data.status, created: data.stats?.created ?? 0, conflicts: data.stats?.conflict ?? 0, pending_fix: data.stats?.pending_fix ?? 0 },
            confirmMode === 'publish',
        );
        // finishConfirm 以触发时刻的闭包为准，不列入依赖
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [batchId, commitStarted, confirmMode, statusQuery.data]);

    /** 关闭/取消：新建集合已创建但未完成导入时提示残留（后端在开始解析时即建集合）。 */
    const handleClose = () => {
        if (createdSetName && !confirmResult) {
            showNotification({ type: 'warning', message: t('caseManagement.import.newSetResidualToast', { name: createdSetName }) });
        }
        onClose();
    };

    const handleOpenMindmap = () => {
        const setId = statusQuery.data?.set_id;
        if (!setId) return;
        onClose();
        navigate(`/test-cases/sets/${encodeURIComponent(setId)}${spaceId ? `?spaceId=${encodeURIComponent(spaceId)}` : ''}`);
    };

    const previewColumns = useMemo<DataTableColumnDef<CaseImportPreviewItem>[]>(() => [
        {
            id: 'idx',
            header: t('caseManagement.import.colIdx'),
            cell: ({ row }) => <span className="text-[13px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">{row.original.idx + 1}</span>,
            meta: { width: 56 },
        },
        {
            id: 'title',
            header: t('caseManagement.import.colTitle'),
            cell: ({ row }) => (
                <span className="inline-flex min-w-0 items-center gap-1 text-[13px] text-[var(--color-text-text-primary,var(--app-text))]">
                    <span className="truncate" title={row.original.data.title}>{row.original.data.title}</span>
                    {row.original.warnings?.length ? (
                        <Tooltip label={row.original.warnings.join('；')} withinPortal>
                            <span className="inline-flex shrink-0 text-[var(--color-function-warning,#f79009)]">
                                <AlertTriangle size={13} aria-hidden />
                            </span>
                        </Tooltip>
                    ) : null}
                </span>
            ),
            meta: { minWidth: 220, ellipsis: true },
        },
        {
            id: 'group',
            header: t('caseManagement.import.colGroup'),
            cell: ({ row }) => (
                <span className="truncate text-[13px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]" title={(row.original.group_path ?? []).join(' / ')}>
                    {(row.original.group_path ?? []).join(' / ') || t('caseManagement.common.none')}
                </span>
            ),
            meta: { width: 200, ellipsis: true },
        },
        {
            id: 'result',
            header: t('caseManagement.import.colResult'),
            cell: ({ row }) => {
                const style = getImportResultTag(row.original.result);
                return (
                    <span className="inline-flex items-center gap-2">
                        <Tag variant={style.variant} tone={style.tone}>{getImportResultLabel(row.original.result)}</Tag>
                        {row.original.result === 'CONFLICT' ? (
                            <span className="text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">
                                {t('caseManagement.import.conflictHint')}
                            </span>
                        ) : null}
                    </span>
                );
            },
            meta: { width: 220 },
        },
    ], [t]);

    const steps: { key: WizardStep; label: string }[] = [
        { key: 'source', label: t('caseManagement.import.stepSource') },
        { key: 'preview', label: t('caseManagement.import.stepPreview') },
        { key: 'result', label: t('caseManagement.import.stepResult') },
    ];
    const stepIndex = steps.findIndex((item) => item.key === step);

    const previewStats = previewQuery.data?.stats ?? statusQuery.data?.stats;

    return (
        <Modal
            opened={open}
            title={t('caseManagement.import.title')}
            onClose={handleClose}
            closeOnClickOutside={false}
            closeOnEscape={!submitting && confirmMode === null}
            type="lg"
        >
            <div className="flex items-center gap-2 px-1 pb-3">
                {steps.map((item, index) => (
                    <div key={item.key} className="flex items-center gap-2">
                        <span
                            className={`flex size-5 items-center justify-center rounded-full text-[11px] ${index <= stepIndex
                                ? 'bg-[var(--color-text-text-primary,var(--app-text))] text-[var(--color-bg-primary,var(--app-surface))]'
                                : 'bg-[var(--color-bg-tertiary,rgba(0,0,0,0.08))] text-[var(--color-text-text-secondary,var(--app-text-muted))]'}`}
                        >
                            {index + 1}
                        </span>
                        <span className={`text-[13px] ${index <= stepIndex
                            ? 'text-[var(--color-text-text-primary,var(--app-text))]'
                            : 'text-[var(--color-text-text-tertiary,var(--app-text-muted))]'}`}
                        >
                            {item.label}
                        </span>
                        {index < steps.length - 1 ? (
                            <span className="h-px w-8 bg-[var(--color-line-divider-strong,var(--app-border))]" />
                        ) : null}
                    </div>
                ))}
            </div>

            {step === 'source' ? (
                <Form component={false} layout="vertical" requiredMark={false}>
                <div className="flex flex-col gap-4 px-1">
                    <div
                        onDragOver={(event) => event.preventDefault()}
                        onDrop={(event) => {
                            event.preventDefault();
                            const file = event.dataTransfer.files?.[0];
                            if (file) void readDroppedFile(file);
                        }}
                    >
                        <FeedbackFormItem {...fieldStatus('content')} className="!mb-0">
                            <Textarea
                                value={content}
                                onChange={(event) => {
                                    setContent(event.currentTarget.value);
                                    setSourceOverride(null);
                                    clearSourceError('content');
                                }}
                                placeholder={t('caseManagement.import.pastePlaceholder')}
                                resize="none"
                                className="w-full"
                                style={{ height: 180, minHeight: 180 }}
                            />
                        </FeedbackFormItem>
                        <input
                            ref={fileInputRef}
                            type="file"
                            accept=".md,.markdown,text/markdown,text/plain"
                            className="hidden"
                            onChange={(event) => {
                                const file = event.currentTarget.files?.[0];
                                if (file) void readDroppedFile(file);
                                event.currentTarget.value = '';
                            }}
                        />
                    </div>
                    <div className="flex flex-wrap items-center gap-3">
                        <span className="text-[13px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                            {t('caseManagement.import.detectedAs', { source: getImportSourceLabel(detectedSource) })}
                        </span>
                        <Select
                            data={IMPORT_SOURCES.map((item) => ({ value: item, label: getImportSourceLabel(item) }))}
                            value={source}
                            onChange={(value: string | null) => setSourceOverride((value as CaseImportSource) ?? null)}
                            allowDeselect={false}
                            className="w-[180px]"
                        />
                        <Button type="text" size="xs" h={28} px={8} onClick={() => fileInputRef.current?.click()}>
                            {t('caseManagement.import.pickFile')}
                        </Button>
                    </div>
                    <div className="flex flex-col gap-2">
                        <span className="text-[13px] font-medium text-[var(--color-text-text-primary,var(--app-text))]">
                            {t('caseManagement.import.targetLabel')}
                        </span>
                        <Radio.Group
                            value={targetMode}
                            onChange={(value: string) => {
                                setTargetMode(value === 'new' ? 'new' : 'existing');
                                // 换目标方式后另一侧的字段报错不再适用
                                setSourceErrors((prev) => ({ content: prev.content }));
                            }}
                        >
                            <div className="flex items-center gap-6">
                                <Radio value="existing" label={t('caseManagement.import.targetExisting')} />
                                <Radio value="new" label={t('caseManagement.import.targetNew')} />
                            </div>
                        </Radio.Group>
                        {targetMode === 'existing' ? (
                            <FeedbackFormItem {...fieldStatus('targetSetId')} className="!mb-0">
                                <Select
                                    data={targetSetOptions}
                                    value={targetSetId || null}
                                    onChange={(value: string | null) => {
                                        setTargetSetId(value ?? '');
                                        clearSourceError('targetSetId');
                                    }}
                                    placeholder={t('caseManagement.import.targetSetPlaceholder')}
                                    allowDeselect={false}
                                    searchable
                                    className="w-full"
                                />
                            </FeedbackFormItem>
                        ) : (
                            <div className="flex flex-col gap-2">
                                <FeedbackFormItem {...fieldStatus('newSetName')} className="!mb-0">
                                    <Input
                                        size="md"
                                        maxLength={128}
                                        value={newSetName}
                                        onChange={(event) => {
                                            setNewSetName(event.currentTarget.value);
                                            clearSourceError('newSetName');
                                        }}
                                        placeholder={t('caseManagement.import.newSetNamePlaceholder')}
                                        className="w-full"
                                    />
                                </FeedbackFormItem>
                                {/* 与新建集合弹窗同一控件：业务线级联按能力位裁剪。原先只能继承列表筛选，
                                    筛选「全部业务线」时新建集合拿不到业务线，误报「请选择目标集合或填写新集合名称」。 */}
                                <FeedbackFormItem {...fieldStatus('newSetBusinessId')} className="!mb-0">
                                    <BusinessLineCascader
                                        options={businessCascadeOptions}
                                        value={newSetBusinessId || undefined}
                                        loading={isBusinessTreeLoading}
                                        placeholder={t('caseManagement.list.businessPlaceholder')}
                                        searchable
                                        allowClear={false}
                                        withinPortal
                                        matchTriggerWidth
                                        zIndex={300}
                                        onChange={(next) => {
                                            setNewSetBusinessId(next ?? '');
                                            clearSourceError('newSetBusinessId');
                                        }}
                                    />
                                </FeedbackFormItem>
                                {catalogType === 'REQUIREMENT' ? (
                                    /* 与 BUG 管理/新建集合弹窗同一控件：按可见范围搜索需求（字段自带行内标签） */
                                    <FeedbackFormItem {...fieldStatus('newSetRequirement')} className="!mb-0 [&_.form-field-feedback>*]:!w-full">
                                        <RelatedRequirementsSidebarField
                                            selectedRequirements={newSetRequirementItems}
                                            multiple={false}
                                            fitDropdownToField
                                            onChange={(ids) => {
                                                if (ids.length === 0) setNewSetRequirementItems([]);
                                            }}
                                            onChangeItems={(items) => {
                                                setNewSetRequirementItems(items);
                                                clearSourceError('newSetRequirement');
                                            }}
                                        />
                                    </FeedbackFormItem>
                                ) : null}
                            </div>
                        )}
                    </div>
                </div>
                </Form>
            ) : null}

            {step === 'preview' ? (
                <div className="flex min-h-[240px] flex-col gap-3 px-1">
                    {batchStatus === 'FAILED' ? (
                        <div className="flex flex-col gap-2">
                            <EmptyState label={`${t(commitStarted ? 'caseManagement.import.importFailed' : 'caseManagement.import.parseFailed')}${statusQuery.data?.stats?.error ? `：${statusQuery.data.stats.error}` : ''}`} />
                            {createdSetName ? (
                                <div className="text-center text-[12px] text-[var(--color-function-warning,#f79009)]">
                                    {t('caseManagement.import.newSetResidualHint', { name: createdSetName })}
                                </div>
                            ) : null}
                        </div>
                    ) : batchStatus !== 'PREVIEW' ? (
                        <div className="flex flex-1 items-center justify-center gap-2 text-[13px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                            <InlineLoading />
                            {t(batchStatus === 'IMPORTING' ? 'caseManagement.import.importing' : 'caseManagement.import.parsing')}
                        </div>
                    ) : previewQuery.isLoading ? (
                        <SectionLoading />
                    ) : previewQuery.isError ? (
                        <EmptyState label={getCaseErrorMessage(previewQuery.error)} />
                    ) : (
                        <>
                            {/* 识别回显补条数（TC_M01_001/M03_001）：条数在解析完成（PREVIEW）后才有 */}
                            <div className="text-[13px] text-[var(--color-text-text-primary,var(--app-text))]">
                                {t('caseManagement.import.detectedAsWithCount', {
                                    source: getImportSourceLabel(statusQuery.data?.source ?? source),
                                    count: previewStats?.total ?? previewQuery.data?.items.length ?? 0,
                                })}
                            </div>
                            <div className="flex flex-wrap items-center gap-2 text-[13px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                                <span>
                                    {t('caseManagement.import.statsSummary', {
                                        total: previewStats?.total ?? previewQuery.data?.items.length ?? 0,
                                        created: previewStats?.created ?? 0,
                                        conflict: previewStats?.conflict ?? 0,
                                        pending: previewStats?.pending_fix ?? 0,
                                    })}
                                </span>
                                {/* 重复候选数（TC_M03_009）：后端 stats.conflict 即疑似重复，单列醒目提示 */}
                                {previewStats?.conflict ? (
                                    <Tag variant="status" tone="warning">
                                        {t('caseManagement.import.duplicateCount', { count: previewStats.conflict })}
                                    </Tag>
                                ) : null}
                            </div>
                            <div className="max-h-[360px] overflow-y-auto">
                                <DataTable
                                    data={previewQuery.data?.items ?? []}
                                    columns={previewColumns}
                                    getRowId={(item) => String(item.idx)}
                                    empty={<EmptyState />}
                                    bordered={false}
                                />
                            </div>
                        </>
                    )}
                </div>
            ) : null}

            {step === 'result' && confirmResult ? (
                <div className="flex flex-col gap-3 px-1 py-4">
                    <div className="text-[15px] font-semibold text-[var(--color-text-text-primary,var(--app-text))]">
                        {t('caseManagement.import.resultTitle')}
                    </div>
                    <div className="flex flex-col gap-1 text-[13px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                        <span>{t('caseManagement.import.resultCreated', { count: confirmResult.created })}</span>
                        <span>{t('caseManagement.import.resultConflicts', { count: confirmResult.conflicts })}</span>
                        <span>{t('caseManagement.import.resultPendingFix', { count: confirmResult.pending_fix })}</span>
                    </div>
                </div>
            ) : null}

            <Modal.Footer>
                <div className="flex w-full justify-end gap-2">
                    {step === 'source' ? (
                        <>
                            <Button type="secondary" h={32} px={16} radius={99} onClick={handleClose}>{t('caseManagement.common.cancel')}</Button>
                            <Button type="primary" h={32} px={16} radius={99} loading={submitting} onClick={() => void handleSubmitSource()}>
                                {t('caseManagement.import.submit')}
                            </Button>
                        </>
                    ) : null}
                    {step === 'preview' ? (
                        <>
                            <Button type="secondary" h={32} px={16} radius={99} disabled={confirmMode !== null} onClick={() => setStep('source')}>
                                {t('caseManagement.common.cancel')}
                            </Button>
                            <Button
                                type="secondary"
                                h={32}
                                px={16}
                                radius={99}
                                disabled={batchStatus !== 'PREVIEW' || confirmMode === 'publish'}
                                loading={confirmMode === 'only'}
                                onClick={() => void handleConfirm(false)}
                            >
                                {t('caseManagement.import.confirmOnly')}
                            </Button>
                            <Button
                                type="primary"
                                h={32}
                                px={16}
                                radius={99}
                                disabled={batchStatus !== 'PREVIEW' || confirmMode === 'only'}
                                loading={confirmMode === 'publish'}
                                onClick={() => void handleConfirm(true)}
                            >
                                {t('caseManagement.import.confirmAndPublish')}
                            </Button>
                        </>
                    ) : null}
                    {step === 'result' ? (
                        <>
                            <Button type="secondary" h={32} px={16} radius={99} onClick={handleClose}>{t('caseManagement.common.close')}</Button>
                            <Button type="primary" h={32} px={16} radius={99} disabled={!statusQuery.data?.set_id} onClick={handleOpenMindmap}>
                                {t('caseManagement.import.openMindmap')}
                            </Button>
                        </>
                    ) : null}
                </div>
            </Modal.Footer>
        </Modal>
    );
}
