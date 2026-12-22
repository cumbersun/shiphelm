import { describe, expect, it } from 'vitest';
import { z, ZodError } from 'zod';
import { AgentApiError } from '../backend/agent-api-error';
import { fromAgentApiError, fromValidationError } from './result';

describe('fromAgentApiError', () => {
    it('preserves classified business error diagnostics', () => {
        expect(fromAgentApiError(new AgentApiError(
            'VALIDATION_FAILED',
            'assignee is not assignable',
            400,
            [{ code: 'backend_validation', path: ['assignee_user_id'] }],
        )).error).toEqual({
            code: 'VALIDATION_FAILED',
            message: 'assignee is not assignable',
            details: [{ code: 'backend_validation', path: ['assignee_user_id'] }],
        });
    });

    it('preserves unexpected backend 5xx diagnostics for troubleshooting', () => {
        expect(fromAgentApiError(new AgentApiError(
            'PLATFORM_5XX',
            'pq: password=secret relation missing',
            500,
            { stack: 'secret stack' },
        )).error).toEqual({
            code: 'PLATFORM_5XX',
            message: 'pq: password=secret relation missing',
            details: { stack: 'secret stack' },
        });
    });
});

describe('fromValidationError allowed_keys hint', () => {
    // BUG-1787：批量建 Bug 报错不带 allowed_keys，模型对着一个 strict 数组字段（rows）猜错键名时
    // 只能反复重试。这里用一个贴近批量写工具真实形状（对象字段 + 数组字段）的
    // schema 钉死两条路径都要给出提示，防止只修了对象嵌套、漏了数组嵌套。
    const rowSchema = z.object({ title: z.string(), severity: z.string() }).strict();
    const schema = z.object({
        batch_defaults: z.object({ primary_business_id: z.string() }).strict(),
        rows: z.array(rowSchema),
    }).strict();

    it('resolves allowed_keys for an unrecognized key nested inside an object field', () => {
        let error: ZodError;
        try {
            schema.parse({ batch_defaults: { primary_business_id: 'b1', auto_source: 'x' }, rows: [] });
            throw new Error('expected parse to throw');
        } catch (e) {
            error = e as ZodError;
        }
        const details = fromValidationError(error, schema).error?.details as
            Array<{ code: string; path: unknown[]; allowed_keys?: string[] }>;
        const issue = details.find((d) => d.code === 'unrecognized_keys');
        expect(issue?.allowed_keys).toEqual(['primary_business_id']);
    });

    it('resolves allowed_keys for an unrecognized key nested inside an array element (BUG-1787)', () => {
        let error: ZodError;
        try {
            schema.parse({
                batch_defaults: { primary_business_id: 'b1' },
                rows: [{ title: 't', severity: 's', requirement_id: 'req-1' }],
            });
            throw new Error('expected parse to throw');
        } catch (e) {
            error = e as ZodError;
        }
        const details = fromValidationError(error, schema).error?.details as
            Array<{ code: string; path: unknown[]; allowed_keys?: string[] }>;
        const issue = details.find((d) => d.code === 'unrecognized_keys');
        expect(issue?.allowed_keys).toEqual(['title', 'severity']);
    });
});

describe('fromValidationError allowed_keys for discriminatedUnion/union fields (T56-P1-2)', () => {
    // 贴近 save-bug.tool.ts 的 userIdChange 形状：四个 operation 分支，键名互不相同。
    const change = z.discriminatedUnion('operation', [
        z.object({ operation: z.literal('add'), user_ids: z.array(z.string()) }).strict(),
        z.object({ operation: z.literal('remove'), user_ids: z.array(z.string()) }).strict(),
        z.object({
            operation: z.literal('replace'),
            remove_user_ids: z.array(z.string()),
            add_user_ids: z.array(z.string()),
        }).strict(),
    ]);
    const schema = z.object({ id: z.string(), assignee_change: change.optional() }).strict();

    it('passing rawArgs resolves to the exact matched branch, not a mix of all branches', () => {
        const args = { id: 'x', assignee_change: { operation: 'add', user_ids: ['u1'], member_id: 'u1' } };
        let error: ZodError;
        try {
            schema.parse(args);
            throw new Error('expected parse to throw');
        } catch (e) {
            error = e as ZodError;
        }
        const details = fromValidationError(error, schema, args).error?.details as
            Array<{ code: string; path: unknown[]; allowed_keys?: string[] }>;
        const issue = details.find((d) => d.code === 'unrecognized_keys');
        expect(issue?.path).toEqual(['assignee_change']);
        expect(issue?.allowed_keys).toEqual(['operation', 'user_ids']);
    });

    it('picks the replace branch (remove_user_ids/add_user_ids) rather than the add/remove branch', () => {
        const args = {
            id: 'x',
            assignee_change: { operation: 'replace', remove_user_ids: ['u1'], add_user_ids: ['u2'], user_ids: ['u3'] },
        };
        let error: ZodError;
        try {
            schema.parse(args);
            throw new Error('expected parse to throw');
        } catch (e) {
            error = e as ZodError;
        }
        const details = fromValidationError(error, schema, args).error?.details as
            Array<{ code: string; path: unknown[]; allowed_keys?: string[] }>;
        const issue = details.find((d) => d.code === 'unrecognized_keys');
        expect(issue?.allowed_keys).toEqual(['operation', 'remove_user_ids', 'add_user_ids']);
    });

    it('falls back to the union of all branch keys when rawArgs is omitted, instead of returning nothing', () => {
        const args = { id: 'x', assignee_change: { operation: 'add', user_ids: ['u1'], member_id: 'u1' } };
        let error: ZodError;
        try {
            schema.parse(args);
            throw new Error('expected parse to throw');
        } catch (e) {
            error = e as ZodError;
        }
        // 故意不传第三个参数——模拟还没接上 rawArgs 的调用方，验证这是"降级"而不是"报错前功尽弃"。
        const details = fromValidationError(error, schema).error?.details as
            Array<{ code: string; path: unknown[]; allowed_keys?: string[] }>;
        const issue = details.find((d) => d.code === 'unrecognized_keys');
        expect(issue?.allowed_keys).toBeDefined();
        expect(issue?.allowed_keys).toEqual(
            expect.arrayContaining(['operation', 'user_ids', 'remove_user_ids', 'add_user_ids']),
        );
    });

    it('a plain (non-discriminated) union of two object shapes also degrades to the merged key set', () => {
        const legacyOrNew = z.union([
            z.object({ old_field: z.string() }).strict(),
            z.object({ new_field: z.string() }).strict(),
        ]);
        const plainUnionSchema = z.object({ id: z.string(), payload: legacyOrNew }).strict();
        const args = { id: 'x', payload: { old_field: 'v', unexpected: 1 } };
        let error: ZodError;
        try {
            plainUnionSchema.parse(args);
            throw new Error('expected parse to throw');
        } catch (e) {
            error = e as ZodError;
        }
        const details = fromValidationError(error, plainUnionSchema, args).error?.details as
            Array<{ code: string; path: unknown[]; allowed_keys?: string[] }>;
        const issue = details.find((d) => d.code === 'unrecognized_keys');
        expect(issue?.allowed_keys).toEqual(expect.arrayContaining(['old_field', 'new_field']));
    });
});
