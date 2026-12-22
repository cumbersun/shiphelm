import assert from 'node:assert/strict';
import test from 'node:test';
import {
  DEVELOPMENT_DEFAULT_SKILL_KEYS,
  collectLoadedRecommendationSkillIDs,
  emptySelectedSkillState,
  flattenRecommendedSkillPages,
  isDevelopmentExecutionNode,
  reconcileSelectedSkills,
  selectionAfterWorkItemChange,
  selectedSkillStateForKeys,
  selectedSkillSummaries,
  toggleSelectedSkill,
} from './skillRecommendationModel.ts';

test('next recommendation request excludes every loaded skill', () => {
  assert.deepEqual(collectLoadedRecommendationSkillIDs([
    { skills: [{ id: 'a' }, { id: 'b' }] },
    { skills: [{ id: 'c' }] },
  ]), ['a', 'b', 'c']);
});

test('recommended pages keep server order and remove duplicate skills', () => {
  const result = flattenRecommendedSkillPages([
    { skills: [{ id: 'a', name: 'A' }, { id: 'b', name: 'B' }] },
    { skills: [{ id: 'b', name: 'B' }, { id: 'c', name: 'C' }] },
  ]);
  assert.deepEqual(result.map((skill) => skill.id), ['a', 'b', 'c']);
});

test('search, paging and favorite refresh preserve explicit selection', () => {
  assert.deepEqual(selectionAfterWorkItemChange('work-1', 'work-1', ['a', 'b']), ['a', 'b']);
});

test('switching work items resets to automatic mode', () => {
  assert.deepEqual(selectionAfterWorkItemChange('work-1', 'work-2', ['a']), []);
});

test('selected skill snapshot survives search and refresh', () => {
  const selected = toggleSelectedSkill(
    emptySelectedSkillState<{ id: string; skillKey: string; name: string }>(),
    { id: 'a', skillKey: 'alpha', name: 'A' },
  );
  assert.deepEqual(selectedSkillSummaries(selected, []), [
    { id: 'a', skillKey: 'alpha', name: 'A' },
  ]);
});

test('available data refreshes an existing selected snapshot', () => {
  const selected = toggleSelectedSkill(
    emptySelectedSkillState<{ id: string; skillKey: string; name: string }>(),
    { id: 'a', skillKey: 'alpha', name: 'A' },
  );
  const refreshed = reconcileSelectedSkills(selected, [
    { id: 'a', skillKey: 'alpha-v2', name: 'A2' },
  ]);
  assert.equal(refreshed.snapshots.a.skillKey, 'alpha-v2');
  assert.deepEqual(refreshed.ids, ['a']);
});

test('development execution node defaults to the requested skill keys in fixed order', () => {
  assert.equal(isDevelopmentExecutionNode({ nodeTitle: '需求开发' }), true);
  assert.equal(isDevelopmentExecutionNode({ nodeTitle: ' 需求  开发 ' }), true);
  assert.equal(isDevelopmentExecutionNode({ nodeTitle: '代码实现与审查' }), false);

  const selected = selectedSkillStateForKeys([
    { id: 'audit-id', skillKey: 'audit', name: 'Audit' },
    { id: 'pipeline-id', skillKey: 'pipeline', name: 'Pipeline' },
    { id: 'architect-id', skillKey: 'architect', name: 'Architect' },
    { id: 'qa-id', skillKey: 'qa', name: 'QA' },
    { id: 'coder-id', skillKey: 'coder', name: 'Coder' },
  ], DEVELOPMENT_DEFAULT_SKILL_KEYS);

  assert.deepEqual(selected.ids, [
    'pipeline-id',
    'coder-id',
    'qa-id',
    'audit-id',
    'architect-id',
  ]);
});
