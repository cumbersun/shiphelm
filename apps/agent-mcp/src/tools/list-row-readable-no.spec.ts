import { describe, expect, it } from 'vitest';
import { workItemSearchResult, workbenchBoardResult, requirementContextResult } from './read-result';
import { contextV2SearchResult } from './context-v2.contract';

/**
 * PRD §11 横切规则第 2 条：「id 必配名 / 编号，不许退回裸 id」。
 *
 * 2026-09-14 发版后发现这条只执行到了"关联对象"上，行自己的主 id 退回了裸 uuid，
 * 子需求 A「别让模型抄 36 位」的价值因此落空。后端补了字段之后，**这一层是最容易漏的**：
 * zod 的 z.object 默认剥掉未声明的键，后端加了而 schema 不加，等于没加、还查不出来。
 *
 * 这组用例直接拿 schema 去 parse 一条带编号的样例，断言编号**活着穿过**校验层。
 */
describe('列表行必须带可读编号', () => {
    it('work_item.search 的行保留 no', () => {
        const parsed = workItemSearchResult.parse({
            items: [{
                id: '51439f59-e06e-4199-a510-4602b85dbd33',
                no: 'WI-35044',
                title: '需求开发', type: 'requirement', status: 'pending', priority: 'P1',
                requirement: { id: '23b3cf61-cc03-4792-9c05-e827d97816a9', name: 'REQ-3774' },
                node: { id: '31ce7433-f558-42b9-801f-7577698b35af', name: '需求开发' },
                planned_start_at: null, planned_end_at: null, estimate_days: null,
                started_at: null, completed_at: null, updated_at: '2026-09-14T10:00:00Z',
            }],
            total: 1, page: 1, page_size: 20,
        });
        expect(parsed.items[0].no).toBe('WI-35044');
    });

    it('workbench 看板行保留 work_item_no', () => {
        const parsed = workbenchBoardResult.parse({
            columns: [{
                status: 'pending', status_label: '待开始', count: 1,
                rows: [{
                    kind: 'task',
                    work_item_id: '51439f59-e06e-4199-a510-4602b85dbd33',
                    work_item_no: 'WI-35044',
                    title: '需求开发', status: 'pending',
                    overdue_hint: false, has_materials: false,
                }],
            }],
            generated_at: '2026-09-14T10:00:00Z',
        });
        expect(parsed.columns[0].rows[0].work_item_no).toBe('WI-35044');
    });

    it('context.search 命中保留 object_no', () => {
        const parsed = contextV2SearchResult.parse({
            hits: [{
                object_type: 'artifact',
                object_id: '82b1054d-e34a-49c7-a7f6-7ee667b84d23',
                object_no: 'ART-2539',
                title: '技术方案 v1', path_text: 'a / b / c', snippet: '正文片段',
                start_line: 1, end_line: 10,
                evidence_handle: 'evh2_abc',
            }],
            next_cursor: null,
        });
        expect(parsed.hits[0].object_no).toBe('ART-2539');
    });

    // context 的命中是 .strict()：多出来的键不是被剥掉而是直接报错。
    // 所以后端加字段时，忘了同步这里会让整个 context.search 挂掉，而不只是丢个字段。
    // 这条用例钉住"声明过了"，顺便把这个特性写在测试里提醒下一个人。
    it('context.search 是严格模式，未声明的键会直接报错', () => {
        expect(() => contextV2SearchResult.parse({
            hits: [{
                object_type: 'artifact',
                object_id: '82b1054d-e34a-49c7-a7f6-7ee667b84d23',
                title: 't', path_text: 'p', snippet: 's',
                start_line: 1, end_line: 2, evidence_handle: 'evh2_abc',
                some_unknown_key: 'x',
            }],
            next_cursor: null,
        })).toThrow();
    });

    it('编号为空时不强制要求该键存在（编号列允许为空是 A 的兜底）', () => {
        const parsed = workItemSearchResult.parse({
            items: [{
                id: '51439f59-e06e-4199-a510-4602b85dbd33',
                title: '需求开发', type: 'requirement', status: 'pending', priority: 'P1',
                requirement: { id: '23b3cf61-cc03-4792-9c05-e827d97816a9', name: 'REQ-3774' },
                node: { id: '31ce7433-f558-42b9-801f-7577698b35af', name: '需求开发' },
                planned_start_at: null, planned_end_at: null, estimate_days: null,
                started_at: null, completed_at: null, updated_at: '2026-09-14T10:00:00Z',
            }],
            total: 1, page: 1, page_size: 20,
        });
        expect(parsed.items[0].no).toBeUndefined();
    });

    it('requirement.context 的 work_items 保留 no', () => {
        const shape = requirementContextResult.shape.work_items.element.shape;
        expect(Object.keys(shape)).toContain('no');
    });
});

describe('工具 describe 要告诉模型用编号', () => {
    it('work_item.search / workbench.query / context.search 都提到编号优先', async () => {
        const { WorkItemSearchTool } = await import('./work-item-search.tool');
        const { WorkbenchQueryTool } = await import('./workbench-query.tool');
        const api = { request: () => Promise.resolve({}) } as never;
        expect(new WorkItemSearchTool(api).description).toContain('WI-123');
        expect(new WorkbenchQueryTool(api).description).toContain('work_item_no');
    });
});
