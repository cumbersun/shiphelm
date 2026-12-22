import assert from 'node:assert/strict';
import test from 'node:test';
import { buildAcceptorOptions, rememberAcceptorOption, type AcceptorOption } from './acceptorOptions.ts';

const page: AcceptorOption[] = [
    { value: 'a', label: 'Alice' },
    { value: 'b', label: 'Bob' },
    { value: 'c', label: 'Cara' },
];

test('places the selected acceptor first on the unfiltered user page', () => {
    assert.deepEqual(
        buildAcceptorOptions(page, 'Cara', false).map((option) => option.label),
        ['Cara', 'Alice', 'Bob'],
    );
});

test('keeps the first page unchanged when nobody is selected', () => {
    assert.deepEqual(buildAcceptorOptions(page, '', false), page);
});

test('prepends a selected acceptor who is not on the first page', () => {
    assert.deepEqual(
        buildAcceptorOptions(page, 'EK', false, { value: 'ek', label: 'EK', avatarUrl: 'avatar' }).map((option) => option.label),
        ['EK', 'Alice', 'Bob', 'Cara'],
    );
});

test('returns search results without pinning the selected acceptor', () => {
    const results = [{ value: 'a', label: 'Alice' }];
    assert.deepEqual(buildAcceptorOptions(results, 'Cara', true), results);
});

test('keeps the selected acceptor avatar when a later search does not include them', () => {
    const selected = rememberAcceptorOption(
        [{ value: 'kawa', label: 'Kawa', avatarUrl: '/kawa.png' }],
        { label: 'Miquel', userId: 'miquel', avatarUrl: '/miquel.png' },
        { value: 'miquel', label: 'Miquel', avatarUrl: '/miquel.png' },
    );
    assert.deepEqual(selected, { value: 'miquel', label: 'Miquel', avatarUrl: '/miquel.png' });
});

test('uses the avatar returned for the selected acceptor', () => {
    const selected = rememberAcceptorOption(
        [{ value: 'miquel', label: 'Miquel', avatarUrl: '/from-api.png' }],
        { label: 'Miquel', userId: 'miquel' },
        null,
    );
    assert.equal(selected?.avatarUrl, '/from-api.png');
});
