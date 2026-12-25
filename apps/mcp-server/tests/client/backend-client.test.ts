import { describe, it, expect, vi, beforeEach } from 'vitest';
import { inspect } from 'node:util';
import { BackendClient } from '../../src/client/backend-client.js';
import {
    ConfigError,
    BackendUnavailableError,
    BackendAuthError,
    BackendForbiddenError,
    BackendApiError,
} from '../../src/errors.js';
import type { Config } from '../../src/config.js';

const TEST_MCP_TOKEN = 'shmcp_client01_syntheticTokenSecretABC123';

const config: Config = {
    backendUrl: 'http://localhost:9090',
    mcpToken: TEST_MCP_TOKEN,
    backendTimeoutMs: 5000,
    serverName: 'test',
    serverVersion: '0.0.0',
};

describe('BackendClient', () => {
    beforeEach(() => {
        vi.restoreAllMocks();
    });

    it('fails closed when constructed without a non-empty mcpToken', () => {
        expect(() => new BackendClient({ ...config, mcpToken: '' })).toThrow(ConfigError);
        expect(() => new BackendClient({ ...config, mcpToken: '   ' })).toThrow(ConfigError);
    });

    it('does not expose mcpToken in JSON serialization, Object.keys, or util.inspect', () => {
        const client = new BackendClient(config);
        expect(JSON.stringify(client)).not.toContain(TEST_MCP_TOKEN);
        expect(Object.keys(client)).not.toContain('mcpToken');
        expect(inspect(client)).not.toContain(TEST_MCP_TOKEN);
    });

    describe('getTask', () => {
        it('returns task detail and sends Authorization Bearer header on success', async () => {
            const taskDetail = {
                id: 'task-1',
                requirement_title: 'Test Task',
                requirement_description: 'Description',
                skill_id: 'skill-1',
                skill_ids: ['skill-1', 'skill-2'],
                skills: [
                    { id: 'skill-1', name: 'Test Skill', skill_key: 'test-skill' },
                    { id: 'skill-2', name: 'Review Skill', skill_key: 'review-skill' },
                ],
                skill_key: 'test-skill',
                skill_name: 'Test Skill',
                skill_display_name: 'Test Skill',
                prompt_template: '',
                expected_output: '',
                status: 'pending',
                status_note: '',
                result_text: '',
                summary: '',
                created_at: 0,
                updated_at: 0,
                opened_at: 0,
                started_at: 0,
                completed_at: 0,
                failed_at: 0,
                metadata: {},
                attachments: [],
                workspace_hint: '',
                nexus_context: {
                    provider: 'Codrive',
                    external_id: 'task-1',
                    mode: 'standard',
                },
            };
            vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
                ok: true,
                json: () => Promise.resolve(taskDetail),
            }));

            const client = new BackendClient(config);
            const result = await client.getTask('task-1');

            expect(result).toEqual(taskDetail);
            expect(fetch).toHaveBeenCalledWith(
                'http://localhost:9090/internal/v1/tasks/task-1',
                expect.objectContaining({
                    method: 'GET',
                    headers: {
                        'Content-Type': 'application/json',
                        Authorization: `Bearer ${TEST_MCP_TOKEN}`,
                    },
                }),
            );
        });

        it('returns task detail from inner API envelope', async () => {
            const taskDetail = {
                id: 'task-1',
                requirement_title: 'Test Task',
                requirement_description: 'Description',
                skill_id: 'skill-1',
                skill_ids: [],
                skills: [],
                skill_key: 'test-skill',
                skill_name: 'Test Skill',
                skill_display_name: 'Test Skill',
                prompt_template: '',
                expected_output: '',
                status: 'pending',
                status_note: '',
                result_text: '',
                summary: '',
                created_at: 0,
                updated_at: 0,
                opened_at: 0,
                started_at: 0,
                completed_at: 0,
                failed_at: 0,
                metadata: {},
                attachments: [],
                workspace_hint: '',
                nexus_context: {
                    provider: 'Codrive',
                    external_id: 'task-1',
                    mode: 'standard',
                },
            };
            vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
                ok: true,
                json: () => Promise.resolve({ code: 200, message: 'success', data: taskDetail }),
            }));

            const client = new BackendClient(config);
            const result = await client.getTask('task-1');

            expect(result).toEqual(taskDetail);
        });

        it('maps 401 to BackendAuthError and redacts any echoed token', async () => {
            vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
                ok: false,
                status: 401,
                text: () => Promise.resolve(JSON.stringify({
                    code: 401,
                    message: `mcp token has been revoked: Bearer ${TEST_MCP_TOKEN}`,
                    data: null,
                })),
            }));

            const client = new BackendClient(config);
            let caught: unknown;
            try {
                await client.getTask('task-1');
            } catch (err) {
                caught = err;
            }
            expect(caught).toBeInstanceOf(BackendAuthError);
            const message = (caught as Error).message;
            expect(message).toContain('401');
            expect(message).toContain('revoked');
            expect(message).not.toContain(TEST_MCP_TOKEN);
            expect(JSON.stringify(caught)).not.toContain(TEST_MCP_TOKEN);
        });

        it('maps 403 to BackendForbiddenError and redacts any echoed token', async () => {
            vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
                ok: false,
                status: 403,
                text: () => Promise.resolve(JSON.stringify({
                    code: 403,
                    message: `forbidden: task is outside authorized space scope (${TEST_MCP_TOKEN})`,
                    data: null,
                })),
            }));

            const client = new BackendClient(config);
            let caught: unknown;
            try {
                await client.getTask('task-1');
            } catch (err) {
                caught = err;
            }
            expect(caught).toBeInstanceOf(BackendForbiddenError);
            const message = (caught as Error).message;
            expect(message).toContain('403');
            expect(message).toContain('space scope');
            expect(message).not.toContain(TEST_MCP_TOKEN);
            expect(JSON.stringify(caught)).not.toContain(TEST_MCP_TOKEN);
        });

        it('throws BackendApiError on other non-2xx responses with token redacted', async () => {
            vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
                ok: false,
                status: 404,
                text: () => Promise.resolve(`not found for ${TEST_MCP_TOKEN}`),
            }));

            const client = new BackendClient(config);
            let caught: unknown;
            try {
                await client.getTask('task-1');
            } catch (err) {
                caught = err;
            }
            expect(caught).toBeInstanceOf(BackendApiError);
            expect((caught as Error).message).not.toContain(TEST_MCP_TOKEN);
        });

        it('throws BackendUnavailableError on network failure and redacts token', async () => {
            vi.stubGlobal('fetch', vi.fn().mockRejectedValue(
                new Error(`ECONNREFUSED Authorization: Bearer ${TEST_MCP_TOKEN}`),
            ));

            const client = new BackendClient(config);
            let caught: unknown;
            try {
                await client.getTask('task-1');
            } catch (err) {
                caught = err;
            }
            expect(caught).toBeInstanceOf(BackendUnavailableError);
            expect((caught as Error).message).toContain('unavailable');
            expect((caught as Error).message).not.toContain(TEST_MCP_TOKEN);
        });

        it('throws BackendUnavailableError with timeout context on TimeoutError', async () => {
            const timeoutErr = new Error(`Request timed out with ${TEST_MCP_TOKEN}`);
            timeoutErr.name = 'TimeoutError';
            vi.stubGlobal('fetch', vi.fn().mockRejectedValue(timeoutErr));

            const client = new BackendClient(config);
            let caught: unknown;
            try {
                await client.getTask('task-1');
            } catch (err) {
                caught = err;
            }
            expect(caught).toBeInstanceOf(BackendUnavailableError);
            expect((caught as Error).message).toContain('timed out');
            expect((caught as Error).message).not.toContain(TEST_MCP_TOKEN);
        });
    });

    describe('updateTaskStatus', () => {
        it('sends POST request with Authorization Bearer header and correct body', async () => {
            vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
                ok: true,
                json: () => Promise.resolve({ code: 200, message: 'success', data: { task_id: 'task-1', status: 'running' } }),
            }));

            const client = new BackendClient(config);
            const result = await client.updateTaskStatus({
                taskId: 'task-1',
                status: 'running',
            });

            expect(result).toEqual({ task_id: 'task-1', status: 'running' });
            expect(fetch).toHaveBeenCalledWith(
                'http://localhost:9090/internal/v1/tasks/task-1/status',
                expect.objectContaining({
                    method: 'POST',
                    headers: {
                        'Content-Type': 'application/json',
                        Authorization: `Bearer ${TEST_MCP_TOKEN}`,
                    },
                    body: JSON.stringify({ status: 'running' }),
                }),
            );
        });
    });

    describe('submitTaskResult', () => {
        it('sends POST request with Authorization Bearer header and correct body', async () => {
            vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
                ok: true,
                json: () => Promise.resolve({ code: 200, message: 'success', data: { task_id: 'task-1', status: 'completed' } }),
            }));

            const client = new BackendClient(config);
            const result = await client.submitTaskResult({
                taskId: 'task-1',
                resultText: 'Detailed review result',
                summary: 'Done',
                metadata: { output: 'test' },
            });

            expect(result).toEqual({ task_id: 'task-1', status: 'completed' });
            expect(fetch).toHaveBeenCalledWith(
                'http://localhost:9090/internal/v1/tasks/task-1/result',
                expect.objectContaining({
                    method: 'POST',
                    headers: {
                        'Content-Type': 'application/json',
                        Authorization: `Bearer ${TEST_MCP_TOKEN}`,
                    },
                    body: JSON.stringify({
                        result_text: 'Detailed review result',
                        summary: 'Done',
                        metadata: { output: 'test' },
                    }),
                }),
            );
        });
    });

    describe('getSkillContent', () => {
        it('sends GET request with Authorization Bearer header', async () => {
            vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
                ok: true,
                json: () => Promise.resolve({
                    code: 200,
                    message: 'success',
                    data: {
                        skillId: 'code-review',
                        skillKey: 'code-review',
                        content: '# Code Review Guide',
                    },
                }),
            }));

            const client = new BackendClient(config);
            const result = await client.getSkillContent('code-review');

            expect(result).toEqual({
                skillId: 'code-review',
                skillKey: 'code-review',
                content: '# Code Review Guide',
            });
            expect(fetch).toHaveBeenCalledWith(
                'http://localhost:9090/internal/v1/skills/code-review/content',
                expect.objectContaining({
                    method: 'GET',
                    headers: {
                        'Content-Type': 'application/json',
                        Authorization: `Bearer ${TEST_MCP_TOKEN}`,
                    },
                }),
            );
        });
    });

    it('strips trailing slash from backendUrl', async () => {
        vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
            ok: true,
            json: () => Promise.resolve({ id: 'task-1', requirement_title: '', requirement_description: '', skill_id: '', skill_ids: [], skills: [], skill_key: '', skill_name: '', skill_display_name: '', prompt_template: '', expected_output: '', status: '', status_note: '', result_text: '', summary: '', created_at: 0, updated_at: 0, opened_at: 0, started_at: 0, completed_at: 0, failed_at: 0, metadata: {}, attachments: [], workspace_hint: '' }),
        }));

        const clientWithSlash = new BackendClient({ ...config, backendUrl: 'http://localhost:9090/' });
        await clientWithSlash.getTask('task-1');

        expect((fetch as ReturnType<typeof vi.fn>).mock.calls[0][0]).toBe(
            'http://localhost:9090/internal/v1/tasks/task-1',
        );
    });
});
