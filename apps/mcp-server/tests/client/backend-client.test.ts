import { describe, it, expect, vi, beforeEach } from 'vitest';
import { BackendClient } from '../../src/client/backend-client.js';
import { BackendUnavailableError, BackendApiError } from '../../src/errors.js';
import type { Config } from '../../src/config.js';

const config: Config = {
    backendUrl: 'http://localhost:9090',
    backendTimeoutMs: 5000,
    serverName: 'test',
    serverVersion: '0.0.0',
};

describe('BackendClient', () => {
    beforeEach(() => {
        vi.restoreAllMocks();
    });

    describe('getTask', () => {
        it('returns task detail on success', async () => {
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
                expect.objectContaining({ method: 'GET' }),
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

        it('throws BackendApiError on non-2xx response', async () => {
            vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
                ok: false,
                status: 404,
                text: () => Promise.resolve('not found'),
            }));

            const client = new BackendClient(config);
            await expect(client.getTask('task-1')).rejects.toBeInstanceOf(BackendApiError);
        });

        it('throws BackendUnavailableError on network failure', async () => {
            vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new Error('ECONNREFUSED')));

            const client = new BackendClient(config);
            await expect(client.getTask('task-1')).rejects.toBeInstanceOf(BackendUnavailableError);
        });
    });

    describe('updateTaskStatus', () => {
        it('sends POST request with correct body', async () => {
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
                    body: JSON.stringify({ status: 'running' }),
                }),
            );
        });
    });

    describe('submitTaskResult', () => {
        it('sends POST request with correct body', async () => {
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
                    body: JSON.stringify({
                        result_text: 'Detailed review result',
                        summary: 'Done',
                        metadata: { output: 'test' },
                    }),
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
