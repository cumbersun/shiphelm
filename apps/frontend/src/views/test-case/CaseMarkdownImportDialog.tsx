import { useEffect, useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router-dom';
import { useQueryClient } from '@tanstack/react-query';
import { Form } from 'antd';
import { Button, Input, Modal, Select, Textarea, showNotification } from '@gate/gate-ui';
import { MANAGEMENT_FORM_CLASS_NAME, MANAGEMENT_FORM_GATE_CONTROL_CLASS_NAMES } from '@/components/advanced-entity/managementFormStyles';
import { MANAGEMENT_TOOLBAR_BUTTON_CLASS_NAME } from '@/components/advanced-entity/managementListStyles';
import { FeedbackFormItem, RequiredFieldLabel } from '@/ui/FormFieldFeedback';
import { IconUpload } from '@/ui/icons';
import { scrollToFirstFormError } from '@/utils/formScroll';
import { getApiErrorCode } from '@/utils/request';
import {
    getSelectableBusinessTreeCascaderOptions,
    resolveBusinessLineOptionSelection,
    useBusinessTreeQuery,
} from '@/api/parentBusinessApi';
import { BusinessLineCascader } from '@/components/BusinessLineCascader';
import type { RelatedRequirementSelectionItem } from '@/views/requirement-lifecycle/RelatedRequirementsSidebarField';
import { fetchCaseImport, getCaseApiErrorData, importCaseMarkdown, type CaseImportStatus, type CaseMarkdownWorkflow } from '@/api/testCase';
import { CaseRequirementPicker } from './CaseRequirementPicker';
import { getCaseErrorMessage } from './enums';
import { pruneBusinessCascadeByAvailable } from './businessCascade';

const MAX_IMPORT_FILE_SIZE = 20 * 1024 * 1024;
const FORM_ITEM_CLASS_NAME = '!mb-0';

/** 整段内容就是一个链接：按 source_ref 交后端拉取 download-markdown 原文。 */
function looksLikeLink(content: string): boolean {
    return /^https?:\/\/\S+$/i.test(content.trim());
}

const IMPORT_POLL_INTERVAL_MS = 1000;
const IMPORT_POLL_TIMEOUT_MS = 180_000;

/** 普通用例集通道：后端在后台解析并确认，这里等导入批次走到终态；超时返回 null（导入仍在后台继续）。 */
async function waitImportSettled(importId: string): Promise<CaseImportStatus | null> {
    const deadline = Date.now() + IMPORT_POLL_TIMEOUT_MS;
    while (Date.now() < deadline) {
        const status = await fetchCaseImport(importId);
        if (status.status === 'DONE' || status.status === 'FAILED' || status.status === 'AWAITING_RESOLUTION') return status;
        await new Promise((resolve) => setTimeout(resolve, IMPORT_POLL_INTERVAL_MS));
    }
    return null;
}

interface CaseMarkdownImportFormValues {
    content: string;
    name: string;
    workflow: CaseMarkdownWorkflow | '';
    businessId?: string;
    requirementItems: RelatedRequirementSelectionItem[];
}

const IMPORT_FORM_INITIAL_VALUES: CaseMarkdownImportFormValues = {
    content: '',
    name: '',
    workflow: '',
    businessId: undefined,
    requirementItems: [],
};

/** 能定位到字段的服务端错误：内容解析 / 拉取 / 超限报在「导入内容」，业务线未开通报在业务线（同时提示）。 */
function importErrorField(error: unknown): keyof CaseMarkdownImportFormValues | undefined {
    const code = getApiErrorCode(error);
    if (code === 'CASE_MARKDOWN_PARSE_FAILED' || code === 'CASE_MARKDOWN_FETCH_FAILED' || code === 'CASE_IMPORT_TOO_LARGE') return 'content';
    // 「无法识别的用例格式」是参数类错误，后端在 valid_values 里带回支持的方言
    if (code === 'CASE_INVALID_PARAM' && getCaseApiErrorData(error).valid_values?.includes('case_design')) return 'content';
    if (code === 'CASE_BUSINESS_NOT_ENABLED') return 'businessId';
    // 新版生成的用例会导入成普通用例集，普通用例集必须关联需求
    if (code === 'CASE_IMPORT_REQUIREMENT_REQUIRED') return 'requirementItems';
    return undefined;
}

interface CaseMarkdownImportDialogProps {
    open: boolean;
    onClose: () => void;
    spaceId: string;
    /** 列表筛选的业务线：作为归属默认值。 */
    businessId?: string;
    /** 列表当前模块：业务线未改时作为集合归属模块，否则归「未分类」。 */
    moduleId?: string;
    /** 能力位 available_business_ids：业务线级联按此裁剪。 */
    availableBusinessIds: string[];
}

/**
 * 导入 Markdown 即新建用例集（技术方案 §21）：粘贴 Markdown / 拖入 .md / 粘贴 qc-infra 链接 →
 * POST /api/case-docs → 成功即跳转集合脑图页。正文原样提交（不 trim），落库 sha256 与文件一致。
 * 校验与需求新建同一套：错误显示在字段下方并标红，不弹全局提示。
 * 2026-12-02：内容是 md 集合存不了、导入向导认得的格式（ai-test-kit 新版、Multica 等）时，后端改建普通用例集并在后台导入
 * （请求带 structured_fallback）；这里等导入批次结束再跳转，用户不用另找「粘贴导入」。
 */
export function CaseMarkdownImportDialog({ open, onClose, spaceId, businessId, moduleId, availableBusinessIds }: CaseMarkdownImportDialogProps) {
    const { t } = useTranslation();
    const navigate = useNavigate();
    const queryClient = useQueryClient();
    const [form] = Form.useForm<CaseMarkdownImportFormValues>();
    const [submitting, setSubmitting] = useState(false);
    const fileInputRef = useRef<HTMLInputElement | null>(null);
    // 等后台导入期间弹窗可能已被关掉：关掉后只提示结果，不再替用户跳转
    const openRef = useRef(open);
    openRef.current = open;

    useEffect(() => {
        if (!open) return;
        form.resetFields();
        form.setFieldsValue({ businessId: businessId || undefined });
        setSubmitting(false);
    }, [businessId, form, open]);

    const { data: businessTreeData, isLoading: isBusinessTreeLoading } = useBusinessTreeQuery(spaceId, { enabled: open && Boolean(spaceId) });
    const businessCascadeOptions = useMemo(
        () => pruneBusinessCascadeByAvailable(
            getSelectableBusinessTreeCascaderOptions(businessTreeData?.list ?? []),
            availableBusinessIds,
        ),
        [availableBusinessIds, businessTreeData?.list],
    );

    const readDroppedFile = async (file: File) => {
        if (file.size > MAX_IMPORT_FILE_SIZE) {
            showNotification({ type: 'error', message: t('caseManagement.markdown.fileTooLarge') });
            return;
        }
        try {
            const text = await file.text();
            // 读入即替换内容，并清掉内容字段上已有的报错
            form.setFields([{ name: 'content', value: text, errors: [] }]);
            // 集合名留空时用文件名兜底（去扩展名）；后端再按一级标题兜底。
            if (!form.getFieldValue('name')) form.setFieldValue('name', file.name.replace(/\.(md|markdown|txt)$/i, ''));
        } catch {
            showNotification({ type: 'error', message: t('caseManagement.markdown.readFileFailed') });
        }
    };

    const handleFinish = async (values: CaseMarkdownImportFormValues) => {
        const content = values.content ?? '';
        const selectedBusinessId = values.businessId ?? '';
        // 与需求新建同口径：树加载完成后原选择不可用（停用 / 不可见）→ 字段报错并提示重选。
        if (businessTreeData && !resolveBusinessLineOptionSelection(businessCascadeOptions, selectedBusinessId)) {
            const message = t('caseManagement.create.businessUnavailable');
            form.setFields([{ name: 'businessId', value: undefined, errors: [message] }]);
            showNotification({ type: 'warning', message });
            return;
        }
        const asLink = looksLikeLink(content);
        setSubmitting(true);
        try {
            const result = await importCaseMarkdown({
                md: asLink ? undefined : content,
                source_ref: asLink ? content.trim() : undefined,
                requirement_name: values.name?.trim() || undefined,
                workflow: values.workflow || undefined,
                space_id: spaceId || undefined,
                business_id: selectedBusinessId,
                module_id: selectedBusinessId === businessId ? moduleId : undefined,
                requirement_id: values.requirementItems?.[0]?.id || undefined,
                structured_fallback: true,
            });
            void queryClient.invalidateQueries({ queryKey: ['case-sets'] });
            void queryClient.invalidateQueries({ queryKey: ['case-modules'] });
            const setPath = `/test-cases/sets/${encodeURIComponent(result.id)}${spaceId ? `?spaceId=${encodeURIComponent(spaceId)}` : ''}`;
            if (result.structured && result.import_id) {
                // 普通用例集已建好，用例在后台导入：等批次结束再跳转，导入结果在提示里说清
                showNotification({ type: 'information', message: t('caseManagement.markdown.importStructuredRunning', { count: result.case_count }) });
                const settled = await waitImportSettled(result.import_id);
                void queryClient.invalidateQueries({ queryKey: ['case-sets'] });
                if (!settled) {
                    showNotification({ type: 'warning', message: t('caseManagement.markdown.importStructuredTimeout') });
                } else if (settled.status === 'FAILED') {
                    showNotification({ type: 'error', message: t('caseManagement.markdown.importStructuredFailed', { reason: settled.stats?.error ?? '' }) });
                } else {
                    const pending = settled.stats?.pending_fix ?? 0;
                    const count = (settled.stats?.created ?? 0) + pending;
                    showNotification({
                        type: 'success',
                        message: t(pending > 0 ? 'caseManagement.markdown.importStructuredSuccessPending' : 'caseManagement.markdown.importStructuredSuccess', { count, pending }),
                    });
                }
                if (openRef.current) {
                    onClose();
                    navigate(setPath);
                }
                return;
            }
            // 认不出用例格式时后端按纯文档保存：照样建集合，提示一句是按文档存的
            showNotification(result.case_format === 'plain'
                ? { type: 'information', message: t('caseManagement.markdown.importPlainSuccess', { version: result.doc_version }) }
                : { type: 'success', message: t('caseManagement.markdown.importSuccess', { version: result.doc_version, count: result.case_count }) });
            onClose();
            navigate(setPath);
        } catch (error) {
            const message = getCaseErrorMessage(error);
            const field = importErrorField(error);
            if (field) form.setFields([{ name: field, errors: [message] }]);
            showNotification({ type: 'error', message });
        } finally {
            setSubmitting(false);
        }
    };

    return (
        <Form<CaseMarkdownImportFormValues>
            form={form}
            name="caseMarkdownImport"
            component={false}
            layout="vertical"
            requiredMark={false}
            initialValues={IMPORT_FORM_INITIAL_VALUES}
            onFinish={(values) => void handleFinish(values)}
            onFinishFailed={(errorInfo) => scrollToFirstFormError(form, errorInfo)}
        >
            <Modal
                opened={open}
                title={t('caseManagement.markdown.importTitle')}
                onClose={onClose}
                closeOnClickOutside={!submitting}
                closeOnEscape={!submitting}
                type="md"
            >
                <div className={`${MANAGEMENT_FORM_CLASS_NAME} gap-6 px-1 py-2`}>
                    <div
                        className="flex flex-col gap-2"
                        onDragOver={(event) => event.preventDefault()}
                        onDrop={(event) => {
                            event.preventDefault();
                            const file = event.dataTransfer.files?.[0];
                            if (file) void readDroppedFile(file);
                        }}
                    >
                        <FeedbackFormItem
                            name="content"
                            label={<RequiredFieldLabel>{t('caseManagement.markdown.contentLabel')}</RequiredFieldLabel>}
                            rules={[
                                { required: true, whitespace: true, message: t('caseManagement.markdown.contentRequired') },
                                {
                                    validator: async (_, value?: string) => {
                                        if (value && new Blob([value]).size > MAX_IMPORT_FILE_SIZE) throw new Error(t('caseManagement.markdown.fileTooLarge'));
                                    },
                                },
                            ]}
                            className={FORM_ITEM_CLASS_NAME}
                        >
                            <Textarea
                                placeholder={t('caseManagement.markdown.pastePlaceholder')}
                                rows={12}
                                className="w-full font-mono text-[12px]"
                            />
                        </FeedbackFormItem>
                        <input
                            ref={fileInputRef}
                            type="file"
                            accept=".md,.markdown,.txt,text/markdown"
                            className="hidden"
                            onChange={(event) => {
                                const file = event.currentTarget.files?.[0];
                                if (file) void readDroppedFile(file);
                                event.currentTarget.value = '';
                            }}
                        />
                        <div>
                            <Button type="secondary" size="xs" h={32} px={12} radius={99} leftSection={<IconUpload size={14} stroke={1.5} aria-hidden />} className={MANAGEMENT_TOOLBAR_BUTTON_CLASS_NAME} onClick={() => fileInputRef.current?.click()}>
                                {t('caseManagement.markdown.pickFile')}
                            </Button>
                        </div>
                    </div>
                    <div className="grid grid-cols-2 gap-x-3 gap-y-6">
                        <FeedbackFormItem name="name" label={t('caseManagement.markdown.name')} className={FORM_ITEM_CLASS_NAME}>
                            <Input
                                placeholder={t('caseManagement.markdown.namePlaceholder')}
                                maxLength={120}
                                classNames={MANAGEMENT_FORM_GATE_CONTROL_CLASS_NAMES}
                            />
                        </FeedbackFormItem>
                        <FeedbackFormItem name="workflow" label={t('caseManagement.markdown.workflow')} className={FORM_ITEM_CLASS_NAME}>
                            <Select
                                data={[
                                    { value: '', label: t('caseManagement.markdown.workflowAuto') },
                                    { value: 'ui', label: t('caseManagement.markdown.workflowUI') },
                                    { value: 'api', label: t('caseManagement.markdown.workflowAPI') },
                                ]}
                                allowDeselect={false}
                                classNames={MANAGEMENT_FORM_GATE_CONTROL_CLASS_NAMES}
                                className="w-full"
                            />
                        </FeedbackFormItem>
                    </div>
                    <FeedbackFormItem
                        name="businessId"
                        label={<RequiredFieldLabel>{t('caseManagement.markdown.business')}</RequiredFieldLabel>}
                        rules={[{ required: true, message: t('caseManagement.markdown.businessRequired') }]}
                        className={FORM_ITEM_CLASS_NAME}
                    >
                        <BusinessLineCascader
                            options={businessCascadeOptions}
                            loading={isBusinessTreeLoading}
                            placeholder={t('caseManagement.markdown.businessPlaceholder')}
                            searchable
                            withinPortal
                            matchTriggerWidth
                            zIndex={300}
                        />
                    </FeedbackFormItem>
                    {/* 与新建集合抽屉 / 导入向导同一控件：按可见范围搜索需求 */}
                    <FeedbackFormItem
                        name="requirementItems"
                        label={t('caseManagement.markdown.requirement')}
                        className={`${FORM_ITEM_CLASS_NAME} [&_.form-field-feedback>*]:!w-full`}
                    >
                        <CaseRequirementPicker />
                    </FeedbackFormItem>
                </div>
                <Modal.Footer>
                    <div className="flex w-full justify-end gap-2">
                        <Button type="secondary" size="md" h={40} disabled={submitting} onClick={onClose}>{t('caseManagement.common.cancel')}</Button>
                        <Button type="primary" size="md" h={40} loading={submitting} onClick={() => form.submit()}>
                            {t('caseManagement.markdown.submit')}
                        </Button>
                    </div>
                </Modal.Footer>
            </Modal>
        </Form>
    );
}
