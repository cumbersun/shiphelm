import { describe, expect, it } from 'vitest';
import {
    activityAbeeResumeStorageKey,
    clearActivityAbeeResume,
    parseActivityAbeeResumeSnapshot,
    readActivityAbeeResume,
    writeActivityAbeeResume,
    type ActivityAbeeResumeSnapshot,
    type ActivityAbeeResumeStorage,
} from './activityAbeeResume';

function memoryStorage(seed: Record<string, string> = {}): ActivityAbeeResumeStorage & { data: Record<string, string> } {
    const data = { ...seed };
    return {
        data,
        getItem: (key) => (key in data ? data[key] : null),
        setItem: (key, value) => { data[key] = value; },
        removeItem: (key) => { delete data[key]; },
    };
}

function sample(overrides: Partial<ActivityAbeeResumeSnapshot> = {}): ActivityAbeeResumeSnapshot {
    return {
        v: 1,
        objectType: 'requirement',
        objectId: 'req-1',
        threadId: 'thread-1',
        replyId: 'abee-1',
        baselineMessageCount: 2,
        phase: 'running',
        persist: {
            parentItemType: 'comment',
            itemId: 'c-1',
            threadItemId: 'c-1',
        },
        createdAt: 1_700_000_000_000,
        ...overrides,
    };
}

describe('activityAbeeResume', () => {
    it('keys storage by object type and id', () => {
        expect(activityAbeeResumeStorageKey('bug', 'b-9')).toBe('codrive:activity-abee-resume:bug:b-9');
    });

    it('round-trips a valid snapshot', () => {
        const storage = memoryStorage();
        const snapshot = sample({ phase: 'awaiting_user' });
        writeActivityAbeeResume(snapshot, storage);
        expect(readActivityAbeeResume('requirement', 'req-1', storage)).toEqual(snapshot);
    });

    it('rejects malformed or mismatched snapshots', () => {
        expect(parseActivityAbeeResumeSnapshot('{')).toBeNull();
        expect(parseActivityAbeeResumeSnapshot(JSON.stringify({ v: 2 }))).toBeNull();
        expect(parseActivityAbeeResumeSnapshot(JSON.stringify(sample({ threadId: '  ' })))).toBeNull();

        const storage = memoryStorage({
            [activityAbeeResumeStorageKey('requirement', 'req-1')]: JSON.stringify(sample({ objectId: 'other' })),
        });
        expect(readActivityAbeeResume('requirement', 'req-1', storage)).toBeNull();
    });

    it('clears the entity key without touching others', () => {
        const storage = memoryStorage();
        writeActivityAbeeResume(sample(), storage);
        writeActivityAbeeResume(sample({ objectType: 'bug', objectId: 'b-1', threadId: 't-b' }), storage);
        clearActivityAbeeResume('requirement', 'req-1', storage);
        expect(readActivityAbeeResume('requirement', 'req-1', storage)).toBeNull();
        expect(readActivityAbeeResume('bug', 'b-1', storage)?.threadId).toBe('t-b');
    });

    it('skips write when threadId is empty', () => {
        const storage = memoryStorage();
        writeActivityAbeeResume(sample({ threadId: '' }), storage);
        expect(storage.data).toEqual({});
    });
});
