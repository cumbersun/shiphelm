import assert from 'node:assert/strict';
import test from 'node:test';
import type { Message } from '@langchain/langgraph-sdk';
import { buildLimenTimeline, extractMessageText, resolveLimenTimelineSpacingClass } from './limenMessageAdapter';
import type { LimenTimelineItem } from './limenMessageAdapter';

function human(id: string, text: string): Message {
    return { id, type: 'human', content: text };
}

function aiText(id: string, text: string): Message {
    return { id, type: 'ai', content: text };
}

function aiToolCall(id: string, toolCallId: string, toolName: string): Message {
    return {
        id,
        type: 'ai',
        content: '',
        tool_calls: [{ id: toolCallId, name: toolName, args: {} }],
    } as unknown as Message;
}

function toolResult(toolCallId: string, content: string, status: 'success' | 'error' = 'success'): Message {
    return { id: `tool-${toolCallId}`, type: 'tool', tool_call_id: toolCallId, content, status } as unknown as Message;
}

test('extractMessageText 对 content-block 数组只取文本块（既有行为回归）', () => {
    const content = [
        { type: 'text', text: 'hello ' },
        { type: 'image_url', image_url: 'x' },
        { type: 'text', text: 'world' },
    ] as unknown as Message['content'];
    assert.equal(extractMessageText(content), 'hello world');
});

// ---- T64（QC 实测坐实）：模型文本里说"展示最近更新的 10 条"，entityList 却因为硬编码 ----
// ---- 上限只拿到一部分，EntityListBlock 的"展开全部（共 N 条）"就跟文字对不上。 ----

test('entityList 不应因为硬编码上限而少于模型文本里实际提及的实体数（10 条场景）', () => {
    const reqNos = Array.from({ length: 10 }, (_, i) => `REQ-${2000 + i}`);
    const toolItems = reqNos.map((no, i) => ({ id: `uuid-${i}`, title: `需求${i}`, requirement_no: no }));
    const messages: Message[] = [
        human('h1', '列出最近更新的 10 条需求'),
        aiToolCall('a1', 'tc1', 'codrive_requirement_list'),
        toolResult('tc1', JSON.stringify({ items: toolItems })),
        aiText('a2', `共 105 条，展示最近更新的 10 条：${reqNos.join('、')}`),
    ];
    const timeline = buildLimenTimeline(messages, false);
    const assistantItem = timeline.find((i) => i.type === 'assistant');
    assert.ok(assistantItem && assistantItem.type === 'assistant');
    // 模型文本里提到了全部 10 个编号，entityList 必须完整覆盖，不能被静默砍到 8。
    assert.equal(assistantItem.entityList?.length, 10, 'entityList 长度应等于文本中实际提及的实体数');
    const codes = new Set(assistantItem.entityList?.map((e) => e.subtitle));
    reqNos.forEach((no) => assert.ok(codes.has(no), `应包含 ${no}`));
});

// ---- T62.1（Jory 点名，P0）：一轮内非最后一条 assistant 文本折叠进 AgentThinkingBlock ----

test('一轮两条 assistant 文本、无工具调用：前一条折叠为叙述步骤，后一条保持可见气泡', () => {
    const messages: Message[] = [
        human('h1', '批量确认一下'),
        aiText('a1', '用户已确认，我用相同参数带上 confirm_token 重新提交。'),
        aiText('a2', 'Bug 已成功创建 ✅'),
    ];
    const timeline = buildLimenTimeline(messages, false);
    const assistantItems = timeline.filter((i) => i.type === 'assistant');
    assert.equal(assistantItems.length, 1, '只应剩一条可见 assistant 气泡（本轮最后一条）');
    assert.ok(assistantItems[0].type === 'assistant' && assistantItems[0].text === 'Bug 已成功创建 ✅');

    const thinkingItems = timeline.filter((i) => i.type === 'thinking');
    assert.equal(thinkingItems.length, 1, '应为叙述文本合成一个 thinking 块');
    const block = thinkingItems[0];
    assert.ok(block.type === 'thinking');
    assert.equal(block.thinking.steps.length, 1);
    assert.equal(block.thinking.steps[0].kind, 'thinking');
    assert.equal(block.thinking.steps[0].text, '用户已确认，我用相同参数带上 confirm_token 重新提交。');
});

test('本轮已有工具调用的 thinking 块时，叙述文本折进同一个块而不是另起一个', () => {
    const messages: Message[] = [
        human('h1', '帮我查一下'),
        aiToolCall('a1', 'tc1', 'codrive_bug_search'),
        toolResult('tc1', JSON.stringify({ items: [] })),
        aiText('a2', '没查到结果，我换个关键词再试一次。'),
        aiText('a3', '最终没有找到匹配的 Bug。'),
    ];
    const timeline = buildLimenTimeline(messages, false);
    const thinkingItems = timeline.filter((i) => i.type === 'thinking');
    assert.equal(thinkingItems.length, 1, '叙述步骤应并入本轮已有的 thinking 块，不新造一个');
    const block = thinkingItems[0];
    assert.ok(block.type === 'thinking');
    // 1 个工具步骤 + 1 个折叠进来的叙述步骤
    assert.equal(block.thinking.steps.length, 2);
    assert.equal(block.thinking.steps[0].kind, 'tool');
    assert.equal(block.thinking.steps[1].kind, 'thinking');
    assert.equal(block.thinking.steps[1].text, '没查到结果，我换个关键词再试一次。');

    const assistantItems = timeline.filter((i) => i.type === 'assistant');
    assert.equal(assistantItems.length, 1);
    assert.ok(assistantItems[0].type === 'assistant' && assistantItems[0].text === '最终没有找到匹配的 Bug。');
});

test('崩溃轮兜底：本轮只有一条中间文本、没有最终回答时不折叠，保持可见', () => {
    const messages: Message[] = [
        human('h1', '帮我建一条需求'),
        aiText('a1', '好的，我先确认一下需求归属的业务线。'),
        // run 在这里中断，没有后续消息
    ];
    const timeline = buildLimenTimeline(messages, false);
    const assistantItems = timeline.filter((i) => i.type === 'assistant');
    assert.equal(assistantItems.length, 1, '唯一一条中间文本不应被折叠，等价于当前的最终发言');
    assert.ok(assistantItems[0].type === 'assistant' && assistantItems[0].text === '好的，我先确认一下需求归属的业务线。');
    assert.equal(timeline.filter((i) => i.type === 'thinking').length, 0);
});

test('流式中途：正在生成的最后一条文本保持可见，之前的文本折叠', () => {
    const messages: Message[] = [
        human('h1', '继续'),
        aiText('a1', '第一步：先确认参数。'),
        aiText('a2', '正在生成中的最新内容'),
    ];
    const timeline = buildLimenTimeline(messages, true);
    const assistantItems = timeline.filter((i) => i.type === 'assistant');
    assert.equal(assistantItems.length, 1);
    assert.ok(assistantItems[0].type === 'assistant');
    assert.equal(assistantItems[0].text, '正在生成中的最新内容');
    assert.equal(assistantItems[0].streaming, true, '本轮最后一条在 isLoading 时应标记为 streaming');
});

test('空文本/纯空白 assistant 消息不产生气泡也不产生叙述步骤', () => {
    const messages: Message[] = [
        human('h1', 'hi'),
        aiText('a1', '   '),
        aiText('a2', '真正的回复'),
    ];
    const timeline = buildLimenTimeline(messages, false);
    const assistantItems = timeline.filter((i) => i.type === 'assistant');
    assert.equal(assistantItems.length, 1);
    assert.ok(assistantItems[0].type === 'assistant' && assistantItems[0].text === '真正的回复');
    assert.equal(timeline.filter((i) => i.type === 'thinking').length, 0, '空白文本不应折叠成叙述步骤');
});

test('携带 entityList 的中间文本不折叠，避免结构化信息丢失', () => {
    const toolItems = [{ id: 'uuid-1', title: '需求A', requirement_no: 'REQ-9001' }];
    const messages: Message[] = [
        human('h1', '查一下并总结'),
        aiToolCall('a1', 'tc1', 'codrive_requirement_list'),
        toolResult('tc1', JSON.stringify({ items: toolItems })),
        aiText('a2', '查到了 REQ-9001，我再整理一下格式。'),
        aiText('a3', '整理完成，供参考。'),
    ];
    const timeline = buildLimenTimeline(messages, false);
    const assistantItems = timeline.filter((i) => i.type === 'assistant');
    // a2 携带 entityList，不应被折叠；a3 是本轮最后一条，本来就可见。两条都应保留。
    assert.equal(assistantItems.length, 2, '带 entityList 的中间文本应保持可见，不能被折叠丢弃');
    assert.ok(assistantItems[0].type === 'assistant' && assistantItems[0].entityList?.length === 1);
});

test('T119b：requirement_node.search 的嵌套 requirement 引用形态也要取真需求 id/标题', () => {
    const nodeRows = [{
        id: 'node-uuid-9',
        node_code: 'V1',
        title: '需求验收',
        requirement: { id: 'req-uuid-9', name: '嵌套引用形态的需求标题' },
        requirement_no: 'REQ-2199',
    }];
    const messages: Message[] = [
        human('h1', '我的今日待办'),
        aiToolCall('a1', 'tc1', 'codrive_requirement_node_search'),
        toolResult('tc1', JSON.stringify({ items: nodeRows })),
        aiText('a2', '你的待办里有 REQ-2199 的需求验收节点。'),
    ];
    const timeline = buildLimenTimeline(messages, false);
    const assistant = timeline.find((i) => i.type === 'assistant');
    assert.ok(assistant?.type === 'assistant');
    const entity = assistant.entityList?.[0];
    assert.ok(entity, '应识别出需求实体');
    assert.equal(entity.id, 'req-uuid-9', '实体 id 必须取嵌套 requirement.id 而非节点 id');
    assert.equal(entity.title, '嵌套引用形态的需求标题');
    assert.equal(entity.routeKey, 'requirement_detail');
});

test('T119：节点/任务行带 requirement_no 时实体取 requirement_id，不拿子对象 id 冒充需求 id', () => {
    const nodeRows = [{
        id: 'node-uuid-1',
        title: '需求验收',
        requirement_id: 'req-uuid-1',
        requirement_no: 'REQ-2161',
        requirement_title: '测试批量创建需求-支持用户反馈意见导出功能',
    }];
    const messages: Message[] = [
        human('h1', '我的今日待办'),
        aiToolCall('a1', 'tc1', 'codrive_requirement_node_search'),
        toolResult('tc1', JSON.stringify({ items: nodeRows })),
        aiText('a2', '你的待办里有 REQ-2161 的需求验收节点。'),
    ];
    const timeline = buildLimenTimeline(messages, false);
    const assistant = timeline.find((i) => i.type === 'assistant');
    assert.ok(assistant?.type === 'assistant');
    const entity = assistant.entityList?.[0];
    assert.ok(entity, '应识别出需求实体');
    assert.equal(entity.id, 'req-uuid-1', '实体 id 必须是 requirement_id 而非节点 id');
    assert.equal(entity.title, '测试批量创建需求-支持用户反馈意见导出功能', '标题应取需求标题');
    assert.equal(entity.subtitle, 'REQ-2161');
    assert.equal(entity.routeKey, 'requirement_detail');
});

test('多轮之间互不影响：上一轮折叠不会波及下一轮的 thinking 块', () => {
    const messages: Message[] = [
        human('h1', '第一轮'),
        aiText('a1', '中间叙述1'),
        aiText('a2', '第一轮回答'),
        human('h2', '第二轮'),
        aiToolCall('a3', 'tc1', 'codrive_bug_search'),
        toolResult('tc1', JSON.stringify({ items: [] })),
        aiText('a4', '第二轮回答'),
    ];
    const timeline = buildLimenTimeline(messages, false);
    const thinkingItems = timeline.filter((i) => i.type === 'thinking');
    assert.equal(thinkingItems.length, 2, '两轮各自的 thinking 块应独立存在');
    const round1Block = thinkingItems[0];
    const round2Block = thinkingItems[1];
    assert.ok(round1Block.type === 'thinking' && round1Block.thinking.steps.length === 1);
    assert.equal(round1Block.thinking.steps[0].kind, 'thinking');
    assert.ok(round2Block.type === 'thinking' && round2Block.thinking.steps.length === 1);
    assert.equal(round2Block.thinking.steps[0].kind, 'tool', '第二轮的工具步骤不应被第一轮的叙述污染');
});

test('极端场景仍有防御性上限（不会无界增长）', () => {
    const reqNos = Array.from({ length: 80 }, (_, i) => `REQ-${3000 + i}`);
    const toolItems = reqNos.map((no, i) => ({ id: `uuid-${i}`, title: `需求${i}`, requirement_no: no }));
    const messages: Message[] = [
        human('h1', '列出所有需求'),
        aiToolCall('a1', 'tc1', 'codrive_requirement_list'),
        toolResult('tc1', JSON.stringify({ items: toolItems })),
        aiText('a2', `共 80 条：${reqNos.join('、')}`),
    ];
    const timeline = buildLimenTimeline(messages, false);
    const assistantItem = timeline.find((i) => i.type === 'assistant');
    assert.ok(assistantItem && assistantItem.type === 'assistant');
    assert.ok((assistantItem.entityList?.length ?? 0) <= 50, '极端场景应仍受防御性上限约束');
});

// ---- T89：连续工具执行块（"已完成 · N 个处理步骤"）堆叠时收紧间距 ----

function userItem(key: string): LimenTimelineItem {
    return { type: 'user', key, text: 'hi' };
}

function assistantItem(key: string): LimenTimelineItem {
    return { type: 'assistant', key, text: 'hi', streaming: false };
}

function thinkingItem(key: string): LimenTimelineItem {
    return {
        type: 'thinking',
        key,
        thinking: { runId: key, status: 'done', outcome: 'completed', steps: [], summary: '已完成 1 步' },
    };
}

// ---- T106（插队bug：截图批量建需求完全无响应）：模型空转吐空文本、又没调任何工具时， ----
// ---- 之前时间线一个元素都不新增，用户看到的是字面意义的"完全没反应"。 ----

test('buildLimenTimeline: 最后一条AI消息空文本且无工具调用、流已结束 → 渲染兜底提示', () => {
    const messages: Message[] = [human('h1', '按图里的条目批量创建需求'), aiText('a1', '')];
    const timeline = buildLimenTimeline(messages, false);
    const assistantItem = timeline.find((i) => i.type === 'assistant');
    assert.ok(assistantItem && assistantItem.type === 'assistant', '空响应必须兜底出一条assistant气泡，不能完全没反应');
    assert.match(assistantItem!.text, /重试|补充说明/);
});

test('buildLimenTimeline: 流仍在生成中（isLoading=true）的空文本不触发兜底，避免误判成"没反应"', () => {
    const messages: Message[] = [human('h1', '你好'), aiText('a1', '')];
    const timeline = buildLimenTimeline(messages, true);
    assert.equal(timeline.some((i) => i.type === 'assistant'), false, '流式生成中的空文本是正常中间态，不该提前报兜底');
});

test('buildLimenTimeline: 有工具调用的空文本走既有 thinking 渲染，不触发空响应兜底', () => {
    const messages: Message[] = [
        human('h1', '查一下这个需求'),
        aiToolCall('a1', 'tc1', 'codrive_requirement_context'),
        toolResult('tc1', JSON.stringify({ requirement: { id: 'r1' } })),
    ];
    const timeline = buildLimenTimeline(messages, false);
    assert.ok(timeline.some((i) => i.type === 'thinking'), '应该有thinking块记录工具调用');
    const assistantItem = timeline.find((i) => i.type === 'assistant');
    assert.equal(assistantItem, undefined, '有工具调用时不该额外冒出一条兜底文案');
});

test('buildLimenTimeline: 正常有内容的回复不受空响应兜底逻辑影响（既有行为回归）', () => {
    const messages: Message[] = [human('h1', '你好'), aiText('a1', '你好，有什么可以帮你的')];
    const timeline = buildLimenTimeline(messages, false);
    const assistantItem = timeline.find((i) => i.type === 'assistant');
    assert.ok(assistantItem && assistantItem.type === 'assistant');
    assert.equal(assistantItem!.text, '你好，有什么可以帮你的');
});

test('resolveLimenTimelineSpacingClass: 第一条（无前项）不加间距', () => {
    assert.equal(resolveLimenTimelineSpacingClass(null, userItem('a')), '');
});

test('resolveLimenTimelineSpacingClass: 连续两个 thinking 块使用 16px 间距', () => {
    assert.equal(resolveLimenTimelineSpacingClass(thinkingItem('a'), thinkingItem('b')), 'mt-4');
});

test('resolveLimenTimelineSpacingClass: thinking 与紧随其后的回复使用 16px 间距', () => {
    assert.equal(resolveLimenTimelineSpacingClass(thinkingItem('a'), assistantItem('b')), 'mt-4');
});

test('resolveLimenTimelineSpacingClass: assistant 到下一轮 user 使用 V5 的 24px 间距', () => {
    assert.equal(resolveLimenTimelineSpacingClass(assistantItem('a'), userItem('b')), 'mt-6');
});

test('resolveLimenTimelineSpacingClass: 其余普通消息组合统一使用 24px 间距', () => {
    assert.equal(resolveLimenTimelineSpacingClass(userItem('a'), thinkingItem('b')), 'mt-6');
    assert.equal(resolveLimenTimelineSpacingClass(userItem('a'), assistantItem('b')), 'mt-6');
    assert.equal(resolveLimenTimelineSpacingClass(assistantItem('a'), thinkingItem('b')), 'mt-6');
});

// 2026-09-20 pre 实测：limen 看完图后以 human 角色回注一条英文说明，被原样渲染成
// 右对齐的用户气泡（DOM 落在 flex w-full justify-end），还把沙箱路径暴露给用户。
// 它不是用户发言，不该进时间线。
test('view_media 回注的说明不当作用户消息渲染', () => {
    const items = buildLimenTimeline([
        human('h1', '这里有几条bug'),
        human('h2', "Here are the images you've viewed:\n- **/mnt/user-data/uploads/iShot_2026-08-27_09.53.34.png** (image/png)"),
        aiText('a1', '截图里有 5 条 Bug。'),
    ], false);
    const users = items.filter((i): i is Extract<LimenTimelineItem, { type: 'user' }> => i.type === 'user');
    assert.equal(users.length, 1);
    assert.equal(users[0].text, '这里有几条bug');
    assert.ok(!items.some((i) => i.type === 'user' && /Here are the images/.test(i.text)));
    assert.ok(!items.some((i) => i.type === 'user' && /mnt\/user-data/.test(i.text)));
});

// 弯引号变体（部分模型/平台会输出 U+2019）同样要收。
test('view_media 回注说明的弯引号变体也不渲染', () => {
    const items = buildLimenTimeline([
        human('h1', '看下这张图'),
        human('h2', 'Here are the images you’ve viewed:\n- **/mnt/user-data/uploads/a.png** (image/png)'),
    ], false);
    assert.equal(items.filter((i) => i.type === 'user').length, 1);
});

// 只按固定前缀匹配：用户自己真说了含 images 的话，必须照常显示，不能被吞掉。
test('用户自己说的含 images 的话不受影响', () => {
    const text = '帮我看看 Here are the images 这句话在页面哪里出现的';
    const items = buildLimenTimeline([human('h1', text)], false);
    const users = items.filter((i): i is Extract<LimenTimelineItem, { type: 'user' }> => i.type === 'user');
    assert.equal(users.length, 1);
    assert.equal(users[0].text, text);
});
