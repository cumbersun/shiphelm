import assert from 'node:assert/strict';
import test from 'node:test';
import { filterCascaderOptions, filterCascaderPaths, resolveCascaderNavigation } from './cascaderSearch';

const options = [
    {
        value: 'business-root',
        label: '业务中心',
        children: [
            { value: 'business-0010', label: '业务线0010' },
            { value: 'business-0009', label: '业务线0009' },
        ],
    },
    { value: 'project-support', label: 'Project Support' },
];

test('filters cascader options locally and preserves the matching ancestor path', () => {
    assert.deepEqual(filterCascaderOptions(options, '0010'), [{
        value: 'business-root',
        label: '业务中心',
        children: [{ value: 'business-0010', label: '业务线0010' }],
    }]);
});

test('matches labels case-insensitively and returns all options for an empty keyword', () => {
    assert.deepEqual(filterCascaderOptions(options, 'PROJECT'), [
        { value: 'project-support', label: 'Project Support' },
    ]);
    assert.equal(filterCascaderOptions(options, '  '), options);
});

test('path search combines ancestor words and child words without losing hierarchy', () => {
    const result = filterCascaderPaths(options, '业务中心 0010');
    assert.deepEqual(result[0].children?.map(option => option.value), ['business-0010']);
    assert.equal(filterCascaderPaths(options, '业务中心')[0], options[0]);
    assert.equal(filterCascaderPaths(options, '  '), options);
    assert.deepEqual(filterCascaderPaths(options, '[.*]'), []);
});

test('navigation rebinds to filtered branches, stops at forks and never expands disabled nodes', () => {
    const filtered = filterCascaderPaths(options, '0010');
    const path = resolveCascaderNavigation(filtered, ['project-support'], true);
    assert.deepEqual(path.map(option => option.value), ['business-root']);
    assert.deepEqual(path[0].children?.map(option => option.value), ['business-0010']);
    assert.deepEqual(resolveCascaderNavigation(options, [], true), []);
    assert.deepEqual(resolveCascaderNavigation([{ ...options[0], disabled: true }], [], true), []);
});
