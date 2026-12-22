import { beforeEach, describe, expect, it, vi } from 'vitest';
import { formatWorkflowUpdatedAt, loadWorkflowColumns, normalizeWorkflowColumns, saveWorkflowColumns, workflowColumnsStorageKey } from './workflowListColumns';

describe('Workflow list preferences', () => {
    beforeEach(() => localStorage.clear());

    it('discards stale and duplicate keys and appends missing column definitions', () => {
        const value = normalizeWorkflowColumns({ visible: ['owner', 'owner', 'removed'], order: ['owner', 'removed', 'owner'] });
        expect(value.visible).toEqual(['owner']);
        expect(value.order[0]).toBe('owner');
        expect(value.order).toHaveLength(13);
    });

    it('falls back for corrupt storage and remains usable when storage is blocked', () => {
        localStorage.setItem(workflowColumnsStorageKey('alice'), '{');
        expect(loadWorkflowColumns('alice').visible).toHaveLength(13);
        const get = vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => { throw new Error('blocked'); });
        const set = vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => { throw new Error('blocked'); });
        expect(loadWorkflowColumns('alice').visible).toHaveLength(13);
        expect(() => saveWorkflowColumns('alice', normalizeWorkflowColumns())).not.toThrow();
        get.mockRestore();
        set.mockRestore();
    });

    it('formats timezone offsets and legacy timestamps consistently, preserving missing values', () => {
        expect(formatWorkflowUpdatedAt('2026-10-23T02:05:06Z')).toBe('2026-10-23 10:05:06');
        expect(formatWorkflowUpdatedAt('2026-10-23 10:05:06')).toBe('2026-10-23 10:05:06');
        expect(formatWorkflowUpdatedAt('invalid')).toBe('—');
        expect(formatWorkflowUpdatedAt('')).toBe('—');
    });
});
