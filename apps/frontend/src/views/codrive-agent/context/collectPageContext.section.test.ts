import { describe, expect, it } from 'vitest';
import { collectPageContext } from './collectPageContext';

/**
 * 区块级上下文（REQ-2847，QC 2026-09-03 提出）：光有"在看哪个对象"不够，
 * "在看这个对象的哪一部分"能让「帮我回复一下」这类指代有着落。
 *
 * 但只认**URL 上已有的**区块信号，不去监听滚动/焦点：
 * 那属于 DOM 级，噪音大、会挤占 2KB 信封，而且鼠标每动一下上下文就变。
 * 判据是 workItemId 这个既有先例——它天然在 URL 上，所以既可靠又零耦合。
 *
 * 当前可靠信号只有两类：
 *   comment / parentComment  从工作台或通知点进来定位到某条评论 → 用户正在看动态区
 *   workItem / cardId        进入任务执行视图 → section='work_item'（QC 第二条的修复口径）
 */
const LIST = '/project-space/requirements-v2';
const REQ = '75d0e662-1111-4111-8111-111111111111';
const BUG = '1a2b3c4d-2222-4222-8222-222222222222';
const CMT = 'c0ffee00-4444-4444-8444-444444444444';

describe('区块级上下文：只认 URL 上的可靠信号', () => {
    it('带 comment 参数进需求 → 标记正在看动态区，并带上那条评论', () => {
        const r = collectPageContext({
            pathname: LIST,
            search: `?requirementId=${REQ}&comment=${CMT}`,
        });
        expect(r.context.entity?.section).toBe('activity');
        expect(r.context.entity?.section_ref).toBe(CMT);
    });

    it('带 comment 参数进 Bug → 同样标记动态区（对象仍以最上层的 Bug 为准）', () => {
        const r = collectPageContext({
            pathname: LIST,
            search: `?requirementId=${REQ}&bugId=${BUG}&comment=${CMT}`,
        });
        expect(r.context.entity?.type).toBe('bug_detail');
        expect(r.context.entity?.section).toBe('activity');
        expect(r.context.entity?.section_ref).toBe(CMT);
    });

    it('回复深链（parentComment）也算动态区，section_ref 取被回复的那条', () => {
        const r = collectPageContext({
            pathname: LIST,
            search: `?requirementId=${REQ}&comment=${CMT}&parentComment=p-1`,
        });
        expect(r.context.entity?.section).toBe('activity');
        expect(r.context.entity?.section_ref).toBe('p-1');
    });

    it('没有区块信号时不臆造 section（宁可不说，也不猜）', () => {
        const r = collectPageContext({ pathname: LIST, search: `?requirementId=${REQ}` });
        expect(r.context.entity?.section).toBeUndefined();
        expect(r.context.entity?.section_ref).toBeUndefined();
    });

    // 工作台（路径是 `/`）深链用的是 `requirement=`，而 readOpenedRequirementId 只认
    // requirementId / previewRequirementId / previewId。也就是说工作台深链**本来就不会**
    // 被识别成需求上下文——这是既有口径，不在本次范围内扩大。
    // 这条用例把现状钉住：它落在工作台全局上下文，不带 entity，也就没有 section。
    it('工作台深链落全局上下文（既有口径，不臆造 section）', () => {
        const r = collectPageContext({
            pathname: '/',
            search: `?requirement=${REQ}&comment=${CMT}`,
        });
        expect(r.context.page_type).toBe('workbench');
        expect(r.context.entity?.section).toBeUndefined();
    });

    // 全屏需求详情页（路径带 id）同样要能识别区块。
    it('全屏需求详情页带 comment 也识别为动态区', () => {
        const r = collectPageContext({
            pathname: `/project-space/requirements/${REQ}`,
            search: `?comment=${CMT}`,
        });
        expect(r.context.entity?.type).toBe('requirement_detail');
        expect(r.context.entity?.section).toBe('activity');
        expect(r.context.entity?.section_ref).toBe(CMT);
    });
});

describe('区块信号要真的进到发给模型的信封里', () => {
    it('buildContextEnvelope 带出 section / sectionRef', async () => {
        const { buildContextEnvelope } = await import('@/utils/pageContext');
        const envelope = buildContextEnvelope({
            pathname: LIST,
            search: `?requirementId=${REQ}&comment=${CMT}`,
        });
        expect(envelope.entity?.type).toBe('requirement');
        expect(envelope.entity?.section).toBe('activity');
        expect(envelope.entity?.sectionRef).toBe(CMT);
    });

    it('无区块信号时信封里不出现这两个键（信封有 2KB 上限，不写空值）', async () => {
        const { buildContextEnvelope } = await import('@/utils/pageContext');
        const envelope = buildContextEnvelope({ pathname: LIST, search: `?requirementId=${REQ}` });
        expect('section' in (envelope.entity ?? {})).toBe(false);
        expect('sectionRef' in (envelope.entity ?? {})).toBe(false);
    });
});

/**
 * QC 2026-09-03 第二条的回归：从需求详情点进任务详情，助手不能再以为
 * 用户在看整条需求（实测它答"需求：技能成长 H5"）。
 *
 * 修复口径是**保留需求为主体**、用区块信号标出任务——不把任务另立为顶层实体，
 * 那会改掉后续所有基于上下文的工具调用主体，影响面远超这条 QC。
 */
describe('任务抽屉的区块信号', () => {
    const WORK_ITEM = '577371b6-2747-9d80-e5bd-73173cab2b8a';

    it('需求详情里叠开任务抽屉时，标出 section=work_item 并指向该任务', () => {
        const { context } = collectPageContext({
            pathname: LIST,
            search: `?requirementId=${REQ}&workItemId=${WORK_ITEM}&cardId=research_1`,
        });
        expect(context.page_type).toBe('requirement_detail');
        expect(context.entity?.id).toBe(REQ);
        expect((context.entity as { section?: string }).section).toBe('work_item');
        expect((context.entity as { section_ref?: string }).section_ref).toBe(WORK_ITEM);
        // 主体仍是需求：work_item_id 这个既有字段不能因为加了区块信号就丢。
        expect((context.entity as { work_item_id?: string }).work_item_id).toBe(WORK_ITEM);
    });

    it('只有 cardId 的深链退而取 cardId 作为指向', () => {
        const { context } = collectPageContext({
            pathname: LIST,
            search: `?requirementId=${REQ}&cardId=research_1`,
        });
        expect((context.entity as { section?: string }).section).toBe('work_item');
        expect((context.entity as { section_ref?: string }).section_ref).toBe('research_1');
    });

    it('评论深链比任务更具体，同时出现时仍判定在动态区', () => {
        const { context } = collectPageContext({
            pathname: LIST,
            search: `?requirementId=${REQ}&workItemId=${WORK_ITEM}&comment=${CMT}`,
        });
        expect((context.entity as { section?: string }).section).toBe('activity');
        expect((context.entity as { section_ref?: string }).section_ref).toBe(CMT);
    });

    it('没有任务参数时不写 section，信封保持精简', () => {
        const { context } = collectPageContext({ pathname: LIST, search: `?requirementId=${REQ}` });
        expect((context.entity as { section?: string }).section).toBeUndefined();
    });
});
