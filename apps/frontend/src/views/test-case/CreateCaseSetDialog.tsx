import { useEffect, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Form } from 'antd';
import { Button, Input, Select, showNotification } from '@gate/gate-ui';
import { useDebounce } from 'ahooks';
import { RightDrawer, UserSelect, type UserPickerOption } from '@/ui';
import { FeedbackFormItem, RequiredFieldLabel } from '@/ui/FormFieldFeedback';
import { IconX } from '@/ui/icons';
import { scrollToFirstFormError } from '@/utils/formScroll';
import { getApiErrorCode } from '@/utils/request';
import { useUsersQuery } from '@/api/requirementApi';
import {
    getSelectableBusinessTreeCascaderOptions,
    resolveBusinessLineOptionSelection,
    useBusinessTreeQuery,
} from '@/api/parentBusinessApi';
import { BusinessLineCascader } from '@/components/BusinessLineCascader';
import {
    MANAGEMENT_FORM_BODY_CLASS_NAME,
    MANAGEMENT_FORM_CLASS_NAME,
    MANAGEMENT_FORM_GATE_CONTROL_CLASS_NAMES,
} from '@/components/advanced-entity/managementFormStyles';
import {
    REQUIREMENT_CREATE_FOOTER_CLASS_NAME,
    REQUIREMENT_CREATE_HEADER_CLASS_NAME,
    REQUIREMENT_CREATE_TITLE_CLASS_NAME,
} from '@/views/requirement-create/createRequirementFormLayout';
import type { RelatedRequirementSelectionItem } from '@/views/requirement-lifecycle/RelatedRequirementsSidebarField';
import {
    useCaseModulesQuery,
    useCreateCaseSetMutation,
    type CaseCatalogType,
    type CaseSetItem,
} from '@/api/testCase';
import { CaseRequirementPicker } from './CaseRequirementPicker';
import { CASE_CATALOG_TYPES, getCatalogTypeLabel, getCaseErrorMessage } from './enums';
import { pruneBusinessCascadeByAvailable } from './businessCascade';

interface CreateCaseSetDialogProps {
    open: boolean;
    onClose: () => void;
    spaceId: string;
    /** 能力位下发的可用业务线（§9.2：级联树按其裁剪）。 */
    availableBusinessIds: string[];
    defaultCatalog: CaseCatalogType;
    defaultBusinessId?: string;
    defaultModuleId?: string;
    onCreated?: (set: CaseSetItem) => void;
}

interface CreateCaseSetFormValues {
    catalog: CaseCatalogType;
    businessId?: string;
    moduleId: string;
    requirementItems: RelatedRequirementSelectionItem[];
    name: string;
    ownerIds: string[];
}

const USERS_PAGE_SIZE = 50;
/** 抽屉层级与需求新建抽屉一致；抽屉内浮层要压在抽屉（zIndex + 1）之上，取需求新建页同一数值。 */
const CREATE_DRAWER_Z_INDEX = 1002;
const CREATE_DRAWER_DROPDOWN_Z_INDEX = 1200;
/**
 * 抽屉宽度：业务线级联展开到三级时面板约 666px（首列 182 + 两列 240 + 分隔线），
 * 内容区（抽屉宽 − 左右各 32px 内边距）要装得下它，否则 portal 浮层会伸出抽屉。
 * 业务线浮层再按内容区宽度封顶，窄屏下列在面板内横向滚动，不会盖到抽屉外。
 */
const CREATE_DRAWER_WIDTH = 'min(760px, calc(100vw - 48px))';
const CREATE_DRAWER_FIELD_MAX_WIDTH = 'min(696px, calc(100vw - 112px))';
/** 能定位到字段的服务端错误：报在对应字段下方并同时提示（与需求新建同口径），其余只提示。 */
const SERVER_ERROR_FIELDS: Partial<Record<string, keyof CreateCaseSetFormValues>> = {
    CASE_NAME_DUPLICATE: 'name',
    CASE_MODULE_BUSINESS_MISMATCH: 'moduleId',
    CASE_BUSINESS_NOT_ENABLED: 'businessId',
};
const FORM_ITEM_CLASS_NAME = '!mb-0';

/**
 * 「新建用例集」右侧抽屉（与需求新建抽屉同一套头部 / 底栏 / 层级 / 表单校验）：
 * 资产分类 / 业务线 / 所属模块 / 关联需求 / 名称 / 负责人（可选）。
 * 业务线与关联需求与 BUG 管理同一套选择器：业务线走 BusinessLineCascader
 * （空间→一级→二级级联 + 搜索，按能力位裁剪），关联需求走 RelatedRequirementsSidebarField
 * （按可见范围搜索需求，展示标题而非裸 id）。
 */
export function CreateCaseSetDialog(props: CreateCaseSetDialogProps) {
    const createMutation = useCreateCaseSetMutation();
    return (
        <RightDrawer
            dataNodeId="case-set-create-drawer"
            open={props.open}
            onOpenChange={(next) => {
                if (!next) props.onClose();
            }}
            width={CREATE_DRAWER_WIDTH}
            zIndex={CREATE_DRAWER_Z_INDEX}
            closeOnClickOutside={false}
            closeOnEscape={!createMutation.isPending}
        >
            {/* 抽屉每次打开都重新挂载表单：初始值取当次页面上下文，上一次的输入与报错不会残留 */}
            <CreateCaseSetForm {...props} createMutation={createMutation} />
        </RightDrawer>
    );
}

type CreateCaseSetFormProps = Omit<CreateCaseSetDialogProps, 'open'> & {
    createMutation: ReturnType<typeof useCreateCaseSetMutation>;
};

function CreateCaseSetForm({
    onClose,
    spaceId,
    availableBusinessIds,
    defaultCatalog,
    defaultBusinessId,
    defaultModuleId,
    onCreated,
    createMutation,
}: CreateCaseSetFormProps) {
    const { t } = useTranslation();
    const [form] = Form.useForm<CreateCaseSetFormValues>();
    // 挂载即本次打开：初始值只取一次，之后由表单自己管理
    const [initialValues] = useState<CreateCaseSetFormValues>(() => ({
        catalog: defaultCatalog,
        businessId: defaultBusinessId || undefined,
        moduleId: defaultModuleId ?? '',
        requirementItems: [],
        name: '',
        ownerIds: [],
    }));
    const catalog = Form.useWatch('catalog', form) ?? initialValues.catalog;
    const businessId = Form.useWatch('businessId', form) ?? '';
    const moduleId = Form.useWatch('moduleId', form) ?? '';
    const ownerIds = Form.useWatch('ownerIds', form) ?? [];
    const [ownerSearch, setOwnerSearch] = useState('');
    const submitting = createMutation.isPending;

    // 业务线级联（与 BUG 管理同源：useBusinessTreeQuery + Selectable 树），按能力位裁剪。
    const { data: businessTreeData, isLoading: isBusinessTreeLoading } = useBusinessTreeQuery(spaceId, { enabled: true });
    const businessCascadeOptions = useMemo(
        () => pruneBusinessCascadeByAvailable(
            getSelectableBusinessTreeCascaderOptions(businessTreeData?.list ?? []),
            availableBusinessIds,
        ),
        [availableBusinessIds, businessTreeData?.list],
    );

    const modulesQuery = useCaseModulesQuery(
        { space_id: spaceId, business_id: businessId || undefined, catalog_type: catalog },
        Boolean(businessId),
    );
    // 模块下拉按「父 / 子」全路径展示（同名模块可区分），并按路径排序保持层级相邻
    const moduleOptions = useMemo(() => {
        const modules = modulesQuery.data ?? [];
        const moduleById = new Map(modules.map((module) => [module.id, module]));
        const pathOf = (module: (typeof modules)[number]): string => {
            const names: string[] = [];
            let current: (typeof modules)[number] | undefined = module;
            // 防御环引用：路径深度上限 20
            for (let depth = 0; current && depth < 20; depth += 1) {
                names.unshift(current.name);
                current = current.parent_id ? moduleById.get(current.parent_id) : undefined;
            }
            return names.join(' / ');
        };
        const options = modules
            .map((module) => ({ value: module.id, label: pathOf(module) }))
            .sort((a, b) => a.label.localeCompare(b.label, 'zh-Hans-CN'));
        return [{ value: '', label: t('caseManagement.create.modulePlaceholder') }, ...options];
    }, [modulesQuery.data, t]);

    useEffect(() => {
        // 业务线 / 分类变化后，原模块可能不属于新树，清掉避免 CASE_MODULE_BUSINESS_MISMATCH
        if (moduleId && !(modulesQuery.data ?? []).some((module) => module.id === moduleId)) {
            form.setFieldValue('moduleId', '');
        }
    }, [form, moduleId, modulesQuery.data]);

    const debouncedOwnerKeyword = useDebounce(ownerSearch.trim(), { wait: 300 });
    const { data: usersData, isFetching: isUsersFetching } = useUsersQuery(
        { status: 'ACTIVE', keyword: debouncedOwnerKeyword || undefined, page: 1, pageSize: USERS_PAGE_SIZE },
        { enabled: true },
    );
    const ownerOptions = useMemo<UserPickerOption[]>(() => {
        const map = new Map<string, UserPickerOption>();
        for (const user of usersData?.list ?? []) {
            map.set(user.id, {
                value: user.id,
                label: user.username?.trim() || user.userKey?.trim() || user.id,
                avatarUrl: user.avatarUrl || undefined,
            });
        }
        for (const id of ownerIds) {
            if (!map.has(id)) map.set(id, { value: id, label: id });
        }
        return Array.from(map.values());
    }, [ownerIds, usersData?.list]);

    // 必填项由 Form 规则校验（错误显示在字段下方并标红，提交时滚动到第一个错误，与需求新建一致）；
    // 这里只处理规则表达不了的业务校验与服务端错误。
    const handleFinish = async (values: CreateCaseSetFormValues) => {
        const selectedBusinessId = values.businessId ?? '';
        // 与需求新建同口径：树加载完成后原选择不可用（停用 / 不可见）→ 字段报错并提示重选。
        if (businessTreeData && !resolveBusinessLineOptionSelection(businessCascadeOptions, selectedBusinessId)) {
            const message = t('caseManagement.create.businessUnavailable');
            form.setFields([{ name: 'businessId', value: undefined, errors: [message] }]);
            showNotification({ type: 'warning', message });
            return;
        }
        try {
            const created = await createMutation.mutateAsync({
                space_id: spaceId,
                business_id: selectedBusinessId,
                catalog_type: values.catalog,
                module_id: values.moduleId || undefined,
                requirement_id: values.requirementItems?.[0]?.id || undefined,
                name: values.name.trim(),
                owner_id: values.ownerIds?.[0] || undefined,
            });
            showNotification({ type: 'success', message: t('caseManagement.create.success') });
            onCreated?.(created);
            onClose();
        } catch (error) {
            const message = getCaseErrorMessage(error);
            const field = SERVER_ERROR_FIELDS[getApiErrorCode(error)];
            if (field) form.setFields([{ name: field, errors: [message] }]);
            showNotification({ type: 'error', message });
        }
    };

    const requirementLabel = t('caseManagement.create.requirementLabel');

    return (
        <div className="flex h-full min-h-0 flex-col overflow-hidden bg-[var(--color-bg-primary,var(--app-surface))]">
            <header className={REQUIREMENT_CREATE_HEADER_CLASS_NAME}>
                <h2 id="case-set-create-title" className={REQUIREMENT_CREATE_TITLE_CLASS_NAME}>{t('caseManagement.create.title')}</h2>
                <button
                    type="button"
                    aria-label={t('caseManagement.common.close')}
                    disabled={submitting}
                    onClick={onClose}
                    className="focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 ml-auto flex h-[28px] w-[28px] shrink-0 cursor-pointer items-center justify-center rounded-full border-0 bg-transparent p-0 text-[var(--color-icon-icon-secondary,#85888e)] transition-colors hover:text-[var(--color-text-text-primary,#070808)]"
                >
                    <IconX size={14} stroke={1.5} aria-hidden />
                </button>
            </header>
            <div className={MANAGEMENT_FORM_BODY_CLASS_NAME}>
                <Form<CreateCaseSetFormValues>
                    form={form}
                    name="caseSetCreate"
                    layout="vertical"
                    requiredMark={false}
                    initialValues={initialValues}
                    aria-labelledby="case-set-create-title"
                    className={`${MANAGEMENT_FORM_CLASS_NAME} gap-6`}
                    onValuesChange={(changed: Partial<CreateCaseSetFormValues>) => {
                        // 切到基线用例后不再要求关联需求，清掉已显示的报错
                        if ('catalog' in changed) form.setFields([{ name: 'requirementItems', errors: [] }]);
                    }}
                    onFinish={(values) => void handleFinish(values)}
                    onFinishFailed={(errorInfo) => scrollToFirstFormError(form, errorInfo)}
                >
                    <FeedbackFormItem
                        name="catalog"
                        label={<RequiredFieldLabel>{t('caseManagement.create.catalogLabel')}</RequiredFieldLabel>}
                        className={FORM_ITEM_CLASS_NAME}
                    >
                        <Select
                            data={CASE_CATALOG_TYPES.map((item) => ({ value: item, label: getCatalogTypeLabel(item) }))}
                            allowDeselect={false}
                            withinPortal
                            zIndex={CREATE_DRAWER_DROPDOWN_Z_INDEX}
                            classNames={MANAGEMENT_FORM_GATE_CONTROL_CLASS_NAMES}
                            className="w-full"
                        />
                    </FeedbackFormItem>
                    <FeedbackFormItem
                        name="businessId"
                        label={<RequiredFieldLabel>{t('caseManagement.create.businessLabel')}</RequiredFieldLabel>}
                        rules={[{ required: true, message: t('caseManagement.create.businessRequired') }]}
                        className={FORM_ITEM_CLASS_NAME}
                    >
                        <BusinessLineCascader
                            options={businessCascadeOptions}
                            // 仅首载置 loading：BusinessLineCascader 把 loading 映射为 disabled，
                            // 用 isFetching 会让后台刷新（窗口聚焦等）间歇性禁用触发器、hover 出现禁止光标。
                            loading={isBusinessTreeLoading}
                            placeholder={t('caseManagement.list.businessPlaceholder')}
                            searchable
                            allowClear={false}
                            withinPortal
                            matchTriggerWidth
                            maxWidth={CREATE_DRAWER_FIELD_MAX_WIDTH}
                            zIndex={CREATE_DRAWER_DROPDOWN_Z_INDEX}
                        />
                    </FeedbackFormItem>
                    <FeedbackFormItem name="moduleId" label={t('caseManagement.create.moduleLabel')} className={FORM_ITEM_CLASS_NAME}>
                        <Select
                            data={moduleOptions}
                            placeholder={t('caseManagement.create.modulePlaceholder')}
                            allowDeselect={false}
                            disabled={!businessId}
                            withinPortal
                            zIndex={CREATE_DRAWER_DROPDOWN_Z_INDEX}
                            classNames={MANAGEMENT_FORM_GATE_CONTROL_CLASS_NAMES}
                            className="w-full"
                        />
                    </FeedbackFormItem>
                    {/* 需求用例集必须关联需求，基线用例集不需要 */}
                    <FeedbackFormItem
                        name="requirementItems"
                        label={catalog === 'REQUIREMENT' ? <RequiredFieldLabel>{requirementLabel}</RequiredFieldLabel> : requirementLabel}
                        rules={catalog === 'REQUIREMENT'
                            ? [{ required: true, type: 'array', min: 1, message: t('caseManagement.create.requirementRequired') }]
                            : []}
                        className={`${FORM_ITEM_CLASS_NAME} [&_.form-field-feedback>*]:!w-full`}
                    >
                        <CaseRequirementPicker />
                    </FeedbackFormItem>
                    <FeedbackFormItem
                        name="name"
                        label={<RequiredFieldLabel>{t('caseManagement.create.nameLabel')}</RequiredFieldLabel>}
                        rules={[{ required: true, whitespace: true, message: t('caseManagement.create.nameRequired') }]}
                        className={FORM_ITEM_CLASS_NAME}
                    >
                        <Input
                            size="md"
                            maxLength={120}
                            placeholder={t('caseManagement.create.namePlaceholder')}
                            classNames={MANAGEMENT_FORM_GATE_CONTROL_CLASS_NAMES}
                            className="w-full"
                        />
                    </FeedbackFormItem>
                    <FeedbackFormItem
                        name="ownerIds"
                        valuePropName="selectedIds"
                        trigger="onSelectedIdsChange"
                        // 负责人单选：多选控件里只保留最后一个
                        getValueFromEvent={(ids: string[]) => ids.slice(-1)}
                        label={t('caseManagement.create.ownerLabel')}
                        className={FORM_ITEM_CLASS_NAME}
                    >
                        <UserSelect
                            options={ownerOptions}
                            onSearch={setOwnerSearch}
                            placeholder={t('caseManagement.create.ownerPlaceholder')}
                            loading={isUsersFetching}
                            withinPortal
                            zIndex={CREATE_DRAWER_DROPDOWN_Z_INDEX}
                        />
                    </FeedbackFormItem>
                </Form>
            </div>
            <footer className={REQUIREMENT_CREATE_FOOTER_CLASS_NAME}>
                <Button type="secondary" size="md" h={40} disabled={submitting} onClick={onClose}>{t('caseManagement.common.cancel')}</Button>
                <Button type="primary" size="md" h={40} loading={submitting} onClick={() => form.submit()}>
                    {t('caseManagement.create.submit')}
                </Button>
            </footer>
        </div>
    );
}
