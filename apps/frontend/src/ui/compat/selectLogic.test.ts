import assert from 'node:assert/strict';
import test from 'node:test';
import {
    createAsyncSearchController,
    filterSelectOptions,
    findNextEnabledOptionIndex,
    groupNormalizedOptions,
    mergeSelectOptions,
    normalizeMultiSelectValue,
    normalizeSelectData,
    toggleMultiSelectValue,
    type NormalizedSelectOption,
} from './selectLogic.ts';

test('normalizeSelectData normalizes strings, objects, groups and deduplicates values', () => {
    const result = normalizeSelectData([
        'alpha',
        { value: 'beta', label: 'Beta Label', disabled: true },
        { value: 'alpha', label: 'Duplicate Alpha' },
        {
            group: 'Team',
            items: ['gamma', { value: 'beta', label: 'Dup Beta' }, { value: 'delta' }],
        },
    ]);

    assert.deepEqual(result, [
        { value: 'alpha', label: 'alpha', group: undefined },
        { value: 'beta', label: 'Beta Label', disabled: true, group: undefined },
        { value: 'gamma', label: 'gamma', group: 'Team' },
        { value: 'delta', label: 'delta', group: 'Team' },
    ]);
});

test('groupNormalizedOptions preserves ungrouped runs and merges same-group entries', () => {
    const options = normalizeSelectData([
        'one',
        { group: 'G1', items: ['a', 'b'] },
        { group: 'G2', items: ['c'] },
    ]);
    const groups = groupNormalizedOptions(options);
    assert.equal(groups.length, 3);
    assert.equal(groups[0].group, undefined);
    assert.deepEqual(groups[0].items.map((i) => i.value), ['one']);
    assert.equal(groups[1].group, 'G1');
    assert.deepEqual(groups[1].items.map((i) => i.value), ['a', 'b']);
    assert.equal(groups[2].group, 'G2');
    assert.deepEqual(groups[2].items.map((i) => i.value), ['c']);
});

test('filterSelectOptions matches label or value case-insensitively and supports custom filter', () => {
    const options = normalizeSelectData([
        { value: 'u1', label: 'Alice Smith' },
        { value: 'u2', label: 'Bob Chen' },
        { value: 'admin_01', label: 'Root' },
    ]);

    assert.deepEqual(
        filterSelectOptions(options, '  alice ').map((o) => o.value),
        ['u1'],
    );
    assert.deepEqual(
        filterSelectOptions(options, 'ADMIN').map((o) => o.value),
        ['admin_01'],
    );
    assert.equal(filterSelectOptions(options, '').length, 3);

    const custom = filterSelectOptions(
        options,
        'x',
        ({ options: list }: { options: NormalizedSelectOption[]; search: string }) =>
            list.filter((o) => o.value === 'u2'),
    );
    assert.deepEqual(custom.map((o) => o.value), ['u2']);

    const itemFilter = filterSelectOptions(
        options,
        'bob',
        (search, option) => option.label.toLowerCase().includes(search.toLowerCase()),
    );
    assert.deepEqual(itemFilter.map((o) => o.value), ['u2']);
});

test('normalizeMultiSelectValue and toggleMultiSelectValue enforce deduplication and maxValues', () => {
    assert.deepEqual(normalizeMultiSelectValue(undefined), []);
    assert.deepEqual(normalizeMultiSelectValue(['a', '', 'b', 'a']), ['a', 'b']);

    assert.deepEqual(toggleMultiSelectValue(['a', 'b'], 'b'), ['a']);
    assert.deepEqual(toggleMultiSelectValue(['a'], 'b', 2), ['a', 'b']);
    // At maxValues, adding a new item is ignored while removing an existing item still works
    assert.deepEqual(toggleMultiSelectValue(['a', 'b'], 'c', 2), ['a', 'b']);
    assert.deepEqual(toggleMultiSelectValue(['a', 'b'], 'a', 2), ['b']);
});

test('mergeSelectOptions preserves selected echo options and updates matching labels', () => {
    const initial = normalizeSelectData([
        { value: '1', label: 'Initial One' },
        { value: '2', label: 'Selected Two' },
    ]);
    const fetched = normalizeSelectData([
        { value: '1', label: 'Fresh One' },
        { value: '3', label: 'Fetched Three' },
    ]);
    const merged = mergeSelectOptions(initial, fetched);
    assert.deepEqual(
        merged.map((o) => [o.value, o.label]),
        [
            ['1', 'Fresh One'],
            ['2', 'Selected Two'],
            ['3', 'Fetched Three'],
        ],
    );
});

test('findNextEnabledOptionIndex skips disabled items and wraps around', () => {
    const options = normalizeSelectData([
        { value: 'a', disabled: true },
        { value: 'b' },
        { value: 'c', disabled: true },
        { value: 'd' },
    ]);

    assert.equal(findNextEnabledOptionIndex(options, -1, 1), 1);
    assert.equal(findNextEnabledOptionIndex(options, 1, 1), 3);
    assert.equal(findNextEnabledOptionIndex(options, 3, 1), 1);
    assert.equal(findNextEnabledOptionIndex(options, 1, -1), 3);
    assert.equal(
        findNextEnabledOptionIndex(options, 0, 1, () => true),
        -1,
    );
});

test('createAsyncSearchController aborts superseded requests and rejects stale responses', () => {
    const ctrl = createAsyncSearchController();

    const first = ctrl.begin();
    assert.equal(first.isCurrent(), true);
    assert.equal(first.signal.aborted, false);

    const second = ctrl.begin();
    assert.equal(first.isCurrent(), false);
    assert.equal(first.signal.aborted, true);
    assert.equal(second.isCurrent(), true);
    assert.equal(second.signal.aborted, false);

    ctrl.cancel();
    assert.equal(second.isCurrent(), false);
    assert.equal(second.signal.aborted, true);
});
