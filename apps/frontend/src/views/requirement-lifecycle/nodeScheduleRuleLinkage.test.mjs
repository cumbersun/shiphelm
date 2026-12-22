import assert from 'node:assert/strict';
import test from 'node:test';
import { readFileSync } from 'node:fs';
import vm from 'node:vm';
import ts from 'typescript';

// Exercise the actual scheduling callback, isolating only its surrounding API/state.
const source = readFileSync(new URL('./NodeScheduleBar.tsx', import.meta.url), 'utf8');
const callback = source.slice(source.indexOf('    function normalizeRowsForSave'), source.indexOf('    const triggerSave'));
for (const rules of [null, [], [{ ruleKey: 'pd', roleId: 'pd' }, { ruleKey: 'qc', roleId: 'qc' }]]) {
    test(`schedule role linkage with ${JSON.stringify(rules)}`, async () => {
        const writes = [];
        const ctx = vm.createContext({
            cardDetail: { defaultTaskRules: rules }, card: { series: 'P' },
            CARD_SERIES_MAP: { P: { role: 'PD' } }, rolesCatalog: [],
            requirementDetail: { members: [{ roleKey: 'PD', users: [{ userId: 'old' }] }] },
            patchRequirement: { mutateAsync: async value => writes.push(value) },
        });
        vm.runInContext(ts.transpileModule(callback, { compilerOptions: { target: ts.ScriptTarget.ES2022 } }).outputText, ctx);
        await ctx.syncRequirementMembersByScheduleChange([{ assigneeUserId: 'old' }], [{ assigneeUserId: 'new' }]);
        if (rules === null) {
            assert.equal(writes.length, 1);
            assert.equal(JSON.stringify(writes[0].members), JSON.stringify([{ roleKey: 'PD', users: ['new'] }]));
        } else {
            assert.equal(writes.length, 0, 'rule nodes must not infer participant roles from series');
        }
    });
}
