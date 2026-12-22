import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';
import {
    buildLimenThreadSearchMetadata,
    isLegacyAbeeThread,
    LIMEN_THREAD_PAGE_SIZE,
    mergeLimenThreadLists,
} from './useLimenThreads';

// hotfix/20260904-abee-assistant-isolation：历史列表与"接回上次会话"都靠这里拼出的
// metadata 在服务端过滤。两个方向都要守住：条件要传全（否则不隔离），空值不能传
// （否则筛出 0 条，表现为"历史全没了"）。

test('两个条件都有：同时下发 assistant_id 与 create_source', () => {
    // 主判据只有 create_source：assistant_id 会被 limen 在 run 时自动改写，不能当主键。
    assert.deepEqual(
        buildLimenThreadSearchMetadata({ assistantId: '5951b911', createSource: 'codrive-abee-floating' }),
        { create_source: 'codrive-abee-floating' },
    );
});

test('只有一个条件：只下发那一个，不补另一个的空值', () => {
    // 只给 assistantId、没有 createSource：主路不带任何条件（assistant_id 不进主查询）。
    assert.equal(buildLimenThreadSearchMetadata({ assistantId: '5951b911' }), undefined);
    assert.deepEqual(
        buildLimenThreadSearchMetadata({ createSource: 'codrive-abee-activity' }),
        { create_source: 'codrive-abee-activity' },
    );
});

test('空串 / 纯空白 / null / undefined 一律当没配，不进过滤条件', () => {
    assert.equal(buildLimenThreadSearchMetadata({ assistantId: '', createSource: '' }), undefined);
    assert.equal(buildLimenThreadSearchMetadata({ assistantId: '   ', createSource: '\t' }), undefined);
    assert.equal(buildLimenThreadSearchMetadata({ assistantId: null, createSource: undefined }), undefined);
    assert.equal(buildLimenThreadSearchMetadata({}), undefined);
    assert.equal(buildLimenThreadSearchMetadata(), undefined);
});

test('build-arg 未配置 assistant_id（空串）时，只按 create_source 筛，不把空串塞进去', () => {
    assert.deepEqual(
        buildLimenThreadSearchMetadata({ assistantId: '', createSource: 'codrive-abee-floating' }),
        { create_source: 'codrive-abee-floating' },
    );
});

test('条件值首尾空白被裁掉', () => {
    assert.deepEqual(
        buildLimenThreadSearchMetadata({ assistantId: ' 5951b911 ', createSource: ' codrive-abee-floating ' }),
        { create_source: 'codrive-abee-floating' },
    );
});

test('源码守卫：有条件才带 metadata，没条件的请求形状与改前一致；F26 的 enabled 仍保留', () => {
    const source = readFileSync(new URL('./useLimenThreads.ts', import.meta.url), 'utf8');
    assert.match(source, /export function useLimenThreads\(filter: LimenThreadFilter = \{\}, enabled = true\)/);
    assert.match(source, /const metadata = buildLimenThreadSearchMetadata\(filter\);/);
    // 有条件才带 metadata（没条件时请求形状与改前一致，只是 50 提成了具名常量）。
    assert.match(source, /metadata\s*\?\s*client\.threads\.search\(\{ limit: LIMEN_THREAD_PAGE_SIZE, metadata \}\)\s*:\s*client\.threads\.search\(\{ limit: LIMEN_THREAD_PAGE_SIZE \}\)/);
    // queryKey 必须把 legacy 也算进去，否则迁移期结束清空 Nacos 后仍会命中旧缓存。
    assert.match(source, /queryKey: \[[\s\S]{0,200}legacyIds\.join\(','\),\s*\]/);
    assert.match(source, /\n\s*enabled,\n/);
});

test('源码守卫：legacy 为空时不发第二路请求；旧路只按 assistant_id 查且失败不连累主列表', () => {
    const source = readFileSync(new URL('./useLimenThreads.ts', import.meta.url), 'utf8');
    // 空数组必须早返回：迁移期结束后清空 Nacos，多余请求要自动消失。
    assert.match(source, /if \(legacyIds\.length === 0\) return \(await primaryPromise\) as Thread\[\];/);
    // 旧会话身上没有 create_source（那是隔离 hotfix 才开始写的），带上就全筛掉了。
    assert.match(source, /metadata: \{ assistant_id: assistantId \}/);
    assert.doesNotMatch(source, /legacyIds\.map[\s\S]{0,400}create_source/);
    // 旧路失败只降级成"少几条历史"，不能让主列表跟着挂。
    assert.match(source, /\.catch\(\(error\) => \{[\s\S]{0,200}return \[\] as Thread\[\];/);
    // 结果必须过 source=abee 的二次过滤，否则把双向污染请回来。
    assert.match(source, /legacyLists\.flat\(\)\.filter\(isLegacyAbeeThread\)/);
});

// ---- 旧会话历史兼容（2026-09-07）：双查合并 ----

test('isLegacyAbeeThread 只认 source=abee，挡住同一旧助手下别的业务的会话', () => {
    assert.equal(isLegacyAbeeThread({ metadata: { source: 'abee' } } as never), true);
    // 旧 assistant_id 是和「Codriver-需求助手」共用的，不筛就等于把双向污染的 bug 请回来。
    assert.equal(isLegacyAbeeThread({ metadata: { source: 'requirement-assistant' } } as never), false);
    assert.equal(isLegacyAbeeThread({ metadata: {} } as never), false);
    assert.equal(isLegacyAbeeThread({ metadata: undefined } as never), false);
});

test('mergeLimenThreadLists 按 updated_at 倒序并按 thread_id 去重（新路优先）', () => {
    const thread = (id: string, updatedAt: string, tag: string) => ({
        thread_id: id,
        updated_at: updatedAt,
        metadata: { tag },
    }) as never;
    const merged = mergeLimenThreadLists(
        [thread('a', '2026-09-05T00:00:00Z', 'primary'), thread('dup', '2026-09-01T00:00:00Z', 'primary')],
        [thread('b', '2026-09-06T00:00:00Z', 'legacy'), thread('dup', '2026-09-09T00:00:00Z', 'legacy')],
    );
    assert.deepEqual(merged.map((t) => t.thread_id), ['b', 'a', 'dup']);
    // 同 id 保留新路那份：它的 metadata 更全（有 create_source）。
    assert.equal((merged[2].metadata as { tag: string }).tag, 'primary');
});

test('mergeLimenThreadLists 合并后再截断，保证列表长度对用户不变', () => {
    const many = (prefix: string, n: number) => Array.from({ length: n }, (_, i) => ({
        thread_id: `${prefix}-${i}`,
        updated_at: `2026-09-0${(i % 9) + 1}T00:00:00Z`,
        metadata: {},
    })) as never[];
    assert.equal(mergeLimenThreadLists(many('p', 40), many('l', 40)).length, LIMEN_THREAD_PAGE_SIZE);
});


// ---- 主判据换成 create_source（2026-09-07 实测：assistant_id 会被 limen 在 run 时改写）----

test('主判据是 create_source，assistant_id 绝不进主查询条件', () => {
    // 这条用例是防回退的：一旦有人把 assistant_id 加回主路，"老会话聊一句就从所有列表消失"
    // 那个空洞立刻复现（2026-09-07 test 实测复现过）。
    const md = buildLimenThreadSearchMetadata({
        assistantId: '5951b911-e602-4103-912a-db1f56669554',
        createSource: 'codrive-abee-floating',
    });
    assert.ok(md && !('assistant_id' in md), '主查询不得包含 assistant_id');
    assert.equal(md?.create_source, 'codrive-abee-floating');
});

test('源码守卫：主查询构造里没有 assistant_id', () => {
    const source = readFileSync(new URL('./useLimenThreads.ts', import.meta.url), 'utf8');
    const fn = source.slice(
        source.indexOf('export function buildLimenThreadSearchMetadata'),
        source.indexOf('export function useLimenThreads'),
    );
    assert.doesNotMatch(fn, /metadata\.assistant_id\s*=/);
});
