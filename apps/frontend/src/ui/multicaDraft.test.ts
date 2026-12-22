import { describe, expect, it } from 'vitest';
import {
    buildMulticaDraftStorageKey,
    parseMulticaDraft,
    serializeMulticaDraft,
} from '@/views/requirement-lifecycle/work-item-execution-v5/multicaDraft';

describe('Multica draft storage', () => {
    it('isolates drafts by user and work item', () => {
        expect(buildMulticaDraftStorageKey('user-1', 'work-item-1')).toBe(
            'codrive:requirement-test:multica-draft:v2:user-1:work-item-1',
        );
        expect(buildMulticaDraftStorageKey('user-2', 'work-item-1')).not.toBe(
            buildMulticaDraftStorageKey('user-1', 'work-item-1'),
        );
    });

    it('persists only the approved non-sensitive selection fields', () => {
        const serialized = serializeMulticaDraft({
            version: 2,
            workspace: { id: 'workspace-1', slug: 'qa-space', name: 'QA Space' },
            project: null,
            agent: { id: 'agent-1', name: 'QA Agent' },
            start_immediately: false,
        });

        expect(serialized).not.toContain('token');
        expect(parseMulticaDraft(serialized)).toEqual({
            version: 2,
            workspace: { id: 'workspace-1', slug: 'qa-space', name: 'QA Space' },
            project: null,
            agent: { id: 'agent-1', name: 'QA Agent' },
            start_immediately: false,
        });
    });

    it('rejects malformed or legacy drafts instead of trusting arbitrary storage data', () => {
        expect(parseMulticaDraft('{"version":1}')).toBeNull();
        expect(parseMulticaDraft('{bad json')).toBeNull();
        expect(parseMulticaDraft(null)).toBeNull();
    });
});
