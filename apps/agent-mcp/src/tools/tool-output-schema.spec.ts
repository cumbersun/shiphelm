import { describe, expect, it } from 'vitest';
import { Client } from '@modelcontextprotocol/sdk/client/index.js';
import { InMemoryTransport } from '@modelcontextprotocol/sdk/inMemory.js';
import { McpServer } from '@modelcontextprotocol/sdk/server/mcp.js';
import { userContext } from '../auth/user-context';
import type { AppConfigService } from '../config/config.service';
import { PendingConfirmationStore } from './confirmation/pending-confirmation.store';
import { WriteConfirmationService } from './confirmation/write-confirmation.service';
import { toToolResult } from './result';
import { mcpOutputSchemaForTool } from './tool-output-schema';

describe('MCP output schema catalog', () => {
    it.each(['codrive.mission.act', 'codrive.requirement.update'])('publishes confirmation classification for %s', tool => {
        const schema = mcpOutputSchemaForTool(tool);
        const envelope = {ok: false, status: 'failed', result: null, error: {code: 'CONFIRM_REQUIRED', message: 'confirmation required', details: null}};
        for (const resultType of ['input_required', 'complete']) {
            expect(schema.parse({...envelope, resultType}).resultType).toBe(resultType);
        }
        expect(schema.safeParse(envelope).success).toBe(true);
        expect(schema.safeParse({...envelope, resultType: 'unknown'}).success).toBe(false);
    });
    it.each(['codrive.bug.batch_grant', 'codrive.bug.save'])(
        'delivers the %s confirmation envelope through SDK output validation',
        async (tool) => {
            const gate = new WriteConfirmationService(new PendingConfirmationStore(), {
                writeConfirmationEnabled: true,
                mcpWriteConfirmTtlMs: 60_000,
            } as AppConfigService);
            const envelope = userContext.run({ userId: 'user-1', token: 'test', requestId: 'test' },
                () => gate.inspect({ tool, args: {} }));
            if (!envelope) throw new Error('Expected a confirmation envelope');

            const server = new McpServer({ name: 'output-contract-test', version: '1.0.0' });
            const name = tool.replaceAll('.', '_');
            // Match the factory's concrete signature to avoid SDK generic instantiation depth.
            const registerTool = server.registerTool.bind(server) as unknown as (
                name: string,
                config: { inputSchema: Record<string, never>; outputSchema: ReturnType<typeof mcpOutputSchemaForTool> },
                handler: () => Promise<ReturnType<typeof toToolResult>>,
            ) => void;
            registerTool(name, {
                inputSchema: {},
                outputSchema: mcpOutputSchemaForTool(tool),
            }, async () => toToolResult(envelope));
            const client = new Client({ name: 'output-contract-test', version: '1.0.0' });
            const [serverTransport, clientTransport] = InMemoryTransport.createLinkedPair();
            try {
                await server.connect(serverTransport);
                await client.connect(clientTransport);
                // tools/list primes the SDK's JSON Schema validator, unlike Zod safeParse.
                const listed = await client.listTools();
                const result = await client.callTool({ name, arguments: {} });
                expect(result).toMatchObject({
                    isError: true,
                    structuredContent: {
                        resultType: 'input_required',
                        error: { code: 'CONFIRM_REQUIRED' },
                    },
                });
                expect(result.structuredContent).toEqual(envelope);
                // Keep the fix narrow: only the declared optional enum is allowed.
                const schema = listed.tools[0].outputSchema;
                expect(schema?.additionalProperties).toBe(false);
                expect(schema?.required).not.toContain('resultType');
                expect(schema?.properties?.resultType).toEqual({
                    type: 'string', enum: ['complete', 'input_required'],
                });
            } finally {
                await client.close();
                await server.close();
            }
        },
    );

    it('fails closed for a registered tool without an explicit output contract', () => {
        expect(() => mcpOutputSchemaForTool('codrive.unknown')).toThrow(
            'Missing MCP output schema',
        );
    });

    it('accepts backend-owned write result and change-record evolution', () => {
        const schema = mcpOutputSchemaForTool('codrive.requirement.update');
        expect(schema.safeParse({
            ok: true,
            status: 'succeeded',
            action_id: 'act-1',
            result_ref: '/api/agent/actions/act-1/result',
            result: {
                id: 'req-1',
                requirement_no: 'REQ-1',
                title: 'Requirement',
                description: 'Description',
                priority: 'backend_future_priority',
                owner_user_id: 'user-1',
                updated_at: 1784160000,
                backend_added_field: { version: 2 },
            },
            error: null,
            change_records: [{
                field: 'backend_added_field',
                before: null,
                after: { version: 2 },
                backend_meta: { source: 'agent' },
            }],
        }).success).toBe(true);
    });

    it('requires the minimum known write-result fields', () => {
        const schema = mcpOutputSchemaForTool('codrive.requirement.update');
        expect(schema.safeParse({
            ok: true,
            status: 'succeeded',
            action_id: 'act-1',
            result_ref: '/api/agent/actions/act-1/result',
            result: { id: 'req-1' },
            error: null,
            change_records: [],
        }).success).toBe(false);
    });

    it('publishes the project requirement linking aggregate result', () => {
        const schema = mcpOutputSchemaForTool('codrive.project.requirements.link');
        expect(schema.safeParse({
            ok: true,
            status: 'succeeded',
            action_id: 'act-1',
            result_ref: '/api/agent/actions/act-1/result',
            result: {
                project: { id: 'project-1', project_no: 'PRJ-1', project_key: 'PROJECT', name: 'Project' },
                linked_count: 2,
                requirements: [
                    { id: 'req-1', requirement_no: 'REQ-1', title: 'First' },
                    { id: 'req-2', requirement_no: 'REQ-2', title: 'Second' },
                ],
            },
            error: null,
            change_records: [],
        }).success).toBe(true);
    });

    it('does not publish arbitrary failed-result shapes as successful result contracts', () => {
        const schema = mcpOutputSchemaForTool('codrive.action.result');
        expect(schema.safeParse({
            ok: false,
            status: 'failed',
            action_id: 'act-1',
            result: { backend_partial: { attempted: true } },
            error: {
                code: 'BACKEND_RULE_REJECTED',
                message: 'Backend rejected the operation',
                details: { field: 'status' },
            },
        }).success).toBe(false);
    });

    it('keeps failed null results representable for the runtime envelope validator', () => {
        const schema = mcpOutputSchemaForTool('codrive.requirement.update');
        expect(schema.safeParse({
            ok: false,
            status: 'failed',
            result: null,
            error: {
                code: 'VALIDATION_FAILED',
                message: 'invalid update',
                details: null,
            },
        }).success).toBe(true);
    });

    it('accepts a successful write when the HTTP-success response has no result payload', () => {
        const schema = mcpOutputSchemaForTool('codrive.requirement.create');
        expect(schema.safeParse({
            ok: true,
            status: 'succeeded',
            action_id: 'act-1',
            result_ref: '/api/agent/actions/act-1/result',
            result: null,
            error: null,
            change_records: [],
        }).success).toBe(true);
    });

    it('accepts additive fields in backend-owned read projections', () => {
        const schema = mcpOutputSchemaForTool('codrive.requirement.list');
        expect(schema.safeParse({
            ok: true,
            status: 'succeeded',
            result: {
                total: 1,
                requirements: [{
                    id: 'req-1',
                    requirement_no: 'REQ-1',
                    title: 'Requirement',
                    status: 'backend_future_status',
                    priority: 'backend_future_priority',
                    owner: null,
                    current_phase_code: 'BUILD',
                    expected_go_live: null,
                    updated_at: 'backend-owned-time-format',
                    backend_added_field: { version: 2 },
                }],
                backend_cursor: 'cursor-2',
            },
            error: null,
        }).success).toBe(true);
    });

    it('publishes the Artifact FILE and LINK read projections', () => {
        const schema = mcpOutputSchemaForTool('codrive.artifact.get');
        expect(schema.safeParse({
            ok: true,
            status: 'succeeded',
            result: {
                artifact_id: 'artifact-1',
                artifact_kind: 'FILE',
                artifact_type: 'FINAL',
                work_item_id: 'work-1',
                title: 'PRD',
                file_name: 'prd.md',
                format: 'markdown',
                content_type: 'text/markdown',
                size_bytes: 5,
                content: { encoding: 'utf-8', text: '# PRD' },
                download: { url: 'https://objects.example/prd', expires_at: '2026-08-27T12:05:00Z' },
                created_by: 'user-1',
                created_at: '2026-08-27T12:00:00Z',
            },
            error: null,
        }).success).toBe(true);
        expect(schema.safeParse({
            ok: true,
            status: 'succeeded',
            result: {
                artifact_id: 'artifact-link',
                artifact_kind: 'LINK',
                artifact_type: 'FINAL',
                work_item_id: 'work-1',
                title: 'Spec',
                source_url: 'https://docs.example/spec',
                created_at: '2026-08-27T12:00:00Z',
            },
            error: null,
        }).success).toBe(true);
    });

    it('publishes the Bug remind candidate projection', () => {
        const schema = mcpOutputSchemaForTool('codrive.bug.remind_candidates');
        expect(schema.safeParse({
            ok: true,
            status: 'succeeded',
            result: {
                items: [{
                    bug_id: 'bug-1',
                    bug_no: 'BUG-1',
                    title: '登录失败',
                    severity: 'critical',
                    severity_label: '严重',
                    status: 'handling',
                    status_label: '处理中',
                    assignees: [{
                        userId: 'user-1',
                        userName: 'Owner',
                        avatarUrl: '',
                    }],
                    created_at: '2026-07-24T08:00:00Z',
                }],
                total: 1,
            },
            error: null,
        }).success).toBe(true);
    });
});
