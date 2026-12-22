import assert from 'node:assert/strict';
import test from 'node:test';

// node:test 跑的是纯 node 环境，没有 window/CustomEvent；被测代码要往全局派事件
// （分组列表只认事件），所以先补一个最小实现，再导入被测模块。
const globalWithDom = globalThis as unknown as {
    window?: { dispatchEvent: (event: { type: string }) => boolean };
    CustomEvent?: unknown;
};
if (!globalWithDom.window) {
    globalWithDom.window = { dispatchEvent: () => true };
}
if (!globalWithDom.CustomEvent) {
    globalWithDom.CustomEvent = class {
        readonly type: string;
        constructor(type: string) { this.type = type; }
    };
}

const { applyLimenWriteInvalidation } = await import('./limenWriteInvalidationRunner');
type LimenWriteInvalidationTarget = import('./limenActionResultInvalidation').LimenWriteInvalidationTarget;

/**
 * T77：这层的价值就是断言"到底刷没刷对 key"。
 * T68/BUG-1881 两轮修复都栽在"单测绿、线上死"，所以这里记录的是真实传给
 * invalidateQueries 的 queryKey，而不是断言函数被调过。
 */
function fakeQueryClient() {
    const keys: string[][] = [];
    const events: string[] = [];
    const client = {
        invalidateQueries(filters: { queryKey: unknown[] }) {
            keys.push(filters.queryKey.map((k) => String(k)));
            return Promise.resolve();
        },
    };
    // bugApi / requirementApi 的集合失效函数会 dispatch 全局事件，这里一并记录，
    // 因为分组列表只认事件、认不了 invalidateQueries。
    const win = globalWithDom.window!;
    const originalDispatch = win.dispatchEvent;
    win.dispatchEvent = (event: { type: string }) => {
        events.push(event.type);
        return true;
    };
    return {
        client,
        keys,
        events,
        restore: () => { win.dispatchEvent = originalDispatch; },
    };
}

function run(targets: LimenWriteInvalidationTarget[]) {
    const fake = fakeQueryClient();
    try {
        applyLimenWriteInvalidation(fake.client as never, new Set(targets));
    } finally {
        fake.restore();
    }
    return { keys: fake.keys.map((k) => k.join('/')), events: fake.events };
}

test('requirement-detail invalidates the whole ["requirement"] prefix (nodes/cards/documents/artifacts)', () => {
    const { keys } = run(['requirement-detail']);
    assert.ok(keys.includes('requirement'), `expected bare ["requirement"] prefix, got ${keys.join(', ')}`);
});

test('requirement-detail does NOT narrow to a single requirement id', () => {
    // 窄化就会漏：work_item.save 更新已有工作项时压根不传 requirement_id。
    const { keys } = run(['requirement-detail']);
    assert.ok(
        keys.every((k) => k === 'requirement' || !k.startsWith('requirement/')),
        `expected no id-scoped requirement key, got ${keys.join(', ')}`,
    );
});

test('work-items invalidates both the plural list key and the singular detail key', () => {
    const { keys } = run(['work-items']);
    assert.ok(keys.includes('work-items'), 'missing ["work-items"]');
    assert.ok(keys.includes('work-item'), 'missing ["work-item"] (execution page / detail drawer)');
});

test('bugs invalidates the bug detail key on top of the collection keys', () => {
    const { keys } = run(['bugs']);
    assert.ok(keys.includes('bugs'), 'missing ["bugs"]');
    assert.ok(keys.includes('bug-detail'), 'missing ["bug-detail"] — AI path has no response body to setQueryData with');
});

test('bugs still dispatches the grouped-list refresh event', () => {
    const { events } = run(['bugs']);
    assert.ok(events.includes('aicp:bug-list-refresh'), `expected bug list event, got ${events.join(', ')}`);
});

test('workbench invalidates the ["workbench"] prefix, which ["work-items"] cannot reach', () => {
    const { keys } = run(['workbench']);
    assert.ok(keys.includes('workbench'), 'missing ["workbench"] (list + counts live under it)');
    assert.ok(keys.includes('workbench-my-requirements'), 'missing ["workbench-my-requirements"]');
});

test('requirements reuses the manual-path collection invalidation and its event', () => {
    const { keys, events } = run(['requirements']);
    assert.ok(keys.includes('requirements'), 'missing ["requirements"]');
    assert.ok(keys.includes('my-node-calendar'), 'missing ["my-node-calendar"]');
    assert.ok(events.includes('aicp:list-refresh'), `expected list refresh event, got ${events.join(', ')}`);
});

test('projects covers the project detail sub-keys, not just the list', () => {
    const { keys, events } = run(['projects']);
    assert.ok(keys.includes('projects'), 'missing ["projects"]');
    for (const k of ['project-detail', 'project-members', 'project-related-requirements', 'project-risks']) {
        assert.ok(keys.includes(k), `missing ["${k}"]`);
    }
    assert.ok(events.includes('aicp:project-list-refresh'), 'missing project list refresh event');
});

test('an empty target set touches nothing', () => {
    const { keys, events } = run([]);
    assert.deepEqual(keys, []);
    assert.deepEqual(events, []);
});

test('unrelated targets do not leak into each other', () => {
    const { keys } = run(['workbench']);
    assert.ok(!keys.includes('bugs'), 'workbench must not invalidate bugs');
    assert.ok(!keys.includes('requirement'), 'workbench must not invalidate requirement detail');
});
