import { afterEach, describe, expect, it } from 'vitest';
import {
    RECENT_USER_PICKS_LIMIT,
    isInspectionUserLabel,
    mergeRecentUserPicks,
    orderUserPickerOptions,
    readRecentUserPicks,
    saveRecentUserPicks,
} from './userPickerOrder';

const alice = { value: 'u-alice', label: 'Alice' };
const bob = { value: 'u-bob', label: 'Bob' };
const carol = { value: 'u-carol', label: 'Carol' };
const inspection = { value: 'u-inspect', label: '接口巡检-production-api' };

describe('orderUserPickerOptions', () => {
    it('orders selected first, then recent picks, then the rest', () => {
        const result = orderUserPickerOptions({
            options: [alice, bob, carol],
            selectedIds: ['u-carol'],
            recentOptions: [bob],
        });
        expect(result.map((option) => option.value)).toEqual(['u-carol', 'u-bob', 'u-alice']);
    });

    it('adds recent picks missing from the current page', () => {
        const dave = { value: 'u-dave', label: 'Dave', avatarUrl: 'https://img/dave.png' };
        const result = orderUserPickerOptions({ options: [alice], recentOptions: [dave] });
        expect(result).toEqual([dave, alice]);
    });

    it('builds missing recent picks with the caller shape', () => {
        const result = orderUserPickerOptions({
            options: [{ ...alice, username: 'Alice' }],
            recentOptions: [bob],
            fromRecent: (item) => ({ ...item, username: item.label }),
        });
        expect(result[0]).toEqual({ value: 'u-bob', label: 'Bob', username: 'Bob' });
    });

    it('hides inspection accounts unless they are already selected', () => {
        expect(orderUserPickerOptions({ options: [inspection, alice] }).map((option) => option.value))
            .toEqual(['u-alice']);
        expect(orderUserPickerOptions({ options: [inspection, alice], selectedIds: ['u-inspect'] }).map((option) => option.value))
            .toEqual(['u-inspect', 'u-alice']);
        expect(orderUserPickerOptions({ options: [alice], recentOptions: [inspection] }).map((option) => option.value))
            .toEqual(['u-alice']);
    });

    it('keeps search result order and skips recent picks while searching', () => {
        const result = orderUserPickerOptions({
            options: [alice, bob, carol],
            selectedIds: ['u-bob'],
            recentOptions: [{ value: 'u-dave', label: 'Dave' }, carol],
            searching: true,
        });
        expect(result.map((option) => option.value)).toEqual(['u-bob', 'u-alice', 'u-carol']);
    });
});

describe('recent user picks', () => {
    afterEach(() => window.localStorage.clear());

    it('detects inspection accounts by keyword', () => {
        expect(isInspectionUserLabel('接口巡检用户')).toBe(true);
        expect(isInspectionUserLabel('Alice')).toBe(false);
        expect(isInspectionUserLabel(undefined)).toBe(false);
    });

    it('moves the latest picks to the front, dedupes and caps the list', () => {
        const many = Array.from({ length: RECENT_USER_PICKS_LIMIT }, (_, index) => ({ value: `u-${index}`, label: `U${index}` }));
        const merged = mergeRecentUserPicks(many, [{ value: 'u-3', label: 'U3' }, alice, inspection]);
        expect(merged.map((item) => item.value).slice(0, 3)).toEqual(['u-alice', 'u-3', 'u-0']);
        expect(merged).toHaveLength(RECENT_USER_PICKS_LIMIT);
        expect(merged.some((item) => item.value === 'u-inspect')).toBe(false);
    });

    it('stores picks per current user', () => {
        saveRecentUserPicks('me', [alice]);
        saveRecentUserPicks('me', [bob]);
        saveRecentUserPicks('other', [carol]);
        expect(readRecentUserPicks('me').map((item) => item.value)).toEqual(['u-bob', 'u-alice']);
        expect(readRecentUserPicks('other').map((item) => item.value)).toEqual(['u-carol']);
        expect(readRecentUserPicks(undefined)).toEqual([]);
    });

    it('ignores broken storage content', () => {
        window.localStorage.setItem('codrive:user-picker:recent:me', '{broken');
        expect(readRecentUserPicks('me')).toEqual([]);
    });
});
