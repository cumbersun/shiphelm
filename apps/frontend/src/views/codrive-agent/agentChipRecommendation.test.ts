import assert from 'node:assert/strict';
import test from 'node:test';
import {
    AGENT_CHIP_DISPLAY_COUNT,
    CHIP_POOL_BY_PAGE_TYPE,
    CHIP_POOL_EXEMPT_PAGE_TYPES,
    pickAgentChips,
} from './agentChipRecommendation';
import { KNOWN_PAGE_TYPES } from './context/collectPageContext';

// ---- T47 层2：防再犯 ----
// collectPageContext.ts 能产出的每个 page_type，要么在 CHIP_POOL_BY_PAGE_TYPE 有专属推荐池，
// 要么显式列在 CHIP_POOL_EXEMPT_PAGE_TYPES 里——不许既没配池子、又不在豁免清单，那样会像
// BUG-1750 一样悄悄退化成 DEFAULT_CHIP_POOL 随机抽却没人发现。

test('T47: every known page_type is either registered or explicitly exempted', () => {
    for (const pageType of KNOWN_PAGE_TYPES) {
        const registered = Object.prototype.hasOwnProperty.call(CHIP_POOL_BY_PAGE_TYPE, pageType);
        const exempted = CHIP_POOL_EXEMPT_PAGE_TYPES.has(pageType);
        assert.ok(
            registered || exempted,
            `page_type "${pageType}" 既没有专属推荐池、也没列入豁免清单——新增页面时漏配了`,
        );
    }
});

test('T47: registered pools are not accidentally left empty', () => {
    for (const [pageType, pool] of Object.entries(CHIP_POOL_BY_PAGE_TYPE)) {
        assert.ok(pool.length > 0, `page_type "${pageType}" 的推荐池是空的`);
    }
});

// ---- T47：资源日历/迭代/视图/空间配置四页固定精选（修 BUG-1750） ----

test('T47: thin-data pages return the same fixed chip content on repeated picks', () => {
    for (const pageType of ['resource_calendar', 'sprint_management', 'view_management', 'space_management']) {
        const first = pickAgentChips(pageType);
        const second = pickAgentChips(pageType);
        assert.equal(first.length, AGENT_CHIP_DISPLAY_COUNT, pageType);
        const firstKeys = new Set(first.map((c) => c.key));
        const secondKeys = new Set(second.map((c) => c.key));
        assert.deepEqual(firstKeys, secondKeys, `${pageType}: 连续两次抽取内容应完全一致，不应出现随机变化`);
    }
});

test('T47: thin-data pages no longer fall through to the random workbench pool', () => {
    const workbenchKeys = new Set(CHIP_POOL_BY_PAGE_TYPE.workbench.map((c) => c.key));
    for (const pageType of ['resource_calendar', 'sprint_management', 'view_management', 'space_management']) {
        const picked = pickAgentChips(pageType);
        for (const chip of picked) {
            assert.equal(workbenchKeys.has(chip.key), false, `${pageType} 不应再落到工作台通用池`);
        }
    }
});

// ---- REQ-9603：无创建项目权限时不推荐「创建项目」 ----

test('REQ-9603: hidden chips never appear, even when the pool is too small to fill a batch', async () => {
    const { agentChipHiddenKeys, PROJECT_CREATE_CHIP_KEY } = await import('./agentChipRecommendation');
    const hidden = agentChipHiddenKeys({ can_create_project: false });
    assert.ok(hidden.has(PROJECT_CREATE_CHIP_KEY));
    const poolSize = CHIP_POOL_BY_PAGE_TYPE.project_list.length;
    // 抽多轮 + 一次要全池数量：既覆盖随机性，也覆盖"凑不够数时把隐藏项放回来"这条退化路径。
    for (let round = 0; round < 50; round += 1) {
        const picked = pickAgentChips('project_list', poolSize, new Set(), hidden);
        assert.ok(!picked.some((chip) => chip.key === PROJECT_CREATE_CHIP_KEY), 'hidden chip leaked');
        assert.equal(picked.length, poolSize - 1);
    }
    // 上一批全部排除、池子不够时会退化回全池——隐藏项仍然不能回来。
    const everyKey = new Set(CHIP_POOL_BY_PAGE_TYPE.project_list.map((chip) => chip.key));
    const fallback = pickAgentChips('project_list', AGENT_CHIP_DISPLAY_COUNT, everyKey, hidden);
    assert.ok(!fallback.some((chip) => chip.key === PROJECT_CREATE_CHIP_KEY));
});

test('REQ-9603: the create-project chip stays for permitted users and when the flag is absent', async () => {
    const { agentChipHiddenKeys, PROJECT_CREATE_CHIP_KEY } = await import('./agentChipRecommendation');
    assert.equal(agentChipHiddenKeys({ can_create_project: true }).size, 0);
    assert.equal(agentChipHiddenKeys({}).size, 0);
    assert.equal(agentChipHiddenKeys(null).size, 0);
    const poolSize = CHIP_POOL_BY_PAGE_TYPE.project_list.length;
    const picked = pickAgentChips('project_list', poolSize, new Set(), agentChipHiddenKeys({ can_create_project: true }));
    assert.ok(picked.some((chip) => chip.key === PROJECT_CREATE_CHIP_KEY));
});

test('REQ-9603: project pools carry the newly supported intents with unique labels', () => {
    for (const pageType of ['project_list', 'project_detail']) {
        const labels = CHIP_POOL_BY_PAGE_TYPE[pageType].map((chip) => chip.label);
        assert.equal(new Set(labels).size, labels.length, `${pageType} has duplicate labels`);
    }
    const listKeys = CHIP_POOL_BY_PAGE_TYPE.project_list.map((chip) => chip.key);
    assert.ok(listKeys.includes('projs_at_risk') && listKeys.includes('projs_recent'));
    const detailKeys = CHIP_POOL_BY_PAGE_TYPE.project_detail.map((chip) => chip.key);
    assert.ok(detailKeys.includes('proj_latest_progress') && detailKeys.includes('proj_core_members'));
});
