import { describe, expect, it } from 'vitest';
import { matchesDefaultTaskRuleLocation } from './requirementAutoLocation';

describe('matchesDefaultTaskRuleLocation', () => {
    const base = {
        rules: [{ ruleKey: 'test_qc', roleId: 'qc-role' }],
        roleCatalog: [{ roleId: 'qc-role', roleKey: 'QC' }],
        currentUser: { userId: 'qc-2', username: 'qc-two' },
    };

    it('matches any member in a configured role', () => {
        expect(matchesDefaultTaskRuleLocation({
            ...base,
            members: [{ roleKey: 'QC', users: [{ userId: 'qc-1' }, { userId: 'qc-2' }] }],
        })).toBe(true);
    });

    it('does not match a user outside the configured rules', () => {
        expect(matchesDefaultTaskRuleLocation({
            ...base,
            members: [{ roleKey: 'PD', users: [{ userId: 'qc-2' }] }],
        })).toBe(false);
    });
});
