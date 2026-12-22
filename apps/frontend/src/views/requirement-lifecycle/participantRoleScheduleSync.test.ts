import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';
import ts from 'typescript';
import * as participantMembers from './participantMembers.ts';
import * as roleConfig from '../../constants/roleConfig.ts';
import { getRequirementFlowCardRoleKeys, shouldShowRequirementFlowCard } from './flowVisibility.ts';

// Execute the actual save handler without mounting the board and its unrelated panels.
function loadSaveHandler(file: string, dependencies: Record<string, unknown>) {
    const source = ts.createSourceFile(file, readFileSync(new URL(file, import.meta.url), 'utf8'), ts.ScriptTarget.Latest, true, ts.ScriptKind.TSX);
    let handler: ts.Expression | undefined;
    let scheduleSync: ts.Expression | undefined;
    const visit = (node: ts.Node) => {
        if (ts.isVariableDeclaration(node) && node.name.getText(source) === 'handleSaveParticipants') handler = node.initializer;
        if (ts.isVariableDeclaration(node) && node.name.getText(source) === 'syncParticipantSchedules') scheduleSync = node.initializer;
        ts.forEachChild(node, visit);
    };
    visit(source);
    assert.ok(handler);
    assert.ok(scheduleSync);
    const compiled = ts.transpileModule(`const syncParticipantSchedules = ${scheduleSync.getText(source)};\nconst save = ${handler.getText(source)};`, {
        compilerOptions: { target: ts.ScriptTarget.ES2022, module: ts.ModuleKind.None },
    }).outputText;
    return new Function(...Object.keys(dependencies), `${compiled}\nreturn save;`)(...Object.values(dependencies));
}

for (const file of ['./BoardPageV5.tsx']) {
    for (const scenario of ['delete-role', 'replace-member', 'save-failure'] as const) {
        test(`${file}: ${scenario} preserves the role deletion/request boundary`, async () => {
            const participantDraft: Record<string, string[]> = scenario === 'replace-member'
                ? { PD: ['pd-user'], UI: ['new-ui-user'] }
                : { PD: ['pd-user'] };
            const requests: unknown[] = [];
            const patches: unknown[] = [];
            const saves: unknown[] = [];
            let refreshes = 0;
            let restores = 0;
            const scheduleUpdates: Promise<void>[] = [];
            const req = {
                id: 'req-1',
                enabledRoleKeys: ['PD', 'UI'],
                members: [{ roleKey: 'PD', users: [{ userId: 'pd-user' }] }, { roleKey: 'UI', users: [{ userId: 'ui-user' }] }],
                cards: { DESIGN: { roleKey: 'UI', visible: true } },
            };
            const save = loadSaveHandler(file, {
                ...participantMembers,
                ...roleConfig,
                getRequirementFlowCardRoleKeys,
                req, participantDraft, visibleParticipantRoles: Object.keys(participantDraft),
                regularTemplate: false, taskRoles: new Set(['UI']),
                useMutation: ({ mutationFn }: { mutationFn: (delta: unknown) => Promise<void> }) => ({
                    mutate: (delta: unknown) => { scheduleUpdates.push(mutationFn(delta)); },
                }),
                readOnly: false, rolesCatalog: [], artifactProtectedRoleSet: new Set(),
                toDisplayRoleKey: (role: string) => role,
                restoreParticipantDraftFromRequirement: () => { restores += 1; },
                showNotification: () => {}, appMessage: { success() {}, warning() {} },
                patchReq: { mutateAsync: async (body: unknown) => {
                    saves.push(body);
                    if (scenario === 'save-failure') throw new Error('save failed');
                } },
                refetchRequirementWorkItems: async () => { refreshes += 1; },
                request: { get: async (url: string) => {
                    requests.push(url);
                    return { data: { schedules: [{ assigneeUserId: 'ui-user', plannedStartAt: 100, plannedEndAt: 200 }] } };
                } },
                patchCardSchedule: { mutateAsync: async (patch: unknown) => { patches.push(patch); } },
            });
            const result = await save();
            await Promise.all(scheduleUpdates);
            if (scenario === 'save-failure') {
                assert.equal(result, false);
                assert.equal(restores, 1);
            }
            assert.deepEqual(saves, [{ members: participantMembers.buildRequirementParticipantMembers(Object.keys(participantDraft), participantDraft) }]);
            assert.equal(refreshes, scenario === 'save-failure' ? 0 : 1);
            if (scenario === 'replace-member') {
                assert.deepEqual(requests, ['/api/requirements/req-1/cards/DESIGN']);
                assert.deepEqual(patches, [{ cardId: 'DESIGN', patch: { schedules: [{ assigneeUserId: 'new-ui-user' }] } }]);
            } else {
                assert.deepEqual(requests, []);
                assert.deepEqual(patches, []);
            }
        });
    }
}

test('hides the skipped design node returned after deleting UI', () => {
    assert.equal(shouldShowRequirementFlowCard({ roleKey: 'UI', visible: false }, new Set(['PD'])), false);
});
