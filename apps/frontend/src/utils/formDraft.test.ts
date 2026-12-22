import assert from 'node:assert/strict';
import test from 'node:test';
import {
    FORM_DRAFT_MAX_AGE_MS,
    buildFormDraftKey,
    clearFormDraft,
    hasDraftChanges,
    isFormDraftEnvelope,
    pruneExpiredFormDrafts,
    readFormDraft,
    saveOrClearFormDraft,
    writeFormDraft,
} from './formDraft.js';

function installMemoryLocalStorage() {
    const store = new Map<string, string>();
    const localStorage = {
        get length() {
            return store.size;
        },
        key: (index: number) => [...store.keys()][index] ?? null,
        getItem: (key: string) => store.get(key) ?? null,
        setItem: (key: string, value: string) => void store.set(key, value),
        removeItem: (key: string) => void store.delete(key),
        clear: () => store.clear(),
    };
    (globalThis as { window?: unknown }).window = { localStorage };
    return store;
}

test('scope parts are normalized so unrelated contexts never share a key', () => {
    assert.equal(
        buildFormDraftKey('bug-create', ['space-1', 'req-9']),
        'aicp.form-draft.v1.bug-create.space-1.req-9',
    );
    assert.equal(
        buildFormDraftKey('bug-create', ['space-1', null]),
        'aicp.form-draft.v1.bug-create.space-1.none',
    );
    assert.notEqual(
        buildFormDraftKey('requirement-create', ['space-1']),
        buildFormDraftKey('requirement-create', ['space-2']),
    );
});

test('envelope validation rejects wrong version, stale and malformed records', () => {
    const now = 1_700_000_000_000;
    assert.equal(isFormDraftEnvelope({ v: 1, savedAt: now, values: { title: 'a' } }, now), true);
    assert.equal(isFormDraftEnvelope({ v: 2, savedAt: now, values: {} }, now), false);
    assert.equal(isFormDraftEnvelope({ v: 1, savedAt: now, values: null }, now), false);
    assert.equal(isFormDraftEnvelope({ v: 1, values: {} }, now), false);
    assert.equal(isFormDraftEnvelope(null, now), false);
    assert.equal(
        isFormDraftEnvelope({ v: 1, savedAt: now - FORM_DRAFT_MAX_AGE_MS - 1, values: {} }, now),
        false,
    );
});

test('round trips values and drops the record once it expires', () => {
    const store = installMemoryLocalStorage();
    const now = 1_700_000_000_000;
    const key = buildFormDraftKey('work-item-create', ['req-1', 'card-1', 'node-1']);

    writeFormDraft(key, { title: '联调接口' }, now);
    assert.deepEqual(readFormDraft<{ title: string }>(key, now), { title: '联调接口' });

    assert.equal(readFormDraft(key, now + FORM_DRAFT_MAX_AGE_MS + 1), null);
    assert.equal(store.has(key), false, '过期草稿读取时应被清掉，而不是留在 storage 里');
});

test('corrupted json is treated as no draft', () => {
    const store = installMemoryLocalStorage();
    const key = buildFormDraftKey('bug-create', ['space-1', 'none']);
    store.set(key, '{not json');
    assert.equal(readFormDraft(key), null);
});

test('saving null clears the draft instead of leaving an empty one behind', () => {
    const store = installMemoryLocalStorage();
    const now = 1_700_000_000_000;
    const key = buildFormDraftKey('requirement-create', ['space-1']);

    saveOrClearFormDraft(key, { title: '草稿' }, now);
    assert.equal(store.has(key), true);

    saveOrClearFormDraft(key, null, now);
    assert.equal(store.has(key), false);
});

test('prune removes expired drafts but keeps fresh ones and foreign keys', () => {
    const store = installMemoryLocalStorage();
    const now = 1_700_000_000_000;
    const freshKey = buildFormDraftKey('bug-create', ['space-1', 'none']);
    const staleKey = buildFormDraftKey('bug-create', ['space-2', 'none']);
    const brokenKey = buildFormDraftKey('bug-create', ['space-3', 'none']);

    writeFormDraft(freshKey, { title: 'fresh' }, now);
    writeFormDraft(staleKey, { title: 'stale' }, now - FORM_DRAFT_MAX_AGE_MS - 1);
    store.set(brokenKey, 'oops');
    store.set('aicp.advanced-entity.column-widths.v1.bug.space-1.default', '{}');

    pruneExpiredFormDrafts(now);

    assert.equal(store.has(freshKey), true);
    assert.equal(store.has(staleKey), false);
    assert.equal(store.has(brokenKey), false);
    assert.equal(
        store.has('aicp.advanced-entity.column-widths.v1.bug.space-1.default'),
        true,
        '只清理本命名空间下的 key',
    );
});

test('clear removes a single draft', () => {
    const store = installMemoryLocalStorage();
    const key = buildFormDraftKey('requirement-create', ['space-1']);
    writeFormDraft(key, { title: 'x' });
    clearFormDraft(key);
    assert.equal(store.has(key), false);
});

test('draft normalization ignores empty values and key order', () => {
    assert.equal(hasDraftChanges({ title: '', tags: [] }, {}), false);
    assert.equal(hasDraftChanges({ title: '  ' }, { title: undefined }), false);
    assert.equal(hasDraftChanges({ a: 1, b: 2 }, { b: 2, a: 1 }), false);
    assert.equal(hasDraftChanges({ title: 'x' }, {}), true);
    assert.equal(hasDraftChanges({ tags: ['fe'] }, { tags: [] }), true);
    assert.equal(
        hasDraftChanges({ severity: 'major', title: '' }, { severity: 'major' }),
        false,
        '只填了默认值不算填写过',
    );
});
