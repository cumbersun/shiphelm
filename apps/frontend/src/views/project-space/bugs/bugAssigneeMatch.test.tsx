import { describe, expect, it } from 'vitest';
import { extractRequirementDevOptions, matchDevAssigneesByClientType, pickUniqueDevAssignee, resolveAutoAssigneeOnClientTypeChange } from './bugAssigneeMatch';

const CLIENT_TYPES = [
    { value: 'fe', label: 'FE' },
    { value: 'ios', label: 'iOS' },
    { value: 'android', label: 'Android' },
    { value: 'be', label: 'BE' },
    { value: 'wbe', label: 'WBE' },
    { value: 'h5', label: 'H5' },
];

const members = [
    { roleKey: 'DEV', users: [
        { userId: 'u-wick', username: 'Wick-Codrive-FE-RDJ', userKey: 'wick-fe' },
        { userId: 'u-tom', username: 'Tom-iOS-RDJ', userKey: 'tom' },
        { userId: 'u-amy', username: 'Amy-FE', userKey: 'amy' },
        { userId: 'u-bob', username: 'Bob-QC', userKey: 'bob' },
        { userId: 'u-lee', username: 'Lee-App-RDJ', userKey: 'lee' },
        { userId: 'u-zoe', username: 'Zoe-Web-RDJ', userKey: 'zoe' },
        { userId: 'u-ken', username: 'Ken-BE', userKey: 'ken' },
    ] },
    { roleKey: 'PD', users: [{ userId: 'u-pd', username: 'PD-FE' }] },
];

describe('extractRequirementDevOptions', () => {
    it('keeps DEV members only, de-duplicated', () => {
        expect(extractRequirementDevOptions(members).map((dev) => dev.value)).toEqual(['u-wick', 'u-tom', 'u-amy', 'u-bob', 'u-lee', 'u-zoe', 'u-ken']);
        expect(extractRequirementDevOptions(undefined)).toEqual([]);
    });
});

describe('matchDevAssigneesByClientType', () => {
    const devs = extractRequirementDevOptions(members);

    it('matches by client type key or label inside the name, case-insensitively, supporting multiple people', () => {
        expect(matchDevAssigneesByClientType(devs, ['fe'], CLIENT_TYPES)).toEqual(['u-wick', 'u-amy']);
        expect(matchDevAssigneesByClientType(devs, ['ios'], CLIENT_TYPES)).toEqual(['u-tom', 'u-lee']);
    });

    it('iOS / Android also match "App" in the name; BE and Web only match themselves', () => {
        expect(matchDevAssigneesByClientType(devs, ['android'], CLIENT_TYPES)).toEqual(['u-lee']);
        expect(matchDevAssigneesByClientType(devs, ['be'], CLIENT_TYPES)).toEqual(['u-ken']);
        expect(matchDevAssigneesByClientType(devs, ['web'], CLIENT_TYPES)).toEqual(['u-zoe']);
    });

    it('WBE only matches WBE, and never mixes with BE or Web', () => {
        const wbeDevs = extractRequirementDevOptions([{ roleKey: 'DEV', users: [
            { userId: 'u-totoro', username: 'Totoro-Codrive-WBE-RDJ', userKey: 'totoro' },
            { userId: 'u-ken', username: 'Ken-BE', userKey: 'ken' },
            { userId: 'u-zoe', username: 'Zoe-Web-RDJ', userKey: 'zoe' },
        ] }]);
        expect(matchDevAssigneesByClientType(wbeDevs, ['wbe'], CLIENT_TYPES)).toEqual(['u-totoro']);
        expect(matchDevAssigneesByClientType(wbeDevs, ['be'], CLIENT_TYPES)).toEqual(['u-ken']);
        expect(matchDevAssigneesByClientType(wbeDevs, ['web'], CLIENT_TYPES)).toEqual(['u-zoe']);
    });

    it('unions matches across several selected client types', () => {
        expect(matchDevAssigneesByClientType(devs, ['ios', 'fe'], CLIENT_TYPES)).toEqual(['u-wick', 'u-tom', 'u-amy', 'u-lee']);
    });

    it('returns empty when nothing selected or nobody matches', () => {
        expect(matchDevAssigneesByClientType(devs, [], CLIENT_TYPES)).toEqual([]);
        expect(matchDevAssigneesByClientType(devs, ['h5'], CLIENT_TYPES)).toEqual([]);
        expect(matchDevAssigneesByClientType([], ['fe'], CLIENT_TYPES)).toEqual([]);
    });
});

describe('pickUniqueDevAssignee', () => {
    const devs = extractRequirementDevOptions(members);

    it('returns the DEV when exactly one matches the selected client types', () => {
        expect(pickUniqueDevAssignee(devs, ['android'], CLIENT_TYPES)).toBe('u-lee');
    });

    it('leaves the assignee empty when several DEVs match', () => {
        expect(pickUniqueDevAssignee(devs, ['fe'], CLIENT_TYPES)).toBeNull();
        expect(pickUniqueDevAssignee(devs, ['android', 'be'], CLIENT_TYPES)).toBeNull();
    });

    it('leaves the assignee empty when nobody matches', () => {
        expect(pickUniqueDevAssignee(devs, ['h5'], CLIENT_TYPES)).toBeNull();
        expect(pickUniqueDevAssignee(devs, [], CLIENT_TYPES)).toBeNull();
        expect(pickUniqueDevAssignee([], ['android'], CLIENT_TYPES)).toBeNull();
    });
});

describe('resolveAutoAssigneeOnClientTypeChange', () => {
    const devs = extractRequirementDevOptions(members);
    const resolve = (clientTypes: string[], currentAssigneeIds: string[], autoAssigneeId: string | null) => (
        resolveAutoAssigneeOnClientTypeChange({ devs, clientTypes, clientTypeOptions: CLIENT_TYPES, currentAssigneeIds, autoAssigneeId })
    );

    it('fills the only matching DEV and remembers it as auto-filled', () => {
        expect(resolve(['android'], [], null)).toEqual({ next: ['u-lee'], autoAssigneeId: 'u-lee' });
    });

    it('clears an auto-filled assignee when the new client types match several DEVs', () => {
        expect(resolve(['android', 'fe'], ['u-lee'], 'u-lee')).toEqual({ next: [], autoAssigneeId: null });
    });

    it('clears an auto-filled assignee when nobody matches', () => {
        expect(resolve(['h5'], ['u-lee'], 'u-lee')).toEqual({ next: [], autoAssigneeId: null });
    });

    it('keeps a manually chosen assignee when the match is not unique', () => {
        expect(resolve(['fe'], ['u-bob'], null)).toEqual({ next: null, autoAssigneeId: null });
        expect(resolve(['fe'], ['u-bob', 'u-lee'], 'u-lee')).toEqual({ next: null, autoAssigneeId: 'u-lee' });
    });

    it('replaces the assignee when the new client types match exactly one DEV', () => {
        expect(resolve(['android'], ['u-bob'], null)).toEqual({ next: ['u-lee'], autoAssigneeId: 'u-lee' });
    });
});
