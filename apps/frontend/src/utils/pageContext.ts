import { collectPageContext, type CollectPageContextInput } from '@/views/codrive-agent/context/collectPageContext';

import { entityRead, type PageRead } from '@/views/codrive-agent/context/pageRead';

export interface ContextEnvelope {
    defaultRead?: PageRead;
    referenceUsage?: string;
    v: 1;
    user?: { id: string; name: string; role?: string };
    page: { route: string; title: string };
    /**
     * T41：workItemId 在抽屉/深链进入任务执行视图时才有，用于消歧"这个工作项"。
     * title/no 由调用方（Overlay）从已加载的详情里补，让模型不必为了认出"这条需求是哪条"
     * 再调一次工具；补不到就只带 id，模型仍可用 codrive.requirement.context 自查。
     */
    /**
     * REQ-2847：section 表示"正在看这个对象的哪一部分"（当前只有 activity），
     * sectionRef 是该区块内的具体目标（评论/回复 id）。
     * 只在 URL 上有可靠信号时才出现——不监听滚动或焦点，理由见 collectPageContext。
     */
    entity?: {
        type: string; id: string; title?: string; no?: string; workItemId?: string; workItemTitle?: string;
        section?: string; sectionRef?: string;
    };
    viewId?: string;
    filters?: Record<string, unknown>;
    selection?: { caseId?: string; reviewId?: string };
    space?: { id: string; name: string };
}

const ENVELOPE_MAX_BYTES = 2048;

/** page_type（collectPageContext 内部用的详细枚举）→ 页面级展示名。 */
const PAGE_TITLE_BY_TYPE: Record<string, string> = {
    requirement_detail: '需求管理',
    requirements_list: '需求管理',
    project_detail: '项目管理',
    project_list: '项目管理',
    bug_detail: 'Bug 管理',
    bug_list: 'Bug 管理',
    workbench: '工作台',
    skill_hub: 'SkillHub',
    knowledge_base_list: '上下文引擎',
    agent_management: 'AI 助手',
};

/** page_type 的 _detail 后缀 → envelope.entity.type（方案 2.3 的简化枚举）。列表页不带 entity。 */
const ENTITY_TYPE_BY_PAGE_TYPE: Record<string, string> = {
    requirement_detail: 'requirement',
    project_detail: 'project',
    bug_detail: 'bug',
    mission_detail: 'mission',
    feedback_detail: 'feedback',
    case_set_detail: 'case_set',
    iteration_detail: 'iteration',
};

export interface BuildContextEnvelopeInput extends CollectPageContextInput {
    detached?: boolean;
    user?: { id: string; name: string; role?: string };
    /** T41：当前绑定实体的展示摘要（编号+标题），由 Overlay 从详情查询缓存里取。 */
    entitySummary?: { no?: string | null; title?: string | null } | null;
}

/**
 * 页面上下文采集：复用 collectPageContext（已有的路由→PageContext 纯函数，
 * 覆盖需求/项目/Bug 详情与列表页），投影成方案 2.3 的简化 envelope 结构。
 *
 * T41 起 entity.title/no 可由调用方通过 entitySummary 传入（Overlay 用
 * useRequirementQuery 从 react-query 缓存取，与详情抽屉共用同一个 queryKey，
 * 命中缓存时零额外请求）。传不进来就只带 id——早期注释里"没有通用低耦合的标题来源"
 * 这个判断依然成立，所以做成可选注入而不是在这里读 DOM/全局 store。
 */
export function buildContextEnvelope(input: BuildContextEnvelopeInput): ContextEnvelope {
    const collected = collectPageContext(input);
    const pageType = collected.context.page_type;
    const entityType = ENTITY_TYPE_BY_PAGE_TYPE[pageType];
    const rawEntity = collected.context.entity;

    const envelope: ContextEnvelope = {
        v: 1,
        page: {
            route: input.pathname,
            title: PAGE_TITLE_BY_TYPE[pageType] ?? collected.label,
        },
    };
    if (input.user) envelope.user = input.user;
    if (entityType && rawEntity?.id) {
        const workItemId = typeof rawEntity.work_item_id === 'string' ? rawEntity.work_item_id : '';
        const title = input.entitySummary?.title?.trim() || '';
        const no = input.entitySummary?.no?.trim() || '';
        const section = typeof rawEntity.section === 'string' ? rawEntity.section : '';
        const sectionRef = typeof rawEntity.section_ref === 'string' ? rawEntity.section_ref : '';
        envelope.entity = {
            type: entityType,
            id: rawEntity.id,
            ...(title ? { title } : {}),
            ...(no ? { no } : {}),
            ...(workItemId ? { workItemId } : {}),
            ...(input.snapshot?.workItem?.id === workItemId && input.snapshot?.workItem?.requirementId === rawEntity.id
                ? { workItemTitle: input.snapshot.workItem.title } : {}),
            ...(section ? { section } : {}),
            ...(sectionRef ? { sectionRef } : {}),
        };
    }
    const spaceId = rawEntity?.space_id || new URLSearchParams(input.search ?? '').get('spaceId') || input.spaceId;
    if (spaceId) envelope.space = { id: spaceId, name: input.spaceName ?? '' };
    const detached = input.detached || collected.defaultDetached;
    if (detached) {
        delete envelope.entity;
        envelope.page = { route: '', title: '' };
        if (input.detached) envelope.referenceUsage = '用户已解除页面关联。本条消息只有指代、没有明确对象或筛选时，请用户指明目标。';
    } else {
        const viewMatch = /^\/project-space\/view-management\/([^/]+)$/.exec(input.pathname);
        const viewId = input.snapshot?.viewId || (viewMatch?.[1] !== 'new' && viewMatch?.[1]) || new URLSearchParams(input.search ?? '').get('viewId');
        if (viewId) envelope.viewId = viewId;
        const filters = input.snapshot?.filters ?? rawEntity?.filters;
        if (!envelope.entity && filters && Object.keys(filters).length) envelope.filters = filters;
        if (envelope.entity?.type === 'case_set' && input.snapshot?.selection) envelope.selection = input.snapshot.selection;
        envelope.defaultRead = envelope.entity?.workItemId && input.snapshot?.workItem === null
            ? { unavailable: '工作项尚未加载或与父需求不符' } : envelope.entity
            ? (envelope.entity.type === 'case_set' && input.snapshot?.read) || entityRead(envelope.entity, envelope.selection)
            : input.snapshot?.read;
    }
    if (envelope.defaultRead) envelope.referenceUsage = '用户仅指代当前对象或筛选时，在本轮实际调用本条消息的 defaultRead，然后根据本轮返回值概述结果；历史消息里的对象状态不能代替本次读取。列表为空时保留当前条件，禁止改用其他范围或对象搜索补数。若标记 unavailable，解释页面限制；若本会话缺少指定工具，说明工具名并提示新开会话加载当前专家配置。仅凭指代不得发起变更或续办历史写入。';
    return truncateEnvelope(envelope);
}

function truncateEnvelope(envelope: ContextEnvelope): ContextEnvelope {
    const size = () => new TextEncoder().encode(JSON.stringify(envelope)).length;
    if (size() <= ENVELOPE_MAX_BYTES) return envelope;
    if (envelope.entity?.title) envelope.entity.title = Array.from(envelope.entity.title).slice(0, 96).join('');
    if (envelope.entity?.workItemTitle) envelope.entity.workItemTitle = Array.from(envelope.entity.workItemTitle).slice(0, 96).join('');
    if (size() > ENVELOPE_MAX_BYTES && envelope.filters) {
        delete envelope.filters;
        if (!envelope.entity) envelope.defaultRead = { unavailable: '页面条件过长，无法完整传递' };
    }
    if (size() > ENVELOPE_MAX_BYTES) delete envelope.user;
    if (size() > ENVELOPE_MAX_BYTES && envelope.space) envelope.space.name = '';
    if (size() > ENVELOPE_MAX_BYTES) envelope.page.route = '';
    if (size() > ENVELOPE_MAX_BYTES) envelope.defaultRead = { unavailable: '页面对象或条件超出消息容量' };
    if (size() > ENVELOPE_MAX_BYTES) delete envelope.selection;
    if (size() > ENVELOPE_MAX_BYTES) delete envelope.entity;
    if (size() > ENVELOPE_MAX_BYTES) delete envelope.viewId;
    if (size() > ENVELOPE_MAX_BYTES) delete envelope.space;
    return envelope;
}

const CONTEXT_BLOCK_RE = /^<page_context>[\s\S]*?<\/page_context>\n?/;

/** 用户消息内定界文本块；limen 零改动，模型直接读文本。 */
export function formatContextBlock(envelope: ContextEnvelope): string {
    return `<page_context>${JSON.stringify(envelope).replace(/</g, '\\u003c')}</page_context>`;
}

/** 消息真实 content 里带了 context 块时，气泡展示要去掉——用户只应该看到自己打的字。 */
export function stripContextBlock(text: string): string {
    return text.replace(CONTEXT_BLOCK_RE, '');
}
