import { describe, expect, it } from 'vitest';
import type {
    RequirementInfoReviewDetail,
    RequirementInfoReviewValues,
} from '@/api/requirementReviewApi';
import {
    filterRequirementInfoReviewCollaborationOptions,
    requirementInfoFieldEqual,
    formatRequirementInfoReviewClientType,
    formatRequirementInfoReviewClientTypes,
    formatRequirementInfoReviewComplexity,
    formatRequirementInfoReviewOriginalValue,
    formatRequirementInfoReviewRichTextOriginalValue,
    formatRequirementInfoReviewSites,
    isRequirementInfoReviewProcessing,
    ensureRequirementInfoReviewSelectedOptions,
    mergeRequirementInfoReviewSelectOptions,
    normalizeRequirementInfoReviewValues,
    reconcileRequirementInfoReviewBusinessValues,
    reconcileManualReviewContent,
    resolveRequirementInfoReviewValues,
    updateRequirementInfoReviewBusinessIdentity,
    toggleRequirementInfoReviewSiteSelection,
    validateRequirementInfoReviewValues,
} from './requirementInfoReviewModel';

function values(overrides: Partial<RequirementInfoReviewValues> = {}): RequirementInfoReviewValues {
    return {
        title: '原始标题',
        description: '原始描述',
        priority: 'P2',
        complexity: 'L2',
        requirementType: '其它',
        clientTypes: ['web'],
        sites: ['MAIN'],
        projectId: 'project-1',
        iterationId: '',
        initiatingBusinessId: 'business-1',
        leadBusinessId: 'business-2',
        collaborationBusinessIds: ['business-3'],
        actualProposer: '',
        followerUserIds: [],
        relatedVersionsText: 'v1',
        feedbackTicketsText: 'feedback-1',
        internalRelatedRequirementsText: 'req-1',
        externalRelatedRequirementsText: 'req-2',
        testCaseSetsText: 'case-1',
        testPlansText: 'plan-1',
        ...overrides,
    };
}

function detail(overrides: Partial<RequirementInfoReviewDetail> = {}): RequirementInfoReviewDetail {
    return {
        workItemId: 'review-1',
        reviewType: 'REQUIREMENT_INFO_REVIEW',
        taskStatus: 'in_progress',
        reviewStatus: 'pending_confirm',
        aiStatus: 'succeeded',
        currentRound: {
            roundId: 'round-1',
            roundNo: 1,
            status: 'pending_confirm',
            manualFallback: false,
        },
        sourceSnapshot: {
            editableFields: values(),
            contextFields: {
                project: null,
                iteration: null,
                initiatingBusiness: null,
                leadBusiness: null,
                proposer: null,
                owner: null,
                businessLines: [],
                followers: [],
                versions: [],
                relatedRequirements: [],
                feedbackTickets: [],
                testCaseSets: [],
                testPlans: [],
            },
            capturedAt: '2026-08-17T00:00:00Z',
        },
        aiSuggestion: null,
        confirmation: null,
        error: null,
        permissions: { canRetry: false, canConfirm: true },
        ...overrides,
    };
}

describe('resolveRequirementInfoReviewValues', () => {
    it.each(['business-1', 'business-3'])('preserves initiator %s through snapshot, form reconciliation and submit', (initiator) => {
        const response = detail();
        response.sourceSnapshot!.editableFields = values({ initiatingBusinessId: initiator, collaborationBusinessIds: [initiator] });
        const initialized = resolveRequirementInfoReviewValues(response);
        const reconciled = reconcileRequirementInfoReviewBusinessValues(initialized, [
            { value: 'business-1', label: 'A' }, { value: 'business-2', label: 'B' }, { value: 'business-3', label: 'C' },
        ]);
        const submitted = normalizeRequirementInfoReviewValues(reconciled.values);
        expect(validateRequirementInfoReviewValues(submitted)).toEqual({});
        expect(submitted.collaborationBusinessIds).toEqual([initiator]);
        expect(normalizeRequirementInfoReviewValues({ ...submitted, collaborationBusinessIds: [] }).collaborationBusinessIds).toEqual([]);
        const completed = detail({ reviewStatus: 'completed', confirmation: {
            confirmedValues: submitted, confirmedBy: { userId: 'u1', userName: 'User' }, confirmedAt: '2026-10-16T00:00:00Z',
        } });
        expect(resolveRequirementInfoReviewValues(completed).collaborationBusinessIds).toEqual([initiator]);
    });

    it('repairs only the explicitly saved initiator collaboration missing from an unfinished snapshot', () => {
        const response = detail();
        const before = JSON.stringify(response.sourceSnapshot);
        const restored = resolveRequirementInfoReviewValues(response, {
            actualProposer: '', followerUserIds: [], collaborationBusinessIds: ['business-1', 'unrelated-current-business'],
        });
        expect(restored.collaborationBusinessIds).toEqual(['business-3', 'business-1']);
        expect(JSON.stringify(response.sourceSnapshot)).toBe(before);
        expect(normalizeRequirementInfoReviewValues({ ...restored, collaborationBusinessIds: [] }).collaborationBusinessIds).toEqual([]);
        expect(resolveRequirementInfoReviewValues(response, {
            actualProposer: '', followerUserIds: [], collaborationBusinessIds: [],
        }).collaborationBusinessIds).toEqual(['business-3']);
    });

    it('does not restore a lead business or duplicate an existing collaboration from current data', () => {
        const response = detail();
        response.sourceSnapshot!.editableFields = values({ collaborationBusinessIds: ['business-1'] });
        const fallback = { actualProposer: '', followerUserIds: [], collaborationBusinessIds: ['business-1'] };
        expect(resolveRequirementInfoReviewValues(response, fallback).collaborationBusinessIds).toEqual(['business-1']);
        response.sourceSnapshot!.editableFields = values({ leadBusinessId: 'business-1', collaborationBusinessIds: [] });
        expect(resolveRequirementInfoReviewValues(response, fallback).collaborationBusinessIds).toEqual([]);
    });

    it('does not rewrite completed review history from current collaboration data', () => {
        const response = detail({ reviewStatus: 'completed', taskStatus: 'completed', confirmation: {
            confirmedValues: values({ collaborationBusinessIds: [] }), confirmedBy: { userId: 'u1', userName: 'User' }, confirmedAt: '2026-10-16T00:00:00Z',
        } });
        expect(resolveRequirementInfoReviewValues(response, {
            actualProposer: '', followerUserIds: [], collaborationBusinessIds: ['business-1'],
        }).collaborationBusinessIds).toEqual([]);
        response.confirmation = null;
        expect(resolveRequirementInfoReviewValues(response, {
            actualProposer: '', followerUserIds: [], collaborationBusinessIds: ['business-1'],
        }).collaborationBusinessIds).toEqual(['business-3']);
    });

    it('reads current sites without changing source classifications or completed conclusions', () => {
        const confirmed = values({ requirementType: '其它', complexity: 'L2', clientTypes: ['web'], sites: ['MAIN'] });
        const input = detail({
            reviewStatus: 'completed', latestSites: ['AU', 'UK'],
            confirmation: { confirmedValues: confirmed, confirmedBy: { userId: 'u1', userName: 'User' }, confirmedAt: '2026-08-17T01:00:00Z' },
        });
        expect(resolveRequirementInfoReviewValues(input)).toMatchObject({ requirementType: '其它', complexity: 'L2', clientTypes: ['web'], sites: ['AU', 'UK'] });
        expect(input.confirmation?.confirmedValues).toEqual(confirmed);
        expect(input.sourceSnapshot?.editableFields).toEqual(values());
    });

    it('keeps six-field AI suggestions unchanged while current empty sites remain manual', () => {
        const input = detail({
            aiSuggestion: { values: { title: 'AI标题', description: 'AI描述', priority: 'P0', complexity: 'L4', requirementType: '其它', clientTypes: ['APP'] }, reasons: {}, signals: [] },
            latestSites: [],
        });
        expect(resolveRequirementInfoReviewValues(input)).toMatchObject({ complexity: 'L4', requirementType: '其它', clientTypes: ['APP'], sites: [] });
    });

    it('falls back to current requirement sites for older snapshots that omitted sites', () => {
        const historic = { ...values() } as Partial<RequirementInfoReviewValues>;
        delete historic.sites;
        const input = detail();
        input.sourceSnapshot!.editableFields = historic as RequirementInfoReviewValues;
        expect(resolveRequirementInfoReviewValues(input, { actualProposer: '', followerUserIds: [], sites: ['TR'] }).sites).toEqual(['TR']);
    });
    it('uses AI values for six reviewed fields and preserves all hidden association values', () => {
        const resolved = resolveRequirementInfoReviewValues(detail({
            aiSuggestion: {
                values: {
                    title: 'AI 标题',
                    description: '',
                    priority: 'P1',
                    complexity: 'L3',
                    requirementType: 'AI/网关/成本中心/内部工具',
                    clientTypes: ['APP', 'H5'],
                },
                reasons: {},
                signals: [],
            },
        }));

        expect(resolved.title).toBe('AI 标题');
        expect(resolved.description).toBe('原始描述');
        expect(resolved.clientTypes).toEqual(['APP', 'H5']);
        expect(resolved.relatedVersionsText).toBe('v1');
        expect(resolved.testPlansText).toBe('plan-1');
    });

    it('uses confirmed values when reopening a completed review', () => {
        const resolved = resolveRequirementInfoReviewValues(detail({
            taskStatus: 'completed',
            reviewStatus: 'completed',
            confirmation: {
                confirmedValues: values({ title: '最终标题' }),
                confirmedBy: { userId: 'u1', userName: 'User' },
                confirmedAt: '2026-08-17T01:00:00Z',
            },
        }));

        expect(resolved.title).toBe('最终标题');
    });

    it('uses current requirement fallbacks for historical confirmations without the new fields', () => {
        const historicalConfirmedValues: Partial<RequirementInfoReviewValues> = values();
        delete historicalConfirmedValues.actualProposer;
        delete historicalConfirmedValues.followerUserIds;
        const resolved = resolveRequirementInfoReviewValues(detail({
            taskStatus: 'completed',
            reviewStatus: 'completed',
            confirmation: {
                confirmedValues: historicalConfirmedValues as RequirementInfoReviewValues,
                confirmedBy: { userId: 'u1', userName: 'User' },
                confirmedAt: '2026-08-17T01:00:00Z',
            },
        }), {
            actualProposer: '历史实际提出人',
            followerUserIds: ['watcher-legacy'],
        });

        expect(resolved.actualProposer).toBe('历史实际提出人');
        expect(resolved.followerUserIds).toEqual(['watcher-legacy']);
    });

    it('falls back to current requirement proposer and watchers when the source snapshot missed them', () => {
        const resolved = resolveRequirementInfoReviewValues(detail(), {
            actualProposer: '业务方张三',
            followerUserIds: ['watcher-1', 'watcher-2'],
        });

        expect(resolved.actualProposer).toBe('业务方张三');
        expect(resolved.followerUserIds).toEqual(['watcher-1', 'watcher-2']);
    });
});

describe('validateRequirementInfoReviewValues', () => {
    it('requires valid sites at confirmation and rejects mixed NONE values', () => {
        expect(validateRequirementInfoReviewValues(values()).sites).toBeUndefined();
        expect(validateRequirementInfoReviewValues(values({ sites: [] })).sites).toBe('请选择所属站点');
        expect(validateRequirementInfoReviewValues(values({ sites: ['NONE'] })).sites).toBeUndefined();
        expect(validateRequirementInfoReviewValues(values({ sites: ['NONE', 'MAIN'] })).sites).toBe('不涉及不能与具体站点同时选择');
        expect(validateRequirementInfoReviewValues(values({ sites: ['unknown'] })).sites).toBe('请选择有效的所属站点');
        expect(normalizeRequirementInfoReviewValues(values({ sites: [' AU ', 'AU', '', 'UK'] })).sites).toEqual(['AU', 'UK']);
    });

    it('makes NONE exclusive while letting multiple concrete sites be selected and removed', () => {
        expect(toggleRequirementInfoReviewSiteSelection(['MAIN', 'AU'], 'NONE')).toEqual(['NONE']);
        expect(toggleRequirementInfoReviewSiteSelection(['NONE'], 'TR')).toEqual(['TR']);
        expect(toggleRequirementInfoReviewSiteSelection(['MAIN'], 'AU')).toEqual(['MAIN', 'AU']);
        expect(toggleRequirementInfoReviewSiteSelection(['MAIN', 'AU'], 'AU')).toEqual(['MAIN']);
        expect(toggleRequirementInfoReviewSiteSelection(['NONE'], 'NONE')).toEqual([]);
        expect(formatRequirementInfoReviewSites(['MAIN', 'AU'])).toBe('主站、AU');
        expect(formatRequirementInfoReviewSites(['NONE'])).toBe('不涉及');
    });
    it('allows initiating and collaboration businesses to be empty', () => {
        const input = values({
            initiatingBusinessId: '',
            collaborationBusinessIds: ['business-1', 'business-2'],
        });

        expect(normalizeRequirementInfoReviewValues(input).collaborationBusinessIds).toEqual(['business-1']);
        expect(validateRequirementInfoReviewValues(input).initiatingBusinessId).toBeUndefined();
        expect(validateRequirementInfoReviewValues(values({ collaborationBusinessIds: [] })).collaborationBusinessIds)
            .toBeUndefined();
    });

    it('keeps a newly selected initiator but removes a newly selected lead from collaboration values', () => {
        const input = values({
            initiatingBusinessId: 'business-1',
            leadBusinessId: 'business-2',
            collaborationBusinessIds: ['business-2', 'business-3'],
        });

        expect(updateRequirementInfoReviewBusinessIdentity(input, 'leadBusinessId', 'business-3'))
            .toMatchObject({
                leadBusinessId: 'business-3',
                collaborationBusinessIds: ['business-2'],
            });
        expect(updateRequirementInfoReviewBusinessIdentity(input, 'initiatingBusinessId', 'business-3').collaborationBusinessIds)
            .toEqual(['business-3']);
        expect(normalizeRequirementInfoReviewValues(values({ collaborationBusinessIds: ['business-1', 'business-2', 'business-1'] })).collaborationBusinessIds)
            .toEqual(['business-1']);
    });

    it('keeps initiating business and hides only lead business from information-review collaboration options', () => {
        const options = [{
            value: 'parent-1',
            label: '父业务线',
            children: [
                { value: 'business-1', label: '发起业务线' },
                { value: 'business-2', label: '主导业务线' },
                { value: 'business-3', label: '协作业务线' },
            ],
        }];

        expect(filterRequirementInfoReviewCollaborationOptions(options, 'business-2'))
            .toEqual([{
                value: 'parent-1',
                label: '父业务线',
                children: [{ value: 'business-1', label: '发起业务线' }, { value: 'business-3', label: '协作业务线' }],
            }]);
        expect(options[0].children).toHaveLength(3);
    });
});

describe('reconcileRequirementInfoReviewBusinessValues', () => {
    const options = [{
        value: 'space-1',
        label: '空间一',
        nonSelectable: true,
        children: [{
            value: 'business-parent',
            label: '一级业务线',
            children: [{ value: 'business-lead', label: '主导业务线' }],
        }],
    }];

    it('removes every business value that is absent from the selectable business tree', () => {
        const result = reconcileRequirementInfoReviewBusinessValues(values({
            initiatingBusinessId: 'deleted-initiating-uuid',
            leadBusinessId: 'business-lead',
            collaborationBusinessIds: [
                'business-parent',
                'deleted-collaboration-uuid',
                'business-lead',
            ],
        }), options);

        expect(result.values).toMatchObject({
            initiatingBusinessId: '',
            leadBusinessId: 'business-lead',
            collaborationBusinessIds: ['business-parent'],
        });
        expect(result.removedInvalidBusiness).toBe(true);
        expect(result.removedInvalidVisibleBusiness).toBe(true);
    });

    it('keeps valid initiating, lead, and collaboration values without reporting cleanup', () => {
        const result = reconcileRequirementInfoReviewBusinessValues(values({
            initiatingBusinessId: 'business-parent',
            leadBusinessId: 'business-lead',
            collaborationBusinessIds: [],
        }), options);

        expect(result.values).toMatchObject({
            initiatingBusinessId: 'business-parent',
            leadBusinessId: 'business-lead',
            collaborationBusinessIds: [],
        });
        expect(result.removedInvalidBusiness).toBe(false);
    });

    it('clears an invalid required lead business so the reviewer must select it again', () => {
        const result = reconcileRequirementInfoReviewBusinessValues(values({
            initiatingBusinessId: 'business-parent',
            leadBusinessId: 'deleted-lead-uuid',
            collaborationBusinessIds: [],
        }), options);

        expect(result.values.leadBusinessId).toBe('');
        expect(result.removedInvalidBusiness).toBe(true);
        expect(result.removedInvalidVisibleBusiness).toBe(true);
    });

    it('does not report a visible cleanup when only the hidden initiating business is invalid', () => {
        const result = reconcileRequirementInfoReviewBusinessValues(values({
            initiatingBusinessId: 'deleted-initiating-uuid',
            leadBusinessId: 'business-lead',
            collaborationBusinessIds: [],
        }), options);

        expect(result.values.initiatingBusinessId).toBe('');
        expect(result.removedInvalidBusiness).toBe(true);
        expect(result.removedInvalidVisibleBusiness).toBe(false);
    });
});

describe('formatRequirementInfoReviewOriginalValue', () => {
    it('formats scalar, list, and empty snapshot values for the AI tooltip', () => {
        expect(formatRequirementInfoReviewOriginalValue('P2')).toBe('P2');
        expect(formatRequirementInfoReviewOriginalValue(['web', 'APP'])).toBe('web、APP');
        expect(formatRequirementInfoReviewOriginalValue('  ')).toBe('未填写');
        expect(formatRequirementInfoReviewOriginalValue([])).toBe('未填写');
    });

    it('formats complexity codes with their full display labels', () => {
        expect(formatRequirementInfoReviewComplexity('L1')).toBe('L1 配置/文案/参数级');
        expect(formatRequirementInfoReviewComplexity('L4')).toBe('L4 建站/专项级');
    });

    it('displays the BE machine value as 服务端 without changing the stored value', () => {
        expect(formatRequirementInfoReviewClientType('BE')).toBe('服务端');
        expect(formatRequirementInfoReviewClientTypes(['web', 'BE'])).toBe('Web、服务端');
        expect(formatRequirementInfoReviewClientType('服务端')).toBe('服务端');
    });

    it('extracts accessible text from supported rich-text structures', () => {
        expect(formatRequirementInfoReviewRichTextOriginalValue(
            '<h2>标题</h2><p>正文 &amp; 补充</p><ul><li>事项</li></ul>'
                + '<p><img src="/preview.png" alt="流程图"></p>'
                + '<div data-w-e-type="todo"><input type="checkbox" checked>完成项</div>',
        )).toBe('标题\n正文 & 补充\n事项\n[图片：流程图]\n[已勾选]完成项');
        expect(formatRequirementInfoReviewRichTextOriginalValue('<p><br></p>')).toBe('未填写');
    });
});

describe('isRequirementInfoReviewProcessing', () => {
    it('keeps retry polling active while the optimistic attempt is queued', () => {
        expect(isRequirementInfoReviewProcessing(detail({
            reviewStatus: 'running',
            aiStatus: 'queued',
            error: null,
        }))).toBe(true);
    });

    it('stops polling after AI reaches a terminal state', () => {
        expect(isRequirementInfoReviewProcessing(detail({ aiStatus: 'failed' }))).toBe(false);
        expect(isRequirementInfoReviewProcessing(detail({ aiStatus: 'succeeded' }))).toBe(false);
    });
});

describe('information-review follower options', () => {
    it('keeps a selected searched user after the visible query returns to its first page', () => {
        const remembered = mergeRequirementInfoReviewSelectOptions([], [{
            value: 'user-outside-first-page',
            label: '搜索到的用户',
            avatarUrl: '/avatar.png',
        }]);
        const visibleFirstPage = [{ value: 'user-1', label: '首屏用户' }];

        const options = ensureRequirementInfoReviewSelectedOptions(
            mergeRequirementInfoReviewSelectOptions(remembered, visibleFirstPage),
            ['user-outside-first-page'],
        );

        expect(options).toContainEqual({
            value: 'user-outside-first-page',
            label: '搜索到的用户',
            avatarUrl: '/avatar.png',
        });
        expect(mergeRequirementInfoReviewSelectOptions(remembered, [{
            value: 'user-outside-first-page',
            label: 'user-outside-first-page',
        }])).toContainEqual({
            value: 'user-outside-first-page',
            label: '搜索到的用户',
            avatarUrl: '/avatar.png',
        });
    });

    it('adds a safe fallback option for a selected id whose user details are still loading', () => {
        expect(ensureRequirementInfoReviewSelectedOptions([], ['user-pending']))
            .toEqual([{ value: 'user-pending', label: 'user-pending' }]);
    });
});

it('manual review uses original saved values even when an AI suggestion is present', () => {
    const manual = detail({
        aiStatus: '',
        aiSuggestion: { values: { title: 'AI标题', description: 'AI描述', priority: 'P0', complexity: 'L4', requirementType: '其它', clientTypes: ['APP'] }, reasons: {}, signals: [] },
        currentRound: { roundId: 'manual-1', roundNo: 2, status: 'pending_confirm', manualFallback: false, manualReview: true },
    });
    expect(resolveRequirementInfoReviewValues(manual)).toEqual(values());
    expect(isRequirementInfoReviewProcessing(manual)).toBe(false);
});

it('unconfirmed manual review reads live title and description, leaving other fields on the snapshot', () => {
    const current = detail({
        currentRound: { roundId: 'manual-1', roundNo: 1, status: 'pending_confirm', manualFallback: false, manualReview: true },
        latestContent: { title: '外侧新标题', description: '外侧新描述' },
    });
    expect(resolveRequirementInfoReviewValues(current)).toMatchObject({ title: '外侧新标题', description: '外侧新描述', priority: 'P2' });
    expect(resolveRequirementInfoReviewValues({ ...current, currentRound: { ...current.currentRound!, manualReview: false } }).description).toBe('外侧新描述');
    expect(resolveRequirementInfoReviewValues({ ...current, reviewStatus: 'completed', confirmation: { confirmedValues: values({ description: '已确认描述' }) } as RequirementInfoReviewDetail['confirmation'] }).description).toBe('已确认描述');
});


it('refresh preserves a locally edited description and its original conflict baseline while syncing untouched title', () => {
    const merged = reconcileManualReviewContent(
        { title: '旧标题', description: '审查页手动描述' },
        { title: '旧标题', description: '旧描述' },
        { title: '外侧新标题', description: '外侧新描述' },
        { title: false, description: true },
    );
    expect(merged.content).toEqual({ title: '外侧新标题', description: '审查页手动描述' });
    expect(merged.expected).toEqual({ title: '外侧新标题', description: '旧描述' });
});

it('legacy AI pending confirmation syncs content while preserving other AI suggestions', () => {
    const current = detail({
        latestContent: { title: '最新标题', description: '最新描述' },
        aiSuggestion: { values: { title: 'AI标题', description: 'AI描述', priority: 'P0', complexity: 'L4', requirementType: '其它', clientTypes: ['APP'] }, reasons: {}, signals: [] },
    });
    expect(resolveRequirementInfoReviewValues(current)).toMatchObject({ title: '最新标题', description: '最新描述', priority: 'P0', complexity: 'L4', clientTypes: ['APP'] });
});

it('failed AI manual fallback uses live content and preserves local edits on refresh', () => {
    const current = detail({
        aiStatus: 'failed',
        currentRound: { roundId: 'round-1', roundNo: 1, status: 'pending_confirm', manualReview: false, manualFallback: true },
        latestContent: { title: '1233333', description: '最新描述' },
        error: { code: 'AI_EXECUTION_TIMEOUT', message: 'AI execution timed out', retryable: false },
    });
    const resolved = resolveRequirementInfoReviewValues(current);
    expect(resolved).toMatchObject({ title: '1233333', description: '最新描述', priority: 'P2' });
    expect(isRequirementInfoReviewProcessing(current)).toBe(false);
    const refreshed = reconcileManualReviewContent(
        { ...resolved, description: '审查页未提交描述' },
        current.latestContent,
        { title: '再次修改标题', description: '外侧再次修改描述' },
        { title: false, description: true },
    );
    expect(refreshed.content).toEqual({ title: '再次修改标题', description: '审查页未提交描述' });
    expect(refreshed.expected).toEqual({ title: '再次修改标题', description: '最新描述' });
});

describe('live independently editable basic-information fields', () => {
    it('lets raw NULL values retain AI suggestions and explicit empties override them', () => {
        const input = detail({
            aiSuggestion: { values: { title: 'AI标题', description: 'AI描述', priority: 'P0', complexity: 'L4', requirementType: '交易产品/订单/策略', clientTypes: ['APP'] }, reasons: {}, signals: [] },
            latestInfoFields: { requirementType: null, complexity: null, clientTypes: null },
        });
        expect(resolveRequirementInfoReviewValues(input)).toMatchObject({ requirementType: '交易产品/订单/策略', complexity: 'L4', clientTypes: ['APP'], title: 'AI标题', priority: 'P0' });
        input.latestInfoFields = { requirementType: '', complexity: '', clientTypes: [] };
        expect(resolveRequirementInfoReviewValues(input)).toMatchObject({ requirementType: '', complexity: '', clientTypes: [], title: 'AI标题', priority: 'P0' });
    });
    it('shows the current three fields on completed reviews while retaining the confirmed snapshot and all other fields', () => {
        const confirmed = values();
        const input = detail({
            reviewStatus: 'completed', taskStatus: 'completed',
            latestInfoFields: { requirementType: '交易产品/订单/策略', complexity: 'L4', clientTypes: ['BE'] },
            confirmation: { confirmedValues: confirmed, confirmedBy: { userId: 'u1', userName: 'User' }, confirmedAt: '2026-08-17T01:00:00Z' },
        });
        expect(resolveRequirementInfoReviewValues(input)).toEqual({ ...confirmed, requirementType: '交易产品/订单/策略', complexity: 'L4', clientTypes: ['BE'] });
        expect(input.confirmation?.confirmedValues).toEqual(confirmed);
        expect(input.sourceSnapshot!.editableFields).toEqual(values());
        expect(input.reviewStatus).toBe('completed');
    });
    it('shows saved three fields even before a source snapshot exists', () => {
        expect(resolveRequirementInfoReviewValues(detail({ sourceSnapshot: null, latestInfoFields: { requirementType: '其它', complexity: 'L3', clientTypes: ['APP'] } }))).toMatchObject({ requirementType: '其它', complexity: 'L3', clientTypes: ['APP'], title: '', priority: '' });
    });
});

it('compares nullable raw information baselines without treating NULL as an explicit empty selection', () => {
    expect(requirementInfoFieldEqual(null, '')).toBe(false);
    expect(requirementInfoFieldEqual(null, [])).toBe(false);
    expect(requirementInfoFieldEqual(null, null)).toBe(true);
    expect(requirementInfoFieldEqual(['APP', 'web'], ['web', 'APP'])).toBe(true);
    expect(requirementInfoFieldEqual(['APP'], ['web'])).toBe(false);
});
