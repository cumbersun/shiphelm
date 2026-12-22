import assert from 'node:assert/strict';
import test from 'node:test';
import { ACTIVITY_REFRESH_ALL_KEY, collectLimenWriteInvalidationTargets, normalizeLimenToolName } from './limenActionResultInvalidation';

test('normalizes ISH short names and preserves existing Limen and remote spellings', () => {
    for (const name of ['mcp_codrive_bug_save', 'mcp__codriver_agent_mcp__codrive_bug_save', 'codrive.bug.save']) {
        assert.equal(normalizeLimenToolName(name), 'codrive_bug_save');
    }
});

function aiMessage(id: string, toolCalls: Array<{ id: string; name: string }>) {
    return { id, type: 'ai', content: '', tool_calls: toolCalls } as never;
}

function toolResult(toolCallId: string, content: unknown, status: 'success' | 'error' = 'success') {
    return { type: 'tool', tool_call_id: toolCallId, status, content } as never;
}

const CONFIRM_REQUIRED_ENVELOPE = JSON.stringify({
    error: { code: 'CONFIRM_REQUIRED', details: { confirm_token: 't', tool: 'codrive.bug.save' } },
});

test('flags bugs and workbench targets after codrive.bug.save succeeds', () => {
    const messages = [
        aiMessage('ai-1', [{ id: 'tc-1', name: 'codrive.bug.save' }]),
        toolResult('tc-1', JSON.stringify({ id: 'bug-1', bug_no: 'BUG-1' })),
    ];
    const targets = collectLimenWriteInvalidationTargets(messages, new Set());
    assert.deepEqual([...targets].sort(), ['bugs', 'workbench']);
});

// 节点指派改节点负责人并连带工作项经办人：详情 / 列表 / 任务区 / 工作台四处都要刷。
test('flags detail, list, work-items and workbench targets after codrive.node.assign succeeds', () => {
    const messages = [
        aiMessage('ai-1', [{ id: 'tc-1', name: 'codrive.node.assign' }]),
        toolResult('tc-1', JSON.stringify({ requirement_id: 'req-1', node_id: 'n-1' })),
    ];
    const targets = collectLimenWriteInvalidationTargets(messages, new Set());
    assert.deepEqual([...targets].sort(), ['requirement-detail', 'requirements', 'work-items', 'workbench']);
});

// T75 起 work_item 写操作同时刷需求列表（列表有进度/阶段列，手动路径口径相同）。
// T77 起 work_item 写操作还要刷需求详情（节点/卡片状态）与工作台。
test('flags work-items, requirement-detail, requirements and workbench after codrive.work_item.save succeeds', () => {
    const messages = [
        aiMessage('ai-1', [{ id: 'tc-1', name: 'codrive.work_item.save' }]),
        toolResult('tc-1', JSON.stringify({ id: 'wi-1' })),
    ];
    const targets = collectLimenWriteInvalidationTargets(messages, new Set());
    assert.deepEqual([...targets].sort(), ['requirement-detail', 'requirements', 'work-items', 'workbench']);
});

test('does not flag anything while the tool call has no result yet', () => {
    const messages = [aiMessage('ai-1', [{ id: 'tc-1', name: 'codrive.bug.save' }])];
    const targets = collectLimenWriteInvalidationTargets(messages, new Set());
    assert.deepEqual([...targets], []);
});

test('does not flag anything for a failed tool call', () => {
    const messages = [
        aiMessage('ai-1', [{ id: 'tc-1', name: 'codrive.bug.save' }]),
        toolResult('tc-1', 'boom', 'error'),
    ];
    const targets = collectLimenWriteInvalidationTargets(messages, new Set());
    assert.deepEqual([...targets], []);
});

test('does not flag anything for a CONFIRM_REQUIRED placeholder result (T29 gate)', () => {
    const messages = [
        aiMessage('ai-1', [{ id: 'tc-1', name: 'codrive.bug.save' }]),
        toolResult('tc-1', CONFIRM_REQUIRED_ENVELOPE),
    ];
    const targets = collectLimenWriteInvalidationTargets(messages, new Set());
    assert.deepEqual([...targets], []);
});

test('ignores tool calls unrelated to bug/work-item writes', () => {
    const messages = [
        aiMessage('ai-1', [{ id: 'tc-1', name: 'codrive.requirement.search' }]),
        toolResult('tc-1', JSON.stringify({ list: [] })),
    ];
    const targets = collectLimenWriteInvalidationTargets(messages, new Set());
    assert.deepEqual([...targets], []);
});

test('only processes a given tool_call_id once across repeated scans', () => {
    const messages = [
        aiMessage('ai-1', [{ id: 'tc-1', name: 'codrive.bug.save' }]),
        toolResult('tc-1', JSON.stringify({ id: 'bug-1' })),
    ];
    const processed = new Set<string>();
    const first = collectLimenWriteInvalidationTargets(messages, processed);
    assert.deepEqual([...first].sort(), ['bugs', 'workbench']);
    const second = collectLimenWriteInvalidationTargets(messages, processed);
    assert.deepEqual([...second], []);
});

test('flags both targets when a round creates a bug and a work item', () => {
    const messages = [
        aiMessage('ai-1', [
            { id: 'tc-1', name: 'codrive.bug.save' },
            { id: 'tc-2', name: 'codrive.work_item.save' },
        ]),
        toolResult('tc-1', JSON.stringify({ id: 'bug-1' })),
        toolResult('tc-2', JSON.stringify({ id: 'wi-1' })),
    ];
    const targets = collectLimenWriteInvalidationTargets(messages, new Set());
    assert.deepEqual(
        [...targets].sort(),
        ['bugs', 'requirement-detail', 'requirements', 'work-items', 'workbench'],
    );
});

// ---- BUG-1881：受影响需求的"动态"时间线也要标记出来 ----

function aiMessageWithArgs(id: string, toolCalls: Array<{ id: string; name: string; args?: Record<string, unknown> }>) {
    return { id, type: 'ai', content: '', tool_calls: toolCalls } as never;
}

test('collects a requirement:id activity refresh key from codrive.bug.save args', () => {
    const messages = [
        aiMessageWithArgs('ai-1', [{ id: 'tc-1', name: 'codrive.bug.save', args: { requirement_id: 'req-1' } }]),
        toolResult('tc-1', JSON.stringify({ id: 'bug-1' })),
    ];
    const activityRefreshKeys = new Set<string>();
    collectLimenWriteInvalidationTargets(messages, new Set(), activityRefreshKeys);
    assert.deepEqual([...activityRefreshKeys], ['requirement:req-1']);
});

test('collects a requirement:id activity refresh key from codrive.node.assign args', () => {
    const messages = [
        aiMessageWithArgs('ai-1', [{
            id: 'tc-1',
            name: 'codrive.node.assign',
            args: { requirement_id: 'req-2', node_id: 'n-1', assignee_user_id: 'u-1' },
        }]),
        toolResult('tc-1', JSON.stringify({ requirement_id: 'req-2' })),
    ];
    const activityRefreshKeys = new Set<string>();
    collectLimenWriteInvalidationTargets(messages, new Set(), activityRefreshKeys);
    assert.deepEqual([...activityRefreshKeys], ['requirement:req-2']);
});

test('collects requirement:id activity refresh keys from node.transition/stage.advance/gate.pass args', () => {
    const messages = [
        aiMessageWithArgs('ai-1', [
            { id: 'tc-1', name: 'codrive.node.transition', args: { requirement_id: 'req-3', node_id: 'n-1' } },
            { id: 'tc-2', name: 'codrive.stage.advance', args: { requirement_id: 'req-4' } },
            { id: 'tc-3', name: 'codrive.gate.pass', args: { requirement_id: 'req-5', node_id: 'n-2' } },
        ]),
        toolResult('tc-1', JSON.stringify({ ok: true })),
        toolResult('tc-2', JSON.stringify({ ok: true })),
        toolResult('tc-3', JSON.stringify({ ok: true })),
    ];
    const activityRefreshKeys = new Set<string>();
    collectLimenWriteInvalidationTargets(messages, new Set(), activityRefreshKeys);
    assert.deepEqual([...activityRefreshKeys].sort(), ['requirement:req-3', 'requirement:req-4', 'requirement:req-5']);
});

// BUG-1881 二次修复的口径由 REQ-2847 继承：旧的 codrive.comment.save 已下线，
// 动态区改用 codrive.activity.save，入参也从 entity_type/entity_id 换成 object_type/object_id。
// 这两个用例原本还在测已下线的旧工具、且一直是红的——因为 codrive-agent 目录下的
// node:test 文件没有被任何 npm 脚本纳入，红了也没人看见（已在盘查记录里单独列为待收口项）。
test('collects an activity refresh key from codrive.activity.save using object_type/object_id', () => {
    const messages = [
        aiMessageWithArgs('ai-1', [
            { id: 'tc-1', name: 'codrive.activity.save', args: { item_type: 'comment', object_type: 'requirement', object_id: 'req-8', content: 'hi' } },
            { id: 'tc-2', name: 'codrive.activity.save', args: { item_type: 'comment', object_type: 'bug', object_id: 'bug-9', content: 'hi' } },
        ]),
        toolResult('tc-1', JSON.stringify({ ok: true })),
        toolResult('tc-2', JSON.stringify({ ok: true })),
    ];
    const activityRefreshKeys = new Set<string>();
    collectLimenWriteInvalidationTargets(messages, new Set(), activityRefreshKeys);
    assert.deepEqual(
        [...activityRefreshKeys].sort(),
        [ACTIVITY_REFRESH_ALL_KEY, 'bug:bug-9', 'requirement:req-8'].sort(),
    );
});

test('does not collect an activity refresh key for codrive.work_item.save updates that omit requirement_id (known narrow scope)', () => {
    const messages = [
        aiMessageWithArgs('ai-1', [{ id: 'tc-1', name: 'codrive.work_item.save', args: { id: 'wi-1', status: 'completed' } }]),
        toolResult('tc-1', JSON.stringify({ id: 'wi-1' })),
    ];
    const activityRefreshKeys = new Set<string>();
    collectLimenWriteInvalidationTargets(messages, new Set(), activityRefreshKeys);
    assert.deepEqual([...activityRefreshKeys], []);
});

test('does not collect an activity refresh key for a failed or unconfirmed write', () => {
    const messages = [
        aiMessageWithArgs('ai-1', [
            { id: 'tc-1', name: 'codrive.stage.advance', args: { requirement_id: 'req-6' } },
            { id: 'tc-2', name: 'codrive.stage.advance', args: { requirement_id: 'req-7' } },
        ]),
        toolResult('tc-1', 'boom', 'error'),
        toolResult('tc-2', CONFIRM_REQUIRED_ENVELOPE),
    ];
    const activityRefreshKeys = new Set<string>();
    collectLimenWriteInvalidationTargets(messages, new Set(), activityRefreshKeys);
    assert.deepEqual([...activityRefreshKeys], []);
});

// ---- T73（BUG a7d6e5c5）：limen 下发的是重命名后的真名，不是点号名 ----
// 下面这些工具名是 2026-08-25 在 test 环境 BUG 列表页钩住 limen SSE 流抓到的原文，
// 不是照着 describe 猜的。此前全套单测只用点号名，才让"匹配不上"这个线上死穴一路绿灯。

test('normalizeLimenToolName strips the limen mcp prefix and canonicalizes separators', () => {
    assert.equal(
        normalizeLimenToolName('mcp__codriver_agent_mcp__codrive_bug_save'),
        'codrive_bug_save',
    );
    // 点号名（代码里的写法）与无前缀下划线名都要归一到同一个规范形式
    assert.equal(normalizeLimenToolName('codrive.bug.save'), 'codrive_bug_save');
    assert.equal(normalizeLimenToolName('codrive_bug_save'), 'codrive_bug_save');
    // 段内自带下划线的工具名不能被拆坏
    assert.equal(
        normalizeLimenToolName('mcp__codriver_agent_mcp__codrive_bug_batch_create'),
        'codrive_bug_batch_create',
    );
    assert.equal(normalizeLimenToolName('codrive.bug.batch_create'), 'codrive_bug_batch_create');
    // server_key 不写死：换一个 server_key 也要照样剥掉
    assert.equal(normalizeLimenToolName('mcp__other_server__codrive_bug_save'), 'codrive_bug_save');
    // 非 mcp 工具原样通过（ask_user_input / bash / read_file 这类）
    assert.equal(normalizeLimenToolName('ask_user_input'), 'ask_user_input');
});

test('flags bugs target for the real limen tool name of codrive.bug.save', () => {
    const messages = [
        aiMessage('ai-1', [{ id: 'tc-1', name: 'mcp__codriver_agent_mcp__codrive_bug_save' }]),
        toolResult('tc-1', JSON.stringify({ id: 'bug-1', bug_no: 'BUG-1' })),
    ];
    const targets = collectLimenWriteInvalidationTargets(messages, new Set());
    assert.deepEqual([...targets].sort(), ['bugs', 'workbench']);
});

test('flags detail and projects for the real limen tool name of codrive.lark_chat.save', () => {
    const messages = [
        aiMessage('ai-1', [{ id: 'tc-1', name: 'mcp__codriver_agent_mcp__codrive_lark_chat_save' }]),
        toolResult('tc-1', JSON.stringify({ chat_id: 'oc_1' })),
    ];
    const targets = collectLimenWriteInvalidationTargets(messages, new Set());
    assert.deepEqual([...targets].sort(), ['projects', 'requirement-detail']);
});

// T75：工作项状态变化也会改需求列表里的进度/阶段列，手动路径的 useUpdateTaskStatusMutation
// 同样会 invalidate 需求集合，所以这里从只收 work-items 改成两个目标都收。
test('flags work-items and requirements targets for the real limen tool name of codrive.work_item.save', () => {
    const messages = [
        aiMessage('ai-1', [{ id: 'tc-1', name: 'mcp__codriver_agent_mcp__codrive_work_item_save' }]),
        toolResult('tc-1', JSON.stringify({ id: 'wi-1' })),
    ];
    const targets = collectLimenWriteInvalidationTargets(messages, new Set());
    assert.deepEqual([...targets].sort(), ['requirement-detail', 'requirements', 'work-items', 'workbench']);
});

test('collects activity refresh keys from the real limen tool names', () => {
    const messages = [
        aiMessageWithArgs('ai-1', [
            {
                id: 'tc-1',
                name: 'mcp__codriver_agent_mcp__codrive_activity_save',
                args: { item_type: 'comment', object_type: 'bug', object_id: 'bug-9', content: 'hi' },
            },
            {
                id: 'tc-2',
                name: 'mcp__codriver_agent_mcp__codrive_bug_save',
                args: { requirement_id: 'req-7', title: 't' },
            },
        ]),
        toolResult('tc-1', JSON.stringify({ ok: true })),
        toolResult('tc-2', JSON.stringify({ ok: true })),
    ];
    const activityRefreshKeys = new Set<string>();
    collectLimenWriteInvalidationTargets(messages, new Set(), activityRefreshKeys);
    assert.deepEqual(
        [...activityRefreshKeys].sort(),
        [ACTIVITY_REFRESH_ALL_KEY, 'bug:bug-9', 'requirement:req-7'].sort(),
    );
});

test('a confirm-required result under the real limen tool name still does not count as a write', () => {
    const messages = [
        aiMessage('ai-1', [{ id: 'tc-1', name: 'mcp__codriver_agent_mcp__codrive_bug_save' }]),
        toolResult('tc-1', CONFIRM_REQUIRED_ENVELOPE, 'error'),
    ];
    const targets = collectLimenWriteInvalidationTargets(messages, new Set());
    assert.deepEqual([...targets], []);
});

// ——— T75：需求/项目列表刷新目标（此前这张表根本没有这两个目标，Abee 建需求后列表要手动点一下）———

// T124：requirement.save 的成员/角色组变更会激活节点并自动生成工作项（加 QC 自动建测试
// 任务），任务区吃 ['work-items'] 前缀——此前不在目标里，实测新任务要关页重开才可见。
test('flags requirements target for the real limen tool name of codrive.requirement.save', () => {
    const messages = [
        aiMessage('ai-1', [{ id: 'tc-1', name: 'mcp__codriver_agent_mcp__codrive_requirement_save' }]),
        toolResult('tc-1', JSON.stringify({ id: 'req-1', requirement_no: 'REQ-1' })),
    ];
    const targets = collectLimenWriteInvalidationTargets(messages, new Set());
    assert.deepEqual([...targets].sort(), ['requirement-detail', 'requirements', 'work-items', 'workbench']);
});

test('flags detail and workbench for the real limen tool name of codrive.review.act', () => {
    const messages = [
        aiMessage('ai-1', [{ id: 'tc-1', name: 'mcp__codriver_agent_mcp__codrive_review_act' }]),
        toolResult('tc-1', JSON.stringify({ review_id: 'r-1', status: 'confirmed' })),
    ];
    const targets = collectLimenWriteInvalidationTargets(messages, new Set());
    assert.deepEqual([...targets].sort(), ['requirement-detail', 'workbench']);
});

test('flags work-items and requirements targets for codrive.work_item.delete', () => {
    const messages = [
        aiMessage('ai-1', [{ id: 'tc-1', name: 'mcp__codriver_agent_mcp__codrive_work_item_delete' }]),
        toolResult('tc-1', JSON.stringify({ ok: true })),
    ];
    const targets = collectLimenWriteInvalidationTargets(messages, new Set());
    assert.deepEqual([...targets].sort(), ['requirement-detail', 'requirements', 'work-items', 'workbench']);
});

test('flags projects target for codrive.project.save and both targets for project.requirements.link', () => {
    const saveTargets = collectLimenWriteInvalidationTargets([
        aiMessage('ai-1', [{ id: 'tc-1', name: 'mcp__codriver_agent_mcp__codrive_project_save' }]),
        toolResult('tc-1', JSON.stringify({ id: 'proj-1' })),
    ], new Set());
    assert.deepEqual([...saveTargets], ['projects']);

    const linkTargets = collectLimenWriteInvalidationTargets([
        aiMessage('ai-2', [{ id: 'tc-2', name: 'mcp__codriver_agent_mcp__codrive_project_requirements_link' }]),
        toolResult('tc-2', JSON.stringify({ linked: 3 })),
    ], new Set());
    assert.deepEqual([...linkTargets].sort(), ['projects', 'requirement-detail', 'requirements']);
});

test('flags requirements target for node/stage/gate progression tools', () => {
    for (const name of [
        'mcp__codriver_agent_mcp__codrive_node_transition',
        'mcp__codriver_agent_mcp__codrive_stage_advance',
        'mcp__codriver_agent_mcp__codrive_gate_pass',
    ]) {
        const targets = collectLimenWriteInvalidationTargets([
            aiMessage('ai-1', [{ id: 'tc-1', name }]),
            toolResult('tc-1', JSON.stringify({ ok: true })),
        ], new Set());
        assert.deepEqual([...targets].sort(), ['requirement-detail', 'requirements', 'work-items', 'workbench'], name);
    }
});

test('the dotted requirement tool name still hits the same entry (backward compatible)', () => {
    const targets = collectLimenWriteInvalidationTargets([
        aiMessage('ai-1', [{ id: 'tc-1', name: 'codrive.requirement.save' }]),
        toolResult('tc-1', JSON.stringify({ id: 'req-1' })),
    ], new Set());
    assert.deepEqual([...targets].sort(), ['requirement-detail', 'requirements', 'work-items', 'workbench']);
});

test('a confirm-required requirement write still does not refresh the list', () => {
    const targets = collectLimenWriteInvalidationTargets([
        aiMessage('ai-1', [{ id: 'tc-1', name: 'mcp__codriver_agent_mcp__codrive_requirement_save' }]),
        toolResult('tc-1', CONFIRM_REQUIRED_ENVELOPE, 'error'),
    ], new Set());
    assert.deepEqual([...targets], []);
});

test('a read-only tool refreshes nothing', () => {
    const targets = collectLimenWriteInvalidationTargets([
        aiMessage('ai-1', [{ id: 'tc-1', name: 'mcp__codriver_agent_mcp__codrive_requirement_list' }]),
        toolResult('tc-1', JSON.stringify({ list: [] })),
    ], new Set());
    assert.deepEqual([...targets], []);
});

/**
 * F25 回归守卫。这里刻意**照抄 2026-08-31 test 上那条真实会话的主线程工具序列**
 * （threads/<id>/state 实测：20 条 Bug 全由 subagent 建成，主线程 `codrive_bug_save` 出现 0 次），
 * 而不是造一条"应该长这样"的消息——本文件 T73/BUG-1881 两轮都是单测绿、线上死，
 * 就是因为用例里的工具名是猜的。
 */
test('flags bug list targets for a subagent batch run where codrive.bug.save never appears in the main thread', () => {
    const messages = [
        aiMessage('ai-1', [{ id: 'tc-1', name: 'read_file' }]),
        toolResult('tc-1', 'SKILL.md ...'),
        aiMessage('ai-2', [{ id: 'tc-2', name: 'mcp__codriver_agent_mcp__codrive_bug_batch_grant' }]),
        toolResult('tc-2', JSON.stringify({ batch_token: 'abc', granted_rows: 20 })),
        aiMessage('ai-3', [{ id: 'tc-3', name: 'write_file' }]),
        toolResult('tc-3', 'ok'),
        aiMessage('ai-4', [{ id: 'tc-4', name: 'task_tool' }]),
        toolResult('tc-4', JSON.stringify({ results: [{ row_no: 1, status: 'success', bug_no: 'BUG-1' }] })),
    ];
    const targets = collectLimenWriteInvalidationTargets(messages, new Set());
    // 不刷 bugs 就是"建完 20 条列表纹丝不动"那个线上现象。
    assert.ok(targets.has('bugs'));
    assert.deepEqual([...targets].sort(), ['bugs', 'requirement-detail', 'requirements', 'work-items', 'workbench']);
});

test('flags requirement list targets for a subagent batch run (same dispatch tool)', () => {
    const messages = [
        aiMessage('ai-1', [{ id: 'tc-1', name: 'task_tool' }]),
        toolResult('tc-1', JSON.stringify({ results: [{ row_no: 1, status: 'success', requirement_no: 'REQ-1' }] })),
    ];
    const targets = collectLimenWriteInvalidationTargets(messages, new Set());
    assert.ok(targets.has('requirements'));
});

test('does not flag anything when the subagent dispatch itself fails', () => {
    const messages = [
        aiMessage('ai-1', [{ id: 'tc-1', name: 'task_tool' }]),
        toolResult('tc-1', 'dispatch failed', 'error'),
    ];
    const targets = collectLimenWriteInvalidationTargets(messages, new Set());
    assert.deepEqual([...targets], []);
});

/**
 * P-1 中断兜底守卫（2026-09-01 无人值守回归实测：7 次批量中断 4 次，约 57%）。
 *
 * 中断现场的消息形态就是这样：`task_tool` **有调用、没有配对的 tool 结果**，
 * 而 subagent 在服务端其实已经把数据建完了。修复前这里会 `continue` 掉、一条都不刷，
 * 用户既看到「内部错误」又看不到已建的数据。
 */
test('flags refresh targets when task_tool has no result yet (run interrupted)', () => {
    const messages = [
        aiMessage('ai-1', [{ id: 'tc-1', name: 'write_file' }]),
        toolResult('tc-1', 'ok'),
        aiMessage('ai-2', [{ id: 'tc-2', name: 'task_tool' }]),
        // 注意：这里**故意没有** tc-2 的 tool 结果消息 —— 这正是 interrupted 的样子
    ];
    const targets = collectLimenWriteInvalidationTargets(messages, new Set());
    assert.ok(targets.has('bugs'));
    assert.ok(targets.has('requirements'));
});

test('interrupted task_tool only triggers one refresh across repeated scans', () => {
    const messages = [
        aiMessage('ai-1', [{ id: 'tc-1', name: 'task_tool' }]),
    ];
    const processed = new Set<string>();
    const first = collectLimenWriteInvalidationTargets(messages, processed);
    assert.ok(first.has('bugs'));
    // 第二次扫描同一批消息：不应再次触发（否则消息流每更新一次就重取一轮）
    const second = collectLimenWriteInvalidationTargets(messages, processed);
    assert.deepEqual([...second], []);
});

test('a non-dispatch tool with no result still refreshes nothing', () => {
    const messages = [
        aiMessage('ai-1', [{ id: 'tc-1', name: 'codrive.bug.save' }]),
        // 无结果：普通写工具不能假设它成功了
    ];
    const targets = collectLimenWriteInvalidationTargets(messages, new Set());
    assert.deepEqual([...targets], []);
});


/**
 * REQ-2847 发布后回归：Abee 实际传的 object_id 是**编号**（实测 `REQ-2382`），
 * 而 activityApi 的 queryKey 用稳定 UUID，精确键必然打不中。
 * 所以只要动态区写成功，就必须额外发一个整组刷新标记。
 */
test('emits the refresh-all marker when codrive.activity.save succeeds with a number object_id', () => {
    const messages = [
        aiMessageWithArgs('ai-1', [{
            id: 'tc-1',
            name: 'mcp__codriver_agent_mcp__codrive_activity_save',
            args: { item_type: 'comment', object_type: 'requirement', object_id: 'REQ-2382', content: 'x' },
        }]),
        toolResult('tc-1', JSON.stringify({ id: 'act-1' })),
    ];
    const activityRefreshKeys = new Set<string>();
    collectLimenWriteInvalidationTargets(messages, new Set(), activityRefreshKeys);
    assert.ok(activityRefreshKeys.has(ACTIVITY_REFRESH_ALL_KEY));
});

test('still emits the precise key alongside the marker when object_id is a stable id', () => {
    const messages = [
        aiMessageWithArgs('ai-1', [{
            id: 'tc-1',
            name: 'codrive.activity.save',
            args: { item_type: 'comment', object_type: 'requirement', object_id: 'req-uuid-1', content: 'x' },
        }]),
        toolResult('tc-1', JSON.stringify({ id: 'act-1' })),
    ];
    const activityRefreshKeys = new Set<string>();
    collectLimenWriteInvalidationTargets(messages, new Set(), activityRefreshKeys);
    assert.deepEqual([...activityRefreshKeys].sort(), [ACTIVITY_REFRESH_ALL_KEY, 'requirement:req-uuid-1'].sort());
});

// 回复只带 parent_item_id，取不出对象——正是整组刷新兜底存在的意义。
test('emits the refresh-all marker for a reply that carries no object_id at all', () => {
    const messages = [
        aiMessageWithArgs('ai-1', [{
            id: 'tc-1',
            name: 'codrive.activity.save',
            args: { item_type: 'reply', parent_item_id: 'item-1', content: 'x' },
        }]),
        toolResult('tc-1', JSON.stringify({ id: 'act-2' })),
    ];
    const activityRefreshKeys = new Set<string>();
    collectLimenWriteInvalidationTargets(messages, new Set(), activityRefreshKeys);
    assert.deepEqual([...activityRefreshKeys], [ACTIVITY_REFRESH_ALL_KEY]);
});

// 非动态区写操作不该被这道兜底带上，否则每次建 Bug 都白刷一遍动态区。
test('does not emit the refresh-all marker for non-activity writes', () => {
    const messages = [
        aiMessageWithArgs('ai-1', [{ id: 'tc-1', name: 'codrive.bug.save', args: { title: 'b' } }]),
        toolResult('tc-1', JSON.stringify({ id: 'bug-9' })),
    ];
    const activityRefreshKeys = new Set<string>();
    collectLimenWriteInvalidationTargets(messages, new Set(), activityRefreshKeys);
    assert.ok(!activityRefreshKeys.has(ACTIVITY_REFRESH_ALL_KEY));
});
