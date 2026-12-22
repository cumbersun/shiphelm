import assert from 'node:assert/strict';
import test from 'node:test';
import {
    DEFAULT_REQUIREMENT_TABLE_VISIBLE_COLUMN_KEYS,
    REQUIREMENT_TABLE_ALL_COLUMN_KEYS,
    REQUIREMENT_TABLE_TITLE_COLUMN_KEY,
    SERVER_SORTABLE_REQUIREMENT_TABLE_COLUMN_KEYS,
    buildRequirementTableStorageKey,
    getRequirementTableRoleUserNames,
    moveRequirementTableColumn,
    normalizeRequirementTableConfig,
} from './requirementTableConfig.js';

test('normalizes persisted requirement table config and keeps title fixed', () => {
    const config = normalizeRequirementTableConfig({
        visibleColumnKeys: ['PM', 'UI', 'APPQC', 'unknown', 'title', 'PM'],
        columnOrder: ['PM', 'status', 'title', 'WBE', 'unknown', 'PM'],
        columnWidths: {
            title: 80,
            PM: 999,
            status: 120,
            WBE: 180,
            unknown: 400,
        },
    });

    assert.equal(config.columnOrder[0], REQUIREMENT_TABLE_TITLE_COLUMN_KEY);
    assert.deepEqual(config.visibleColumnKeys, ['title', 'PM']);
    assert.deepEqual(config.columnOrder.slice(0, 4), ['title', 'PM', 'status', 'projectName']);
    assert.equal(config.columnWidths.title, 220);
    assert.equal(config.columnWidths.PM, 320);
    assert.equal(config.columnWidths.status, 120);
    assert.equal('unknown' in config.columnWidths, false);
    assert.equal('WBE' in config.columnWidths, false);
});

test('uses default visible columns when persisted visibility is missing', () => {
    const config = normalizeRequirementTableConfig({
        columnOrder: ['updatedAt', 'priority'],
        columnWidths: {},
    });

    assert.deepEqual(config.visibleColumnKeys, DEFAULT_REQUIREMENT_TABLE_VISIBLE_COLUMN_KEYS);
    assert.deepEqual(config.columnOrder.slice(0, 3), ['title', 'updatedAt', 'priority']);
});

test('moves only non-title requirement table columns', () => {
    assert.deepEqual(
        moveRequirementTableColumn(['title', 'projectName', 'status', 'priority'], 'priority', 'projectName').slice(0, 4),
        ['title', 'priority', 'projectName', 'status'],
    );

    assert.deepEqual(
        moveRequirementTableColumn(['title', 'projectName', 'status'], 'title', 'status').slice(0, 3),
        ['title', 'projectName', 'status'],
    );
});

test('builds user-scoped local storage key', () => {
    assert.equal(
        buildRequirementTableStorageKey(' user-1 '),
        'aicp.dashboard.requirement-table-config.v1.user-1',
    );
    assert.equal(
        buildRequirementTableStorageKey(''),
        'aicp.dashboard.requirement-table-config.v1.anonymous',
    );
});

test('defines only backend-sortable requirement table columns', () => {
    assert.deepEqual(
        SERVER_SORTABLE_REQUIREMENT_TABLE_COLUMN_KEYS,
        ['status', 'priority', 'updatedAt'],
    );
});

test('defines only four requirement role columns for column config', () => {
    assert.deepEqual(
        REQUIREMENT_TABLE_ALL_COLUMN_KEYS.filter((key) => ['PM', 'PD', 'DEV', 'QC'].includes(key)),
        ['PM', 'PD', 'DEV', 'QC'],
    );
    assert.equal((REQUIREMENT_TABLE_ALL_COLUMN_KEYS as readonly string[]).includes('UI'), false);
    assert.equal((REQUIREMENT_TABLE_ALL_COLUMN_KEYS as readonly string[]).includes('FE'), false);
    assert.equal((REQUIREMENT_TABLE_ALL_COLUMN_KEYS as readonly string[]).includes('APP'), false);
    assert.equal((REQUIREMENT_TABLE_ALL_COLUMN_KEYS as readonly string[]).includes('WBE'), false);
    assert.equal((REQUIREMENT_TABLE_ALL_COLUMN_KEYS as readonly string[]).includes('APPQC'), false);
});

test('matches role columns by API member roleKey only', () => {
    const members = [
        {
            roleKey: 'PM',
            users: [
                { userId: '1', userKey: 'project-pd-owner', username: 'Alice-SOCIAL-PD-RDJ' },
                { userId: '2', userKey: 'project-pd-owner', username: 'Bob-SOCIAL-WBE-RDJ' },
            ],
        },
        {
            roleKey: 'pd',
            users: [
                { userId: '3', userKey: 'project-pm-owner', username: 'Casey-SOCIAL-PM-RDJ' },
            ],
        },
        {
            roleKey: 'DEV',
            users: [
                { userId: '4', userKey: 'project-qc-owner', username: 'Dana-SOCIAL-QC-RDJ' },
                { userId: '5', userKey: 'project-wbe-owner', username: 'Eli-SOCIAL-WBE-RDJ' },
            ],
        },
        {
            roleKey: 'FE',
            users: [
                { userId: '7', userKey: 'project-fe-owner', username: 'Grace-SOCIAL-FE-RDJ' },
            ],
        },
        {
            roleKey: 'WBE',
            users: [
                { userId: '8', userKey: 'project-wbe-owner', username: 'Henry-SOCIAL-WBE-RDJ' },
            ],
        },
        {
            roleKey: 'QC',
            users: [
                { userId: '6', userKey: 'project-dev-owner', username: 'Fay-SOCIAL-DEV-RDJ' },
            ],
        },
    ];

    assert.deepEqual(getRequirementTableRoleUserNames(members, 'PM'), ['Alice-SOCIAL-PD-RDJ', 'Bob-SOCIAL-WBE-RDJ']);
    assert.deepEqual(getRequirementTableRoleUserNames(members, 'PD'), ['Casey-SOCIAL-PM-RDJ']);
    assert.deepEqual(getRequirementTableRoleUserNames(members, 'DEV'), [
        'Dana-SOCIAL-QC-RDJ',
        'Eli-SOCIAL-WBE-RDJ',
        'Grace-SOCIAL-FE-RDJ',
        'Henry-SOCIAL-WBE-RDJ',
    ]);
    assert.deepEqual(getRequirementTableRoleUserNames(members, 'QC'), ['Fay-SOCIAL-DEV-RDJ']);
});

// T55.2：owner_user_id 落库走的是当前角色 key "PMO"（历史遗留 key 是 "PM"，见 roleConfig.ts
// 的 isLegacyPmRoleKey）。PM 列必须两个 key 都认，否则批量建需求写入的 PMO 参与人在需求列表
// 页渲染不出来——T54 压测实测到的“owner_user_id 传对了、DB 也写对了，界面 PM 列仍是空”就是
// 这里的精确匹配漏掉了 PMO 导致的。
test('PM column also matches the current PMO role key, not only the legacy PM key', () => {
    const members = [
        {
            roleKey: 'PMO',
            users: [{ userId: '1', userKey: 'owner-key', username: 'Jory-RD-AI' }],
        },
    ];

    assert.deepEqual(getRequirementTableRoleUserNames(members, 'PM'), ['Jory-RD-AI']);
});

test('groups repeated member users by API roleKey before rendering role columns', () => {
    const repeatedWbeUser = {
        userId: '3590bca0-d288-4297-bf2c-85af88de8ea5',
        userKey: 'Jecky-PM',
        username: 'Jecky-SOCIAL-WBE-RDJ',
    };
    const members = [
        {
            roleKey: 'PM',
            users: [{ ...repeatedWbeUser, id: 'pm-member' }],
        },
        {
            roleKey: 'PM',
            users: [{ ...repeatedWbeUser, id: 'pd-member' }],
        },
        {
            roleKey: 'DEV',
            users: [
                { ...repeatedWbeUser, id: 'dev-member' },
                {
                    userId: '08f1a9e0-758a-4339-8ca2-06511e964a8c',
                    userKey: 'Hankin-BE-PMO',
                    username: 'Hankin-BE-PMO',
                },
            ],
        },
        {
            roleKey: 'wbe',
            users: [
                { ...repeatedWbeUser, id: 'wbe-member' },
                {
                    userId: '08f1a9e0-758a-4339-8ca2-06511e964a8c',
                    userKey: 'Hankin-BE-PMO',
                    username: 'Hankin-BE-PMO',
                },
            ],
        },
    ];

    assert.deepEqual(getRequirementTableRoleUserNames(members, 'PM'), ['Jecky-SOCIAL-WBE-RDJ']);
    assert.deepEqual(getRequirementTableRoleUserNames(members, 'PD'), []);
    assert.deepEqual(getRequirementTableRoleUserNames(members, 'DEV'), ['Jecky-SOCIAL-WBE-RDJ', 'Hankin-BE-PMO']);
});
