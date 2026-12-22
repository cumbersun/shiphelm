import { describe, expect, it, vi } from 'vitest';
import { CaseSetSaveTool } from './case-set-save.tool';
import { CaseSetGetTool } from './case-set-get.tool';
import { caseManagementOutputs, createCaseManagementTools } from './case-management.tools';

function fixture(value: unknown, blocked?: unknown) {
    const api = { request: vi.fn().mockResolvedValue(value) };
    const confirmation = { inspect: vi.fn().mockReturnValue(blocked) };
    const tools = [...createCaseManagementTools(api as never, confirmation as never),
        new CaseSetGetTool(api as never), new CaseSetSaveTool(confirmation as never, api as never)];
    return {
        api, confirmation, call: (name: string, args: Record<string, unknown>) =>
            tools.find(tool => tool.name === 'codrive.' + name)!.handle(args)
    };
}

describe('case management adapters', () => {
    it('forwards scoped filters and preserves empty results', async () => {
        const f = fixture({ items: [], total: 0 });
        expect((await f.call('case_set.list', { space_id: 'space', keyword: 'A&B', page: 2 })).isError).toBeUndefined();
        expect(f.api.request).toHaveBeenCalledWith('GET', '/api/agent/case-sets?space_id=space&keyword=A%26B&page=2');
    });

    it('displays confirmation before an import reaches the backend', async () => {
        const f = fixture(null, { ok: false, status: 'failed', result: null, error: { code: 'CONFIRMATION_REQUIRED', message: 'confirm' } });
        await f.call('case_markdown.import', { space_id: 'space', business_id: 'business', md: '# 正文', request_id: 'r1' });
        expect(f.confirmation.inspect).toHaveBeenCalledOnce();
        expect(f.api.request).not.toHaveBeenCalled();
    });

    it('binds review mark to the path and sends a retryable request with native fields', async () => {
        const f = fixture({ review_id: 'rev1', case_id: 'case1', mark: 'PASS' });
        const result = await f.call('case_review.act', { operation: { action: 'mark', review_id: 'rev1', case_id: 'case1', mark: 'PASS' }, request_id: 'r1' });
        expect(result.isError).toBeUndefined();
        expect(f.api.request).toHaveBeenCalledWith('POST', '/api/agent/case-reviews/rev1/marks',
            { request_id: 'r1', fields: { case_id: 'case1', mark: 'PASS' } });
    });

    it('reports malformed backend content and rejects invalid path segments', async () => {
        const f = fixture({ content: 'missing version' });
        expect((await f.call('case_set.get', { format: 'markdown', set_id: 's1' })).isError).toBe(true);
        expect((await f.call('case_set.get', { format: 'markdown', set_id: '..' })).isError).toBe(true);
        expect(f.api.request).toHaveBeenCalledTimes(1);
    });

    it('declares the recognised format and the regular-set outcome in the import result', () => {
        const output = caseManagementOutputs['codrive.case_markdown.import'];
        // 格式是返回约定的一部分：调用方靠它看出内容被存成了纯文档（plain）还是识别成了用例
        expect(output.safeParse({ id: 'set1', doc_key: 'pay', doc_version: 1, case_count: 0, case_sha256: 'abc' }).success).toBe(false);
        expect(output.parse({ id: 'set1', doc_key: 'pay', doc_version: 1, case_count: 0, case_sha256: 'abc', case_format: 'plain' }))
            .toMatchObject({ case_format: 'plain' });
        // ai-test-kit 新版 / Multica：导成普通用例集，本次调用里导完
        expect(output.parse({ id: 'set1', doc_key: '', doc_version: 0, case_count: 88, case_sha256: 'abc', case_format: 'atk',
            structured: true, import_id: 'imp1', import_status: 'DONE', pending_fix: 1 }))
            .toMatchObject({ case_format: 'atk', structured: true, import_id: 'imp1', import_status: 'DONE', pending_fix: 1 });
    });

    it('returns a regular-set import to the caller without needing a doc_key', async () => {
        const value = { id: 'set1', doc_key: '', doc_version: 0, case_count: 88, case_sha256: 'abc', case_format: 'atk',
            structured: true, import_id: 'imp1', import_status: 'DONE', pending_fix: 1 };
        const f = fixture(value);
        const result = await f.call('case_markdown.import', { space_id: 's', business_id: 'b', requirement_id: 'req1', request_id: 'r', md: '### TC-001 标题' });
        expect(result.isError).toBeUndefined();
        expect(result.structuredContent).toMatchObject({ ok: true, result: value });
        expect(f.api.request).toHaveBeenCalledWith('POST', '/api/agent/case-docs', { request_id: 'r',
            fields: { space_id: 's', business_id: 'b', requirement_id: 'req1', md: '### TC-001 标题' } });
    });

    it('imports exact Markdown, mapping name and preserving the document version guard', async () => {
        const f = fixture({ id: 'set1', doc_key: 'pay', doc_version: 2, case_count: 1, case_sha256: 'abc', case_format: 'case_design' });
        const md = '# 支付\n\n行末空格  \n';
        const result = await f.call('case_markdown.import', { space_id: 's', business_id: 'b', requirement_name: '支付',
            request_id: 'r', md, doc_key: 'pay', base_version: 1 });
        expect(result.isError).toBeUndefined();
        expect(f.api.request).toHaveBeenCalledWith('POST', '/api/agent/case-docs', { request_id: 'r',
            fields: { space_id: 's', business_id: 'b', requirement_name: '支付', md, doc_key: 'pay', base_version: 1 } });
    });

    it.each([
        ['case_set.save', { request_id: 'r', space_id: 's', business_id: 'b', markdown: { md: 'text' }, cases: [] }],
        ['case_set.save', { request_id: 'r', space_id: 's', business_id: 'b', markdown: { md: 'text' }, dry_run: true }],
        ['case_set.get', { set_id: 's', format: 'markdown', view: 'working' }],
        ['case_review.query', { set_id: 's', review_id: 'r' }],
        ['case_review.query', { review_id: 'r', case_id: 'c' }],
        ['case_set.act', { request_id: 'r', operation: { action: 'archive', set_id: 's', include_draft: true } }],
        ['case_review.act', { request_id: 'r', operation: { action: 'done', review_id: 'v', summary: '关闭' } }],
    ] as const)('rejects mixed branches before confirmation or forwarding: %s', async (name, args) => {
        const f = fixture(null);
        expect((await f.call(name, args)).isError).toBe(true);
        expect(f.confirmation.inspect).not.toHaveBeenCalled();
        expect(f.api.request).not.toHaveBeenCalled();
    });

    it.each([
        [{ set_id: 's' }, '/api/agent/case-sets/s/reviews'],
        [{ review_id: 'v' }, '/api/agent/case-reviews/v'],
        [{ review_id: 'v', view: 'comments', case_id: 'c' }, '/api/agent/case-reviews/v/comments?case_id=c'],
    ] as const)('selects the requested review read', async (args, path) => {
        const f = fixture({ reviews: [], comments: [], head: { id: 'v', set_id: 's', owner_id: 'u', status: 'OPEN', pass_rule: 'OWNER_DECIDE' }, participants: [], scope_items: [] });
        expect((await f.call('case_review.query', args)).isError).toBeUndefined();
        expect(f.api.request).toHaveBeenCalledWith('GET', path);
    });
});

it('binds set movement to the source, target module and native version',async()=>{
 const f=fixture({});
 await f.call('case_set.act',{request_id:'move-1',operation:{action:'move',set_id:'set1',target_module_id:'mod2',base_version:4}});
 expect(f.api.request).toHaveBeenCalledWith('POST','/api/agent/case-sets/set1/move',{request_id:'move-1',fields:{target_module_id:'mod2',base_version:4}});
});

it('requires a current version to move a case set to the recycle bin', async () => {
    const f = fixture({ id: 'set1', deleted: true });
    const args = { request_id: 'case-delete', operation: { action: 'delete', set_id: 'set1' } };
    expect((await f.call('case_set.act', args)).isError).toBe(true);
    expect(f.api.request).not.toHaveBeenCalled();
    const result = await f.call('case_set.act', { ...args, operation: { ...args.operation, base_version: 4 } });
    expect(result.isError).toBeUndefined();
    expect(f.api.request).toHaveBeenCalledWith('POST', '/api/agent/case-sets/set1/delete', {
        request_id: 'case-delete', fields: { base_version: 4 },
    });
});
