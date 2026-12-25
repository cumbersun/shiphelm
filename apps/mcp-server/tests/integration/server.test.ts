import { describe, it, expect, vi, afterEach } from 'vitest';
import http from 'node:http';
import { spawn } from 'node:child_process';
import { fileURLToPath } from 'node:url';
import path from 'node:path';
import { Client } from '@modelcontextprotocol/sdk/client/index.js';
import { InMemoryTransport } from '@modelcontextprotocol/sdk/inMemory.js';
import { StdioClientTransport } from '@modelcontextprotocol/sdk/client/stdio.js';
import { createServer } from '../../src/server.js';
import { loadConfig, type Config } from '../../src/config.js';

const TEST_MCP_TOKEN = 'shmcp_int00001_syntheticIntegrationSecretXYZ789';

const testConfig: Config = {
    backendUrl: 'http://localhost:9090',
    mcpToken: TEST_MCP_TOKEN,
    backendTimeoutMs: 5000,
    serverName: 'shiphelm-mcp',
    serverVersion: '0.1.0',
};

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const mcpServerRoot = path.resolve(__dirname, '..', '..');
const entryScript = path.join(mcpServerRoot, 'src', 'index.ts');
const tsxBin = path.join(mcpServerRoot, 'node_modules', '.bin', 'tsx');

async function setupIntegration(config: Config = testConfig) {
    const server = createServer(config);
    const [serverTransport, clientTransport] = InMemoryTransport.createLinkedPair();
    const mcpClient = new Client({ name: 'integration-test', version: '0.0.0' });

    await Promise.all([
        server.connect(serverTransport),
        mcpClient.connect(clientTransport),
    ]);

    return mcpClient;
}

function startMockBackend(
    handler: (req: http.IncomingMessage, res: http.ServerResponse) => void,
): Promise<{ url: string; close: () => Promise<void> }> {
    return new Promise((resolve, reject) => {
        const server = http.createServer(handler);
        server.on('error', reject);
        server.listen(0, '127.0.0.1', () => {
            const addr = server.address();
            if (!addr || typeof addr === 'string') {
                reject(new Error('Failed to bind mock backend'));
                return;
            }
            resolve({
                url: `http://127.0.0.1:${addr.port}`,
                close: () =>
                    new Promise<void>((resClose, rejClose) => {
                        server.close((err) => (err ? rejClose(err) : resClose()));
                    }),
            });
        });
    });
}

function runCliExpectExit(envOverrides: Record<string, string | undefined>): Promise<{
    code: number | null;
    stdout: string;
    stderr: string;
}> {
    return new Promise((resolve, reject) => {
        const childEnv: NodeJS.ProcessEnv = { ...process.env };
        delete childEnv.BACKEND_URL;
        delete childEnv.BACKEND_TIMEOUT_MS;
        delete childEnv.SHIPHELM_MCP_TOKEN;
        delete childEnv.MCP_TOKEN;
        for (const [k, v] of Object.entries(envOverrides)) {
            if (v === undefined) {
                delete childEnv[k];
            } else {
                childEnv[k] = v;
            }
        }

        const child = spawn(tsxBin, [entryScript], {
            cwd: mcpServerRoot,
            env: childEnv,
            stdio: ['pipe', 'pipe', 'pipe'],
        });

        let stdout = '';
        let stderr = '';
        child.stdout.on('data', (chunk: Buffer) => {
            stdout += chunk.toString('utf8');
        });
        child.stderr.on('data', (chunk: Buffer) => {
            stderr += chunk.toString('utf8');
        });
        child.on('error', reject);
        child.on('close', (code) => {
            resolve({ code, stdout, stderr });
        });
    });
}

describe('MCP Server integration', () => {
    afterEach(() => {
        vi.restoreAllMocks();
        vi.unstubAllGlobals();
    });

    it('reports shiphelm-mcp server info on initialize', async () => {
        const mcpClient = await setupIntegration(
            loadConfig({ SHIPHELM_MCP_TOKEN: TEST_MCP_TOKEN }),
        );

        expect(mcpClient.getServerVersion()).toEqual({
            name: 'shiphelm-mcp',
            version: '0.1.0',
        });
    });

    it('lists all platform tools including platform_get_skill', async () => {
        const mcpClient = await setupIntegration();
        const { tools } = await mcpClient.listTools();

        const names = tools.map((t) => t.name);
        expect(names).toContain('platform_get_task');
        expect(names).toContain('platform_update_task_status');
        expect(names).toContain('platform_submit_task_result');
        expect(names).toContain('platform_get_skill');
        expect(tools).toHaveLength(4);
    });

    it('platform_get_task returns isError when backend is unavailable without leaking token', async () => {
        vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new Error(`ECONNREFUSED ${TEST_MCP_TOKEN}`)));

        const mcpClient = await setupIntegration();

        const result = await mcpClient.callTool({
            name: 'platform_get_task',
            arguments: { taskId: 'task-1' },
        });
        expect(result.isError).toBe(true);
        const text = (result.content[0] as { type: string; text: string }).text;
        expect(text).toContain('unavailable');
        expect(text).not.toContain(TEST_MCP_TOKEN);
    });

    it('platform_get_task returns compact task data from inner API envelope', async () => {
        vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
            ok: true,
            json: () => Promise.resolve({
                code: 200,
                message: 'success',
                data: {
                    id: 'task-1',
                    work_item_id: 'wi-1',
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
                    business_context: {
                        object_type: 'task',
                        object_id: 'task-1',
                        primary_object_type: 'work_item',
                        primary_object_id: 'wi-1',
                        work_item_id: 'wi-1',
                        bug_id: 'bug-1',
                        space_id: 'space-1',
                    },
                },
            }),
        }));

        const mcpClient = await setupIntegration();

        const result = await mcpClient.callTool({
            name: 'platform_get_task',
            arguments: { taskId: 'task-1' },
        });

        expect(result.isError).toBeFalsy();
        const text = (result.content[0] as { type: string; text: string }).text;
        expect(JSON.parse(text)).toEqual({
            id: 'task-1',
            work_item_id: 'wi-1',
            requirement_title: 'Test Task',
            skill_id: 'skill-1',
            skill_key: 'test-skill',
            skill_name: 'Test Skill',
            business_context: {
                object_type: 'task',
                object_id: 'task-1',
                primary_object_type: 'work_item',
                primary_object_id: 'wi-1',
                work_item_id: 'wi-1',
                bug_id: 'bug-1',
                space_id: 'space-1',
            },
            nexus_context: null,
        });
    });

    it('platform_update_task_status succeeds with mocked backend', async () => {
        vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
            ok: true,
            json: () => Promise.resolve({ code: 200, message: 'success', data: { task_id: 'task-1', status: 'running' } }),
        }));

        const mcpClient = await setupIntegration();

        const result = await mcpClient.callTool({
            name: 'platform_update_task_status',
            arguments: { taskId: 'task-1', status: 'running' },
        });

        expect(result.isError).toBeFalsy();
        expect((result.content[0] as { type: string; text: string }).text).toContain('"task_id":"task-1"');
    });

    it('platform_submit_task_result succeeds with mocked backend', async () => {
        vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
            ok: true,
            json: () => Promise.resolve({ code: 200, message: 'success', data: { task_id: 'task-1', status: 'completed' } }),
        }));

        const mcpClient = await setupIntegration();

        const result = await mcpClient.callTool({
            name: 'platform_submit_task_result',
            arguments: {
                taskId: 'task-1',
                resultText: 'review completed',
                summary: 'found 2 issues',
                metadata: { issuesFound: 2 },
            },
        });

        expect(result.isError).toBeFalsy();
        expect((result.content[0] as { type: string; text: string }).text).toContain('"status":"completed"');
    });

    it('executes full initialize -> tools/list -> tools/call (all 4 tools) over real HTTP with Bearer auth and 401/403 mapping', async () => {
        const seenAuthHeaders: Array<{ path: string; auth: string | undefined }> = [];
        let mode: 'ok' | '401' | '403' = 'ok';

        const mockBackend = await startMockBackend((req, res) => {
            seenAuthHeaders.push({
                path: req.url ?? '',
                auth: req.headers.authorization,
            });
            res.setHeader('Content-Type', 'application/json');

            if (mode === '401') {
                res.statusCode = 401;
                res.end(JSON.stringify({
                    code: 401,
                    message: `mcp token has been revoked (${TEST_MCP_TOKEN})`,
                    data: null,
                }));
                return;
            }
            if (mode === '403') {
                res.statusCode = 403;
                res.end(JSON.stringify({
                    code: 403,
                    message: `forbidden: task is outside authorized space scope (${TEST_MCP_TOKEN})`,
                    data: null,
                }));
                return;
            }

            if (req.method === 'GET' && req.url === '/internal/v1/tasks/task-http-1') {
                res.statusCode = 200;
                res.end(JSON.stringify({
                    code: 200,
                    message: 'success',
                    data: {
                        id: 'task-http-1',
                        requirement_title: 'HTTP E2E Task',
                        requirement_description: '',
                        skill_id: 'code-review',
                        skill_ids: [],
                        skills: [],
                        skill_key: 'code-review',
                        skill_name: 'Code Review',
                        skill_display_name: 'Code Review',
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
                        business_context: null,
                        nexus_context: null,
                    },
                }));
                return;
            }

            if (req.method === 'POST' && req.url === '/internal/v1/tasks/task-http-1/status') {
                res.statusCode = 200;
                res.end(JSON.stringify({
                    code: 200,
                    message: 'success',
                    data: { task_id: 'task-http-1', status: 'running' },
                }));
                return;
            }

            if (req.method === 'POST' && req.url === '/internal/v1/tasks/task-http-1/result') {
                res.statusCode = 200;
                res.end(JSON.stringify({
                    code: 200,
                    message: 'success',
                    data: { task_id: 'task-http-1', status: 'completed' },
                }));
                return;
            }

            if (req.method === 'GET' && req.url === '/internal/v1/skills/code-review/content') {
                res.statusCode = 200;
                res.end(JSON.stringify({
                    code: 200,
                    message: 'success',
                    data: {
                        skillId: 'code-review',
                        skillKey: 'code-review',
                        content: '# Code Review Skill',
                    },
                }));
                return;
            }

            res.statusCode = 404;
            res.end(JSON.stringify({ code: 404, message: 'not found', data: null }));
        });

        try {
            const transport = new StdioClientTransport({
                command: tsxBin,
                args: [entryScript],
                cwd: mcpServerRoot,
                env: {
                    ...process.env,
                    BACKEND_URL: mockBackend.url,
                    SHIPHELM_MCP_TOKEN: TEST_MCP_TOKEN,
                    BACKEND_TIMEOUT_MS: '5000',
                },
                stderr: 'pipe',
            });

            let stderrOutput = '';
            transport.stderr?.on('data', (chunk: Buffer) => {
                stderrOutput += chunk.toString('utf8');
            });

            const mcpClient = new Client({ name: 'stdio-e2e-client', version: '0.0.0' });
            await mcpClient.connect(transport);

            try {
                expect(mcpClient.getServerVersion()).toEqual({
                    name: 'shiphelm-mcp',
                    version: '0.1.0',
                });

                const { tools } = await mcpClient.listTools();
                expect(tools.map((t) => t.name).sort()).toEqual([
                    'platform_get_skill',
                    'platform_get_task',
                    'platform_submit_task_result',
                    'platform_update_task_status',
                ]);

                const taskRes = await mcpClient.callTool({
                    name: 'platform_get_task',
                    arguments: { taskId: 'task-http-1' },
                });
                expect(taskRes.isError).toBeFalsy();
                expect((taskRes.content[0] as { type: string; text: string }).text).toContain('HTTP E2E Task');

                const statusRes = await mcpClient.callTool({
                    name: 'platform_update_task_status',
                    arguments: { taskId: 'task-http-1', status: 'running' },
                });
                expect(statusRes.isError).toBeFalsy();

                const resultRes = await mcpClient.callTool({
                    name: 'platform_submit_task_result',
                    arguments: {
                        taskId: 'task-http-1',
                        summary: 'Done',
                        resultText: 'All checks passed',
                    },
                });
                expect(resultRes.isError).toBeFalsy();

                const skillRes = await mcpClient.callTool({
                    name: 'platform_get_skill',
                    arguments: { skillId: 'code-review' },
                });
                expect(skillRes.isError).toBeFalsy();
                expect((skillRes.content[0] as { type: string; text: string }).text).toBe('# Code Review Skill');

                // 401: revoked / invalid token
                mode = '401';
                const unauthRes = await mcpClient.callTool({
                    name: 'platform_get_task',
                    arguments: { taskId: 'task-http-1' },
                });
                expect(unauthRes.isError).toBe(true);
                const unauthText = (unauthRes.content[0] as { type: string; text: string }).text;
                expect(unauthText).toContain('401');
                expect(unauthText).toContain('revoked');
                expect(unauthText).not.toContain(TEST_MCP_TOKEN);

                // 403: cross-space forbidden (server stays alive after 401)
                mode = '403';
                const forbiddenRes = await mcpClient.callTool({
                    name: 'platform_get_skill',
                    arguments: { skillId: 'code-review' },
                });
                expect(forbiddenRes.isError).toBe(true);
                const forbiddenText = (forbiddenRes.content[0] as { type: string; text: string }).text;
                expect(forbiddenText).toContain('403');
                expect(forbiddenText).toContain('space scope');
                expect(forbiddenText).not.toContain(TEST_MCP_TOKEN);

                // Verify every backend call carried Authorization: Bearer <token>
                expect(seenAuthHeaders).toHaveLength(6);
                for (const entry of seenAuthHeaders) {
                    expect(entry.auth).toBe(`Bearer ${TEST_MCP_TOKEN}`);
                }

                // Verify stderr started log and zero token leakage
                expect(stderrOutput).toContain(`[mcp-server] started (backend=${mockBackend.url})`);
                expect(stderrOutput).not.toContain(TEST_MCP_TOKEN);
            } finally {
                await mcpClient.close();
            }
        } finally {
            await mockBackend.close();
        }
    });

    it('fails closed on startup when SHIPHELM_MCP_TOKEN is missing without polluting stdout', async () => {
        const result = await runCliExpectExit({
            BACKEND_URL: 'http://127.0.0.1:9580',
        });

        expect(result.code).toBe(1);
        expect(result.stdout).toBe('');
        expect(result.stderr).toContain('ConfigError');
        expect(result.stderr).toContain('SHIPHELM_MCP_TOKEN');
    });

    it('fails closed on startup when BACKEND_URL is invalid without leaking token to stdout or stderr', async () => {
        const result = await runCliExpectExit({
            BACKEND_URL: 'ftp://invalid-backend.example.com',
            SHIPHELM_MCP_TOKEN: TEST_MCP_TOKEN,
        });

        expect(result.code).toBe(1);
        expect(result.stdout).toBe('');
        expect(result.stderr).toContain('ConfigError');
        expect(result.stderr).toContain('BACKEND_URL');
        expect(result.stderr).not.toContain(TEST_MCP_TOKEN);
    });
});
