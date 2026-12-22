import type {
    RequirementInfoReviewDetail,
    RequirementInfoReviewFields,
    RequirementInfoReviewValues,
} from '@/api/requirementReviewApi';
import type { BusinessLineCascaderOption } from '@/api/parentBusinessApi';

export const REQUIREMENT_REVIEW_PRIORITIES = ['P0', 'P1', 'P2', 'P3'] as const;
export const REQUIREMENT_REVIEW_COMPLEXITIES = ['L1', 'L2', 'L3', 'L4'] as const;
export const REQUIREMENT_REVIEW_COMPLEXITY_LABELS: Record<typeof REQUIREMENT_REVIEW_COMPLEXITIES[number], string> = {
    L1: 'L1 配置/文案/参数级',
    L2: 'L2 功能/规则级',
    L3: 'L3 跨端/跨系统级',
    L4: 'L4 建站/专项级',
};
export const REQUIREMENT_REVIEW_CLIENT_TYPES = ['web', 'APP', 'H5', 'BE'] as const;
export const REQUIREMENT_REVIEW_CLIENT_TYPE_LABELS: Record<typeof REQUIREMENT_REVIEW_CLIENT_TYPES[number], string> = {
    web: 'Web',
    APP: 'APP',
    H5: 'H5',
    BE: '服务端',
};
export const REQUIREMENT_REVIEW_SITES = ['MAIN', 'AU', 'TR', 'UK', 'BS', 'BR', 'AE', 'JP', 'EU', 'MG', 'VN', 'REGIONAL_GLOBAL', 'NONE'] as const;
export const REQUIREMENT_REVIEW_SITE_LABELS: Record<typeof REQUIREMENT_REVIEW_SITES[number], string> = {
    MAIN: '主站',
    AU: 'AU',
    TR: 'TR',
    UK: 'UK',
    BS: 'BS',
    BR: 'BR',
    AE: 'AE',
    JP: 'JP',
    EU: 'EU',
    MG: 'MG',
    VN: 'VN',
    REGIONAL_GLOBAL: '分站全局',
    NONE: '不涉及',
};
export const REQUIREMENT_REVIEW_SITES_TOOLTIP = '请勾选该需求需要覆盖的站点。若不涉及 AU / TR / UK / BS / BR 等混合站点，开发需按站点做好功能隔离。';

export function formatRequirementInfoReviewSites(values: string[] | undefined): string {
    return (values ?? []).map((value) => (
        REQUIREMENT_REVIEW_SITE_LABELS[value as typeof REQUIREMENT_REVIEW_SITES[number]] ?? value
    )).join('、');
}

export function toggleRequirementInfoReviewSiteSelection(values: string[], site: string): string[] {
    if (values.includes(site)) return values.filter((value) => value !== site);
    if (site === 'NONE') return ['NONE'];
    return [...values.filter((value) => value !== 'NONE'), site];
}
export const REQUIREMENT_REVIEW_TYPES = [
    '链上/WEB3/钱包/合约交互',
    '交易产品/订单/策略',
    '页面/UI/内容/SEO/多语言',
    '平台配置/研发基建/统一化',
    '资产/资金/账户/支付/法币',
    '增长/营销/触达/运营/活动',
    '注册/登录/KYC/安全',
    '行情/数据/币种上下架',
    '合规/风控/用户治理/清退',
    'AI/网关/成本中心/内部工具',
    '其它',
] as const;

export type RequirementInfoReviewFieldErrors = Partial<Record<keyof RequirementInfoReviewValues, string>>;

export type RequirementInfoReviewSelectOption = {
    value: string;
    label: string;
    avatarUrl?: string;
};

export function mergeRequirementInfoReviewSelectOptions(
    ...groups: RequirementInfoReviewSelectOption[][]
): RequirementInfoReviewSelectOption[] {
    const byValue = new Map<string, RequirementInfoReviewSelectOption>();
    for (const options of groups) {
        for (const option of options) {
            const value = option.value.trim();
            if (!value) continue;
            const previous = byValue.get(value);
            const nextLabel = option.label.trim() || value;
            byValue.set(value, {
                ...previous,
                ...option,
                value,
                label: nextLabel === value && previous?.label && previous.label !== value
                    ? previous.label
                    : nextLabel,
                avatarUrl: option.avatarUrl || previous?.avatarUrl,
            });
        }
    }
    return [...byValue.values()];
}

export function ensureRequirementInfoReviewSelectedOptions(
    options: RequirementInfoReviewSelectOption[],
    selectedValues: string[],
): RequirementInfoReviewSelectOption[] {
    const merged = mergeRequirementInfoReviewSelectOptions(options);
    const knownValues = new Set(merged.map((option) => option.value));
    for (const rawValue of selectedValues) {
        const value = rawValue.trim();
        if (!value || knownValues.has(value)) continue;
        merged.push({ value, label: value });
        knownValues.add(value);
    }
    return merged;
}

export function formatRequirementInfoReviewComplexity(value: unknown): string {
    const complexity = String(value ?? '').trim();
    return REQUIREMENT_REVIEW_COMPLEXITY_LABELS[
        complexity as typeof REQUIREMENT_REVIEW_COMPLEXITIES[number]
    ] ?? complexity;
}

export function formatRequirementInfoReviewClientType(value: unknown): string {
    const clientType = String(value ?? '').trim();
    return REQUIREMENT_REVIEW_CLIENT_TYPE_LABELS[
        clientType as typeof REQUIREMENT_REVIEW_CLIENT_TYPES[number]
    ] ?? clientType;
}

export function formatRequirementInfoReviewClientTypes(values: unknown): string {
    if (!Array.isArray(values)) return formatRequirementInfoReviewClientType(values) || '未填写';
    const labels = values
        .map(formatRequirementInfoReviewClientType)
        .filter(Boolean);
    return labels.length > 0 ? labels.join('、') : '未填写';
}

export function formatRequirementInfoReviewOriginalValue(value: unknown): string {
    if (Array.isArray(value)) {
        const items = value
            .map((item) => String(item ?? '').trim())
            .filter(Boolean);
        return items.length > 0 ? items.join('、') : '未填写';
    }
    const text = String(value ?? '').trim();
    return text || '未填写';
}

/** Convert sanitized requirement-description HTML into accessible tooltip text. */
export function formatRequirementInfoReviewRichTextOriginalValue(html: string): string {
    const source = html.trim();
    if (!source) return '未填写';

    if (typeof DOMParser === 'undefined') {
        const text = source
            .replace(/<img\b[^>]*>/gi, '[图片]')
            .replace(/<input\b[^>]*type=["']?checkbox["']?[^>]*>/gi, '[复选框]')
            .replace(/<br\s*\/?>/gi, '\n')
            .replace(/<\/\s*(?:p|div|h[1-6]|li|blockquote|pre|tr)\s*>/gi, '\n')
            .replace(/<\/\s*(?:td|th)\s*>/gi, '\t')
            .replace(/<[^>]*>/g, '')
            .replace(/&nbsp;|&#160;/gi, ' ')
            .replace(/[ \t]+/g, ' ')
            .replace(/\n{3,}/g, '\n\n')
            .trim();
        return text || '未填写';
    }

    const documentNode = new DOMParser().parseFromString(source, 'text/html');
    documentNode.body.querySelectorAll('img').forEach((image) => {
        const alt = image.getAttribute('alt')?.trim();
        image.replaceWith(documentNode.createTextNode(alt ? `[图片：${alt}]` : '[图片]'));
    });
    documentNode.body.querySelectorAll('input[type="checkbox"]').forEach((checkbox) => {
        checkbox.replaceWith(documentNode.createTextNode(
            checkbox.hasAttribute('checked') ? '[已勾选]' : '[未勾选]',
        ));
    });
    documentNode.body.querySelectorAll('br').forEach((lineBreak) => {
        lineBreak.replaceWith(documentNode.createTextNode('\n'));
    });
    documentNode.body
        .querySelectorAll('p,div,h1,h2,h3,h4,h5,h6,li,blockquote,pre,tr')
        .forEach((block) => block.append(documentNode.createTextNode('\n')));
    documentNode.body.querySelectorAll('td,th').forEach((cell) => {
        cell.append(documentNode.createTextNode('\t'));
    });

    const text = (documentNode.body.textContent ?? '')
        .replace(/\u00a0/g, ' ')
        .replace(/[ \t]+\n/g, '\n')
        .replace(/\n[ \t]+/g, '\n')
        .replace(/\n{3,}/g, '\n\n')
        .trim();
    return text || '未填写';
}

export function createEmptyRequirementInfoReviewValues(): RequirementInfoReviewValues {
    return {
        title: '',
        description: '',
        priority: '',
        complexity: '',
        requirementType: '',
        clientTypes: [],
        sites: [],
        projectId: '',
        iterationId: '',
        initiatingBusinessId: '',
        leadBusinessId: '',
        collaborationBusinessIds: [],
        actualProposer: '',
        followerUserIds: [],
        relatedVersionsText: '',
        feedbackTicketsText: '',
        internalRelatedRequirementsText: '',
        externalRelatedRequirementsText: '',
        testCaseSetsText: '',
        testPlansText: '',
    };
}

function hasRichTextContent(value: string): boolean {
    const raw = value.trim();
    if (!raw) return false;
    if (/<img\b/i.test(raw)) return true;
    return raw
        .replace(/<[^>]*>/g, '')
        .replace(/&nbsp;|&#160;/gi, ' ')
        .trim().length > 0;
}

function suggestionString(value: string | undefined, fallback: string): string {
    return typeof value === 'string' && value.trim() ? value : fallback;
}

export function resolveRequirementInfoReviewValues(
    detail: RequirementInfoReviewDetail | undefined,
    fallback: Pick<RequirementInfoReviewValues, 'actualProposer' | 'followerUserIds'> & Partial<Pick<RequirementInfoReviewValues, 'sites' | 'collaborationBusinessIds'>> = {
        actualProposer: '',
        followerUserIds: [],
    },
): RequirementInfoReviewValues {
    if (detail?.reviewStatus === 'completed' && detail.confirmation?.confirmedValues) {
        const confirmed = detail.confirmation.confirmedValues;
        return {
            ...createEmptyRequirementInfoReviewValues(),
            ...confirmed,
            requirementType: detail.latestInfoFields?.requirementType ?? confirmed.requirementType,
            complexity: detail.latestInfoFields?.complexity ?? confirmed.complexity,
            clientTypes: [...(detail.latestInfoFields?.clientTypes ?? confirmed.clientTypes ?? [])],
            sites: [...(detail.latestSites ?? confirmed.sites ?? fallback.sites ?? [])],
            actualProposer: confirmed.actualProposer?.trim() || fallback.actualProposer.trim(),
            followerUserIds: Array.isArray(confirmed.followerUserIds)
                ? [...confirmed.followerUserIds]
                : [...fallback.followerUserIds],
        };
    }

    const snapshot = detail?.sourceSnapshot?.editableFields;
    if (!snapshot) return {
        ...createEmptyRequirementInfoReviewValues(),
        requirementType: detail?.latestInfoFields?.requirementType ?? '',
        complexity: detail?.latestInfoFields?.complexity ?? '',
        clientTypes: [...(detail?.latestInfoFields?.clientTypes ?? [])],
        sites: [...(detail?.latestSites ?? fallback.sites ?? [])],
    };
    const suggestion = detail.currentRound?.manualReview ? undefined : detail.aiSuggestion?.values;
    const collaborationBusinessIds = [...(snapshot.collaborationBusinessIds ?? [])];
    // 旧快照曾过滤发起方。只在未完成表单初始化时补回当前仍显式保存的关系，
    // 不改历史快照，不推断协作身份；用户后续清空由草稿和提交值决定。
    const initiatingBusinessId = snapshot.initiatingBusinessId?.trim();
    if (detail.reviewStatus !== 'completed' && detail.taskStatus !== 'completed'
        && initiatingBusinessId && initiatingBusinessId !== snapshot.leadBusinessId?.trim()
        && fallback.collaborationBusinessIds?.includes(initiatingBusinessId)
        && !collaborationBusinessIds.includes(initiatingBusinessId)) {
        collaborationBusinessIds.push(initiatingBusinessId);
    }
    return {
        ...createEmptyRequirementInfoReviewValues(),
        ...snapshot,
        title: detail.latestContent?.title ?? suggestionString(suggestion?.title, snapshot.title),
        description: detail.latestContent?.description ?? suggestionString(suggestion?.description, snapshot.description),
        priority: suggestionString(suggestion?.priority, snapshot.priority),
        complexity: detail.latestInfoFields?.complexity ?? suggestionString(suggestion?.complexity, snapshot.complexity),
        requirementType: detail.latestInfoFields?.requirementType ?? suggestionString(suggestion?.requirementType, snapshot.requirementType),
        clientTypes: [...(detail.latestInfoFields?.clientTypes ?? (suggestion?.clientTypes?.length
            ? suggestion.clientTypes
            : snapshot.clientTypes ?? []))],
        sites: [...(detail.latestSites ?? snapshot.sites ?? fallback.sites ?? [])],
        collaborationBusinessIds,
        actualProposer: snapshot.actualProposer?.trim() || fallback.actualProposer.trim(),
        followerUserIds: snapshot.followerUserIds?.length
            ? [...snapshot.followerUserIds]
            : [...fallback.followerUserIds],
    };
}

export function filterRequirementInfoReviewCollaborationBusinessIds(
    collaborationBusinessIds: string[],
    leadBusinessId: string,
): string[] {
    const excludedBusinessIds = new Set([
        leadBusinessId.trim(),
    ].filter(Boolean));
    return [...new Set(collaborationBusinessIds.map((item) => item.trim()).filter(Boolean))]
        .filter((id) => !excludedBusinessIds.has(id));
}

function selectableBusinessIds(options: BusinessLineCascaderOption[]): Set<string> {
    const ids = new Set<string>();
    const visit = (items: BusinessLineCascaderOption[]) => {
        for (const item of items) {
            const id = item.value.trim();
            if (id && !item.nonSelectable && !item.disabled) ids.add(id);
            visit(item.children ?? []);
        }
    };
    visit(options);
    return ids;
}

export function reconcileRequirementInfoReviewBusinessValues(
    values: RequirementInfoReviewValues,
    options: BusinessLineCascaderOption[],
): {
    values: RequirementInfoReviewValues;
    removedInvalidBusiness: boolean;
    removedInvalidVisibleBusiness: boolean;
} {
    const validIds = selectableBusinessIds(options);
    const initiatingBusinessId = values.initiatingBusinessId.trim();
    const leadBusinessId = values.leadBusinessId.trim();
    const collaborationBusinessIds = [...new Set(
        values.collaborationBusinessIds.map((item) => item.trim()).filter(Boolean),
    )];
    const invalidBusinessIds = [
        initiatingBusinessId,
        leadBusinessId,
        ...collaborationBusinessIds,
    ].filter((id) => id && !validIds.has(id));
    const invalidVisibleBusinessIds = [
        leadBusinessId,
        ...collaborationBusinessIds,
    ].filter((id) => id && !validIds.has(id));
    const nextInitiatingBusinessId = validIds.has(initiatingBusinessId) ? initiatingBusinessId : '';
    const nextLeadBusinessId = validIds.has(leadBusinessId) ? leadBusinessId : '';
    const nextCollaborationBusinessIds = filterRequirementInfoReviewCollaborationBusinessIds(
        collaborationBusinessIds.filter((id) => validIds.has(id)),
        nextLeadBusinessId,
    );

    return {
        values: {
            ...values,
            initiatingBusinessId: nextInitiatingBusinessId,
            leadBusinessId: nextLeadBusinessId,
            collaborationBusinessIds: nextCollaborationBusinessIds,
        },
        removedInvalidBusiness: invalidBusinessIds.length > 0,
        removedInvalidVisibleBusiness: invalidVisibleBusinessIds.length > 0,
    };
}

export function updateRequirementInfoReviewBusinessIdentity(
    values: RequirementInfoReviewValues,
    key: 'initiatingBusinessId' | 'leadBusinessId',
    value: string,
): RequirementInfoReviewValues {
    const nextValues = { ...values, [key]: value };
    return {
        ...nextValues,
        collaborationBusinessIds: filterRequirementInfoReviewCollaborationBusinessIds(
            nextValues.collaborationBusinessIds,
            nextValues.leadBusinessId,
        ),
    };
}

export function filterRequirementInfoReviewCollaborationOptions(
    options: BusinessLineCascaderOption[],
    leadBusinessId: string,
): BusinessLineCascaderOption[] {
    const excludedBusinessIds = new Set([
        leadBusinessId.trim(),
    ].filter(Boolean));
    return options.flatMap((option) => {
        const excluded = excludedBusinessIds.has(option.value);
        if (option.children?.length) {
            const children = filterRequirementInfoReviewCollaborationOptions(
                option.children,
                leadBusinessId,
            );
            if (children.length === 0) return [];
            return [{
                ...option,
                ...(excluded ? { nonSelectable: true } : {}),
                children,
            }];
        }
        return excluded ? [] : [{ ...option }];
    });
}

export function normalizeRequirementInfoReviewValues(
    values: RequirementInfoReviewValues,
): RequirementInfoReviewValues {
    const unique = (items: string[]) => [...new Set(items.map((item) => item.trim()).filter(Boolean))];
    return {
        ...values,
        title: values.title.trim(),
        description: values.description.trim(),
        priority: values.priority.trim(),
        complexity: values.complexity.trim(),
        requirementType: values.requirementType.trim(),
        clientTypes: unique(values.clientTypes),
        sites: unique(values.sites ?? []),
        projectId: values.projectId.trim(),
        iterationId: values.iterationId.trim(),
        initiatingBusinessId: values.initiatingBusinessId.trim(),
        leadBusinessId: values.leadBusinessId.trim(),
        collaborationBusinessIds: filterRequirementInfoReviewCollaborationBusinessIds(
            values.collaborationBusinessIds,
            values.leadBusinessId,
        ),
        actualProposer: values.actualProposer.trim(),
        followerUserIds: unique(values.followerUserIds),
        relatedVersionsText: values.relatedVersionsText.trim(),
        feedbackTicketsText: values.feedbackTicketsText.trim(),
        internalRelatedRequirementsText: values.internalRelatedRequirementsText.trim(),
        externalRelatedRequirementsText: values.externalRelatedRequirementsText.trim(),
        testCaseSetsText: values.testCaseSetsText.trim(),
        testPlansText: values.testPlansText.trim(),
    };
}

export function validateRequirementInfoReviewValues(
    values: RequirementInfoReviewValues,
): RequirementInfoReviewFieldErrors {
    const errors: RequirementInfoReviewFieldErrors = {};
    if (!values.title.trim()) errors.title = '请输入需求名称';
    if (!hasRichTextContent(values.description)) errors.description = '请输入需求描述';
    if (!REQUIREMENT_REVIEW_PRIORITIES.includes(values.priority as typeof REQUIREMENT_REVIEW_PRIORITIES[number])) {
        errors.priority = '请选择优先级';
    }
    if (!REQUIREMENT_REVIEW_COMPLEXITIES.includes(values.complexity as typeof REQUIREMENT_REVIEW_COMPLEXITIES[number])) {
        errors.complexity = '请选择复杂度';
    }
    if (!REQUIREMENT_REVIEW_TYPES.includes(values.requirementType as typeof REQUIREMENT_REVIEW_TYPES[number])) {
        errors.requirementType = '请选择需求类型';
    }
    if (values.clientTypes.length === 0) errors.clientTypes = '请选择所属端';
    if (values.sites.length === 0) errors.sites = '请选择所属站点';
    else if (values.sites.some((site) => !REQUIREMENT_REVIEW_SITES.includes(site as typeof REQUIREMENT_REVIEW_SITES[number]))) {
        errors.sites = '请选择有效的所属站点';
    } else if (values.sites.includes('NONE') && values.sites.length > 1) {
        errors.sites = '不涉及不能与具体站点同时选择';
    }
    if (!values.projectId.trim()) errors.projectId = '请选择所属项目';
    if (!values.leadBusinessId.trim()) errors.leadBusinessId = '请选择主导业务线';
    return errors;
}

export function isRequirementInfoReviewProcessing(detail: RequirementInfoReviewDetail | undefined): boolean {
    if (!detail) return false;
    return ['pending', 'queued', 'running'].includes(detail.aiStatus)
        || ['running', 'confirming'].includes(detail.reviewStatus);
}

// Preserve both a locally edited field and the server value it was based on.
export function reconcileManualReviewContent(
    current: Pick<RequirementInfoReviewValues, 'title' | 'description'>,
    expected: Pick<RequirementInfoReviewValues, 'title' | 'description'> | undefined,
    latest: Pick<RequirementInfoReviewValues, 'title' | 'description'>,
    edited: { title: boolean; description: boolean },
) {
    return {
        content: {
            title: edited.title ? current.title : latest.title,
            description: edited.description ? current.description : latest.description,
        },
        expected: {
            title: edited.title && expected ? expected.title : latest.title,
            description: edited.description && expected ? expected.description : latest.description,
        },
    };
}

export const REQUIREMENT_INFO_FIELD_KEYS = ['requirementType', 'complexity', 'clientTypes'] as const;
export type RequirementInfoFieldKey = typeof REQUIREMENT_INFO_FIELD_KEYS[number];

/** Compare raw persistence baselines: NULL differs from explicit empty values. */
export function requirementInfoFieldEqual(
    left: RequirementInfoReviewFields[RequirementInfoFieldKey],
    right: RequirementInfoReviewFields[RequirementInfoFieldKey],
): boolean {
    if (left === null || right === null) return left === right;
    if (Array.isArray(left) || Array.isArray(right)) {
        return Array.isArray(left) && Array.isArray(right)
            && new Set(left).size === new Set(right).size && left.every((value) => right.includes(value));
    }
    return left === right;
}
