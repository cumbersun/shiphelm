import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';
import type { QueryPlatformFilterNode, QueryPlatformSchema, QueryViewDto } from '@/api/queryPlatformApi';
import type { EntityKind, EntityViewConfig } from '@/components/advanced-entity/advancedEntityTypes';
import { applyFixedViewScope } from './queryViewManagementModel';
import { serializeQueryPlatformFilter, parseQueryPlatformFilter } from '@/components/advanced-entity/queryPlatformFilterModel';

const fixtures: Array<{ entity: string; filter: QueryPlatformFilterNode }> = JSON.parse(readFileSync(new URL('../../../../backend/internal/queryviews/testdata/filter_roundtrip.json', import.meta.url), 'utf8'));
const evidencePath = process.env.QUERY_VIEWS_SCHEMA_EVIDENCE;
const schemas: Record<string, QueryPlatformSchema> = evidencePath ? JSON.parse(readFileSync(evidencePath, 'utf8')) : {};
const kinds: Record<string, EntityKind> = { project: 'projects', requirement: 'requirements', mission: 'tasks', bug: 'bugs', feedback: 'feedbacks' };
const context = { spaceId: 'owner-space', currentUserId: 'actor' };
// Compare semantic ASTs: the frontend canonicalizes logic casing and unwraps singleton groups.
const canonical = (node: QueryPlatformFilterNode): unknown => node.field ? { ...node, ...(node.value && typeof node.value === 'object' && !Array.isArray(node.value) ? { value: canonical(node.value as QueryPlatformFilterNode) } : {}) } : { ...node, logic: node.logic?.toLowerCase(), children: node.children?.map(canonical) };

for (const fixture of fixtures) {
    test(`${fixture.entity}: create/edit/reopen/save-as snapshots and quick filters preserve expanded AST`, { skip: !evidencePath && 'export current Schema with TestQueryViewExpandedFilterFixtureSchema first' }, async () => {
        const { buildCreateViewPayload, buildPatchViewPayload, buildQueryEntitySearchRequest, buildQueryEntityGroupsRequest, mapQuerySchemaToFields, mapQueryViewDto } = await import('./requirementManagementQueryAdapter');
        const { buildQueryViewQuickFilterPayload, composeQueryViewQuickFilterConfig, parseQueryViewQuickFilter } = await import('./queryViewQuickFilterModel');
        const fields = mapQuerySchemaToFields(schemas[fixture.entity]);
        const filter = parseQueryPlatformFilter(fixture.filter);
        const config: EntityViewConfig = { filter, pageSize: 20, keyword: 'temporary search' };
        const create = buildCreateViewPayload({ entity: kinds[fixture.entity], name: '保存回归', visibility: 'space', config, spaceIds: ['visible-space'], management: { sourceSpaceId: 'source-space' } as never }, context, fields, fixture.entity);
        assert.deepEqual(canonical(create.filter!), canonical(fixture.filter));
        assert.equal(JSON.stringify(create).includes('temporary search'), false);
        const dto = { ...JSON.parse(JSON.stringify(create)), id: 'source-view', createdBy: 'actor', createdAt: 1, updatedAt: 1, permissions: { canWrite: true } } as QueryViewDto;
        const reopened = mapQueryViewDto(dto, context, new Map(), kinds[fixture.entity]);
        const patch = buildPatchViewPayload({ config: reopened.config }, context, fields, reopened, fixture.entity);
        assert.deepEqual(canonical(patch.filter!), canonical(fixture.filter));
        // Detail save-as uses this same patch snapshot; mutating the draft never edits the source.
        const original = JSON.stringify(dto);
        const nextConfig: EntityViewConfig = { ...reopened.config, filter: { type: 'group', logic: 'and', children: [reopened.config.filter!, { type: 'condition', field: fixture.entity === 'project' ? 'name' : 'title', op: 'contains', value: '草稿' }] } };
        const snapshot = buildPatchViewPayload({ config: nextConfig }, context, fields, reopened, fixture.entity);
        assert.notDeepEqual(snapshot.filter, patch.filter);
        assert.equal(JSON.stringify(dto), original);
        const invalid: EntityViewConfig = { ...reopened.config, filter: { type: 'group', logic: 'or', children: [reopened.config.filter!, { type: 'condition', field: fixture.entity === 'project' ? 'name' : 'title', op: 'contains', value: '' }] } };
        assert.throws(() => buildPatchViewPayload({ config: invalid }, context, fields, reopened, fixture.entity), /未填写完整/);
        assert.throws(() => buildCreateViewPayload({ entity: kinds[fixture.entity], name: '无效条件', visibility: 'space', config: invalid }, context, fields, fixture.entity), /未填写完整/);
        const legacy = parseQueryPlatformFilter({ field: 'legacy_field', operator: 'legacy_compare', value: { opaque: [1, '旧值'] } });
        const legacyPatch = buildPatchViewPayload({ config: { ...reopened.config, filter: legacy } }, context, fields, reopened, fixture.entity);
        assert.deepEqual(legacyPatch.filter, { field: 'legacy_field', operator: 'legacy_compare', value: { opaque: [1, '旧值'] } });
        const relation = fields.find((field) => field.related);
        if (relation) {
            const raw = { field: relation.key, operator: 'any', value: { field: 'legacy_child', operator: 'legacy_compare', value: ['opaque'] } };
            const legacyRelated = buildPatchViewPayload({ config: { ...reopened.config, filter: parseQueryPlatformFilter(raw) } }, context, fields, reopened, fixture.entity);
            assert.deepEqual(legacyRelated.filter, raw);
        }
        const quick = buildQueryViewQuickFilterPayload('快捷条件', filter, fields, 'OR');
        assert.deepEqual(quick.warnings, []);
        assert.deepEqual(canonical(quick.payload.filter), canonical(fixture.filter));
        const quickDto = { ...quick.payload, combineLogic: quick.payload.combineLogic ?? 'AND', id: 'quick', viewId: 'source-view', createdAt: 1, updatedAt: 1, createdBy: 'actor' };
        assert.deepEqual(serializeQueryPlatformFilter(parseQueryViewQuickFilter(quickDto), fields).filter, quick.payload.filter);
        const combined = composeQueryViewQuickFilterConfig(reopened.config, quickDto);
        const input = { config: combined, spaceId: 'source-space', page: 1, pageSize: 20, currentUserId: 'actor' };
        const search = buildQueryEntitySearchRequest(fixture.entity, input, fields);
        const groups = buildQueryEntityGroupsRequest(fixture.entity, { ...input, config: { ...combined, groupBy: [fixture.entity === 'project' ? 'status' : 'created_at'] } }, fields);
        assert.deepEqual(search.warnings, []);
        assert.deepEqual(groups.request.filter, search.request.filter);
        assert.equal(JSON.stringify(dto), original);
        // Fixed membership remains an intersection with the full user-configured AST.
        const scoped = applyFixedViewScope(search.request.filter, { viewType: 'fixed', itemIds: ['item-a'] } as never);
        assert.deepEqual(scoped.children?.[0], search.request.filter);
        assert.deepEqual(scoped.children?.[1], { field: 'id', operator: 'in', value: ['item-a'] });
        const clear = buildPatchViewPayload({ config: { ...reopened.config, filter: undefined } }, context, fields, reopened, fixture.entity);
        assert.deepEqual(clear.filter, {});
    });
}
