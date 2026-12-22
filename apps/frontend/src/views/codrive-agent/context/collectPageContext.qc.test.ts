import { describe, expect, it } from 'vitest';
import { collectPageContext } from './collectPageContext';

// QC 2026-09-03 反馈：在需求列表页把需求抽屉打开后，再从需求详情里点进 Bug / 任务，
// Abee 的上下文条仍显示「REQ-xxxx · 需求」。截图里的后果很实：
// 用户正看着 BUG-1624，Abee 却把评论发到了另一条 BUG-2672 上。
//
// 抽屉不换路由、只往 query 里加参数，所以 requirementId 会和 bugId / workItemId 并存。
// 现有实现在需求列表分支里一看到 requirementId 就直接返回需求上下文，
// 后面的 bug 分支根本走不到——"从需求进去的子页面"整类场景都会落回需求。
const LIST = '/project-space/requirements-v2';
const REQ = '75d0e662-1111-4111-8111-111111111111';
const BUG = '1a2b3c4d-2222-4222-8222-222222222222';
const WI = '3c4d5e6f-3333-4333-8333-333333333333';

describe('QC：从需求详情进入子页面时的上下文归属', () => {
    it('需求抽屉里再打开 Bug → 上下文应是 bug，而不是需求', () => {
        const r = collectPageContext({
            pathname: LIST,
            search: `?requirementId=${REQ}&bugId=${BUG}`,
        });
        expect(r.context.entity?.type).toBe('bug_detail');
        expect(r.context.page_context_id).toBe(BUG);
    });

    it('需求抽屉里再打开任务 → 上下文应指向该工作项', () => {
        const r = collectPageContext({
            pathname: LIST,
            search: `?requirementId=${REQ}&workItemId=${WI}`,
        });
        // 任务仍挂在需求下，所以实体仍是需求，但必须带上 work_item_id 消歧，
        // 否则模型不知道用户正盯着哪个任务。
        expect(r.context.entity?.work_item_id).toBe(WI);
    });

    it('只开需求抽屉时，仍是需求上下文（不能改坏原有行为）', () => {
        const r = collectPageContext({ pathname: LIST, search: `?requirementId=${REQ}` });
        expect(r.context.entity?.type).toBe('requirement_detail');
        expect(r.context.page_context_id).toBe(REQ);
    });

    it('关掉子页面回到需求 → 自动落回需求上下文', () => {
        const r = collectPageContext({ pathname: LIST, search: `?requirementId=${REQ}` });
        expect(r.context.entity?.type).toBe('requirement_detail');
    });
});
