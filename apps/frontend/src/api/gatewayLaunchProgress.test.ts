import assert from 'node:assert/strict';
import { test } from 'node:test';
import { shouldPollGatewayTaskProgress } from './gatewayLaunchProgress';

test('continues polling through every preparation and launch stage', () => {
    for (const stage of ['initializing', 'fetching_task', 'fetching_components', 'cleanup_deprecated', 'installing_skills', 'installing_plugins', 'installing_mcp', 'checking_agent', 'ready', 'executing']) {
        assert.equal(shouldPollGatewayTaskProgress({ task_id: 'task', platform: 'codex-gui', status: 'running', stage, progress: 40 }), true, stage);
    }
});

test('waits for actual success after the accepted launch', async () => {
    const { waitForGatewayTaskLaunch } = await import('./gatewayLaunchProgress');
    const states = ['running', 'running', 'success'];
    let calls = 0;
    await waitForGatewayTaskLaunch(async () => ({ task_id: 'task', platform: 'codex-gui', status: states[calls++], stage: 'installing_skills', progress: 40 }), { pollIntervalMs: 0 });
    assert.equal(calls, 3);
});

test('surfaces the skill download failure instead of reporting launch success', async () => {
    const { waitForGatewayTaskLaunch } = await import('./gatewayLaunchProgress');
    await assert.rejects(waitForGatewayTaskLaunch(async () => ({ task_id: 'task', platform: 'codex-gui', status: 'failed', stage: 'installing_skills', progress: 40, error: 'Skill coder 安装失败：download failed: status 403' })), /Skill coder 安装失败：download failed: status 403/);
});

test('reports timeout and progress request failures', async () => {
    const { waitForGatewayTaskLaunch } = await import('./gatewayLaunchProgress');
    await assert.rejects(waitForGatewayTaskLaunch(async () => ({ task_id: 'task', platform: 'codex-gui', status: 'running', stage: 'installing_skills', progress: 40 }), { timeoutMs: 0 }), /超时/);
    await assert.rejects(waitForGatewayTaskLaunch(async () => { throw new Error('本地代理连接失败'); }), /本地代理连接失败/);
});

test('stops polling terminal statuses and rejects unsuccessful termination', async () => {
    const { waitForGatewayTaskLaunch } = await import('./gatewayLaunchProgress');
    for (const status of ['success', 'completed', 'done', 'failed', 'error', 'cancelled', 'canceled', 'stopped']) {
        const progress = { task_id: 'task', platform: 'codex-gui', status, stage: 'installing_skills', progress: 40 };
        assert.equal(shouldPollGatewayTaskProgress(progress), false);
        if (['success', 'completed', 'done'].includes(status)) {
            await waitForGatewayTaskLaunch(async () => progress);
        } else {
            await assert.rejects(waitForGatewayTaskLaunch(async () => progress), /失败|终止/);
        }
    }
});
