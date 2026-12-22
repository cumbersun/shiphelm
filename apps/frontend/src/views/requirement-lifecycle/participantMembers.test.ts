import assert from 'node:assert/strict';
import test from 'node:test';
import {
    buildAddableRequirementParticipantRoles,
    buildArtifactProtectedRequirementParticipantRoleKeys,
    buildParticipantDraftStateFromRequirement,
    buildRequirementParticipantRoleNodeCounts,
    buildTaskLinkedParticipantRoleKeys,
    describeNodeRoleParticipantTaskNotice,
    buildRequirementParticipantMembers,
    buildRequirementWatcherDelta,
    getRequirementWatcherMembers,
    hasParticipantRoleUserChanges,
    hasRequirementParticipantDraftChanges,
} from './participantMembers.ts';

test('allows adding any catalog role that is not already visible', () => {
    const options = buildAddableRequirementParticipantRoles({
        rolesCatalog: [
            { roleKey: 'PM' },
            { roleKey: 'OPS' },
            { roleKey: 'RD' },
            { roleKey: 'DEV' },
        ],
        visibleParticipantRoles: ['PM'],
    });

    assert.deepEqual(options, [
        { value: 'OPS', label: 'OPS' },
        { value: 'RD', label: 'RD' },
        { value: 'DEV', label: 'DEV' },
    ]);
});

test('does not offer PMO when legacy PM is already visible', () => {
    const options = buildAddableRequirementParticipantRoles({
        rolesCatalog: [
            { roleKey: 'PM' },
            { roleKey: 'PMO' },
            { roleKey: 'SEC' },
        ],
        visibleParticipantRoles: ['PM'],
    });

    assert.deepEqual(options, [
        { value: 'SEC', label: 'SEC' },
    ]);
});

test('protects roles whose related work items have artifacts', () => {
    const roleKeys = buildArtifactProtectedRequirementParticipantRoleKeys({
        cards: [
            { id: 'card-ui', requirementNodeId: 'node-ui', roleKey: 'UI' },
            { id: 'card-qc', requirementNodeId: 'node-qc', roleKey: 'QC' },
        ],
        workItems: [
            { requirementNodeId: 'node-ui', artifacts: [{ id: 'artifact-1' }] },
            { requirementNodeId: 'node-qc', artifacts: [] },
        ],
    });

    assert.deepEqual(roleKeys, ['UI']);
});

test('protects role from work item role key when no related card is found', () => {
    const roleKeys = buildArtifactProtectedRequirementParticipantRoleKeys({
        cards: [],
        workItems: [
            { requirementNodeId: 'node-ops', roleKey: 'OPS', finalArtifacts: [{ id: 'final-1' }] },
        ],
    });

    assert.deepEqual(roleKeys, ['OPS']);
});

test('protects only the artifact task role on a shared PD/UI node', () => {
    for (const roleKey of ['PD', 'UI']) {
        assert.deepEqual(buildArtifactProtectedRequirementParticipantRoleKeys({
            cards: [{ id: 'design', requirementNodeId: 'node-design', roleKey: 'PD', roles: [{ roleKey: 'PD' }, { roleKey: 'UI' }] }],
            workItems: [{ requirementNodeId: 'node-design', roleKey, finalArtifacts: [{ id: 'final-1' }] }],
            resolveRoleKeys: () => ['PD', 'UI'],
        }), [roleKey]);
    }
});

test('maps the actual artifact task role to its display role before protecting it', () => {
    assert.deepEqual(buildArtifactProtectedRequirementParticipantRoleKeys({
        cards: [{ id: 'dev', requirementNodeId: 'node-dev', roles: [{ roleKey: 'RD' }, { roleKey: 'QC' }] }],
        workItems: [{ requirementNodeId: 'node-dev', roleKey: 'RD', artifacts: [{ id: 'artifact-1' }] }],
        resolveRoleKeys: () => ['RD', 'QC'],
        toDisplayRoleKey: (roleKey) => roleKey === 'RD' ? 'DEV' : roleKey,
    }), ['DEV']);
});

test('does not infer artifact ownership from an ambiguous shared-node role catalog', () => {
    assert.deepEqual(buildArtifactProtectedRequirementParticipantRoleKeys({
        cards: [{ id: 'design', requirementNodeId: 'node-design', roleKey: 'PD', roles: [{ roleKey: 'PD' }, { roleKey: 'UI' }] }],
        workItems: [{ requirementNodeId: 'node-design', finalArtifacts: [{ id: 'final-1' }] }],
        resolveRoleKeys: () => ['PD', 'UI'],
    }), []);
});

test('counts related flow nodes per participant role', () => {
    const counts = buildRequirementParticipantRoleNodeCounts({
        cards: [
            { id: 'card-ui-1', roleKey: 'UI' },
            { id: 'card-ui-2', roleKey: 'UI' },
            { id: 'card-dev', roles: [{ roleKey: 'RD' }, { roleKey: 'RD' }] },
        ],
        resolveRoleKeys: (card) => (
            card.roleKey === 'UI'
                ? ['UI']
                : (card.roles ?? []).map((role) => role.roleKey ?? '')
        ),
        toDisplayRoleKey: (roleKey) => (roleKey === 'RD' ? 'DEV' : roleKey),
    });

    assert.deepEqual(counts, { UI: 2, DEV: 1 });
});

test('quick requirement pd add, replace, and remove do not prompt', () => {
    const nodeLinkedRoleKeys = buildTaskLinkedParticipantRoleKeys({
        cards: [
            { id: 'start_1', roleKey: 'PD', skipTaskGeneration: true },
            { id: 'implement_1', roleKey: 'DEV' },
            { id: 'test_1', roleKey: 'QC' },
        ],
    });
    const baselineMembers = [
        { roleKey: 'PD', users: [{ userId: 'pd-a' }] },
        { roleKey: 'DEV', users: [{ userId: 'dev-a' }] },
        { roleKey: 'QC', users: [{ userId: 'qc-a' }] },
    ];

    assert.deepEqual(nodeLinkedRoleKeys, ['DEV', 'QC']);
    for (const participantDraft of [
        { PD: ['pd-b'], DEV: ['dev-a'], QC: ['qc-a'] },
        { PD: ['pd-a', 'pd-c'], DEV: ['dev-a'], QC: ['qc-a'] },
        { PD: [], DEV: ['dev-a'], QC: ['qc-a'] },
    ]) {
        assert.equal(describeNodeRoleParticipantTaskNotice({
            baselineMembers,
            participantDraft,
            nodeLinkedRoleKeys,
        }), null);
    }
    assert.equal(describeNodeRoleParticipantTaskNotice({
        baselineMembers,
        participantDraft: { PD: ['pd-a'], DEV: [], QC: ['qc-a'] },
        nodeLinkedRoleKeys,
    })?.effect, 'delete');
});

test('task linked roles ignore nodes that skip task generation', () => {
    const roleKeys = buildTaskLinkedParticipantRoleKeys({
        cards: [
            { id: 'start', roleKey: 'PD', skipTaskGeneration: true },
            { id: 'implement', roleKey: 'DEV' },
            { id: 'release', roleKey: 'DEV', skipTaskGeneration: false },
            { id: 'review', roleKey: 'QC', skipTaskGeneration: true },
        ],
    });

    assert.deepEqual(roleKeys, ['DEV']);
});

test('keeps visible roles with empty users in participant payload', () => {
    const members = buildRequirementParticipantMembers(['PM', 'UI'], {
        PM: ['pm-user', 'pm-user'],
        UI: [],
    });

    assert.deepEqual(members, [
        { roleKey: 'PM', users: ['pm-user'] },
        { roleKey: 'UI', users: [] },
    ]);
});

test('detects added visible role even when it has no users', () => {
    const changed = hasRequirementParticipantDraftChanges({
        baselineMembers: [
            { roleKey: 'PM', users: [{ userId: 'pm-user' }] },
        ],
        participantDraft: {
            PM: ['pm-user'],
            UI: [],
        },
        visibleParticipantRoles: ['PM', 'UI'],
        toDisplayRoleKey: (roleKey) => roleKey,
    });

    assert.equal(changed, true);
});

test('does not report role user changes when the edited role is unchanged', () => {
    const changed = hasParticipantRoleUserChanges(
        'PM',
        [
            { roleKey: 'PM', users: [{ userId: 'pm-user' }] },
            { roleKey: 'UI', users: [] },
        ],
        {
            PM: ['pm-user'],
            UI: [],
        },
    );

    assert.equal(changed, false);
});

test('detects role user changes for the edited role only', () => {
    const changed = hasParticipantRoleUserChanges(
        'PM',
        [{ roleKey: 'PM', users: [{ userId: 'pm-user' }] }],
        { PM: ['pm-user', 'pm-user-2'] },
    );

    assert.equal(changed, true);
});

test('does not report draft changes when enabled empty roles are only in enabledRoleKeys', () => {
    const changed = hasRequirementParticipantDraftChanges({
        baselineMembers: [
            { roleKey: 'PM', users: [{ userId: 'pm-user' }] },
        ],
        participantDraft: {
            PM: ['pm-user'],
            UI: [],
        },
        visibleParticipantRoles: ['PM', 'UI'],
        enabledRoleKeys: ['UI'],
        toDisplayRoleKey: (roleKey) => roleKey,
    });

    assert.equal(changed, false);
});

test('does not report changes when roles and users match', () => {
    const changed = hasRequirementParticipantDraftChanges({
        baselineMembers: [
            { roleKey: 'PM', users: [{ userId: 'pm-user' }] },
            { roleKey: 'UI', users: [] },
        ],
        participantDraft: {
            PM: ['pm-user'],
            UI: [],
        },
        visibleParticipantRoles: ['PM', 'UI'],
        toDisplayRoleKey: (roleKey) => roleKey,
    });

    assert.equal(changed, false);
});

test('extracts watcher users without exposing role selection in the field', () => {
    const watchers = getRequirementWatcherMembers([
        {
            roleKey: 'PM',
            memberType: 'WATCHER',
            users: [
                { userId: 'watcher-a', username: '关注人 A' },
                { userId: 'watcher-a', username: '重复项' },
            ],
        },
        {
            roleKey: 'DEV',
            memberType: 'PARTICIPANT',
            users: [{ userId: 'developer-a' }],
        },
    ]);

    assert.deepEqual(watchers, [
        { userId: 'watcher-a', roleKey: 'PM', username: '关注人 A', avatarUrl: undefined },
    ]);
});

test('builds watcher additions and precise removals from a multi-select draft', () => {
    const delta = buildRequirementWatcherDelta([
        {
            roleKey: 'PM',
            memberType: 'WATCHER',
            users: [{ userId: 'watcher-a' }, { userId: 'watcher-b' }],
        },
    ], ['watcher-b', 'watcher-c', 'watcher-c']);

    assert.deepEqual(delta, {
        added: ['watcher-c'],
        removed: [
            { userId: 'watcher-a', roleKey: 'PM', username: undefined, avatarUrl: undefined },
        ],
    });
});

test('ignores watcher groups when comparing participant drafts', () => {
    const changed = hasRequirementParticipantDraftChanges({
        baselineMembers: [
            { roleKey: 'PM', memberType: 'PARTICIPANT', users: [{ userId: 'pm-user' }] },
            { roleKey: 'PM', memberType: 'WATCHER', users: [{ userId: 'watcher-user' }] },
        ],
        participantDraft: { PM: ['pm-user'] },
        visibleParticipantRoles: ['PM'],
    });

    assert.equal(changed, false);
});

test('rebuilds participant draft from members and enabledRoleKeys for rollback', () => {
    const state = buildParticipantDraftStateFromRequirement({
        members: [
            {
                roleKey: 'PM',
                users: [{ userId: 'pm-user', username: '产品', avatarUrl: 'https://cdn/pm.png' }],
            },
            {
                roleKey: 'PM',
                memberType: 'WATCHER',
                users: [{ userId: 'watcher-user', username: '旁观' }],
            },
        ],
        enabledRoleKeys: ['UI'],
        fallbackRoleKeys: ['DEV'],
        toDisplayRoleKey: (roleKey) => roleKey,
    });

    assert.deepEqual(state.draft, {
        PM: ['pm-user'],
        UI: [],
    });
    assert.deepEqual(state.visibleRoles.sort(), ['PM', 'UI']);
    assert.equal(state.labels['pm-user'], '产品');
    assert.equal(state.avatars['pm-user'], 'https://cdn/pm.png');
    assert.equal(Object.prototype.hasOwnProperty.call(state.labels, 'watcher-user'), false);
});

const nodeLinkedMembers = [
    { roleKey: 'DEV', users: [{ userId: 'dev-a' }, { userId: 'dev-b' }] },
    { roleKey: 'PD', users: [{ userId: 'pd-a' }] },
    { roleKey: 'PMO', users: [{ userId: 'pmo-a' }] },
];

test('node role participant notice describes create, and delete when anyone is removed', () => {
    assert.equal(describeNodeRoleParticipantTaskNotice({
        baselineMembers: nodeLinkedMembers,
        participantDraft: { DEV: ['dev-a', 'dev-b'], PD: ['pd-b'] },
        nodeLinkedRoleKeys: ['DEV'],
    }), null);

    assert.deepEqual(describeNodeRoleParticipantTaskNotice({
        baselineMembers: nodeLinkedMembers,
        participantDraft: { DEV: ['dev-a', 'dev-b', 'dev-c'], PD: ['pd-a'] },
        nodeLinkedRoleKeys: ['DEV', 'QC'],
    }), {
        effect: 'create',
        title: '参与人员变更',
        description: '本次人员调整将为新增参与人创建任务。',
    });

    assert.deepEqual(describeNodeRoleParticipantTaskNotice({
        baselineMembers: nodeLinkedMembers,
        participantDraft: { DEV: ['dev-c'], PD: ['pd-a'] },
        nodeLinkedRoleKeys: ['DEV'],
    })?.effect, 'delete');

    assert.equal(describeNodeRoleParticipantTaskNotice({
        baselineMembers: nodeLinkedMembers,
        participantDraft: { DEV: ['dev-a', 'dev-b'], PD: ['pd-a'], PMO: ['pmo-b'] },
        nodeLinkedRoleKeys: ['DEV', 'PMO'],
    }), null);

    assert.equal(describeNodeRoleParticipantTaskNotice({
        baselineMembers: nodeLinkedMembers,
        participantDraft: { PD: ['pd-a'] },
        nodeLinkedRoleKeys: ['DEV'],
    }), null);
});
