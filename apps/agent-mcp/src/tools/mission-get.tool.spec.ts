import { describe, expect, it, vi } from 'vitest';
import { MissionGetTool } from './mission-get.tool';
const id = '11111111-1111-4111-8111-111111111111';
const acceptance = { requirementId: 'req', role: 'owner', reviewerId: 'reviewer', assignmentState: 'assigned', result: null, resultVersion: 3, canSubmitAcceptance: true, canComplete: true, canManage: false, canEditMetadata: true, canManageDocuments: true };
const detail = { id, missionNo: 'MIS-0012', title: '复核', status: 'pending', taskType: 'acceptance', acceptanceResult: null, acceptance };
describe('MissionGetTool', () => {
 it('reads Mission with versions and server capabilities', async () => {
  const api = { request: vi.fn().mockResolvedValue(detail) };
  const result = await new MissionGetTool(api as never).handle({ mission_id: id });
  expect(api.request).toHaveBeenCalledWith('GET', '/api/agent/missions/'+id);
  expect(result.isError).toBeUndefined();
  const body = JSON.parse(result.content[0].text);
  expect(body.result.acceptance).toEqual(acceptance);
  expect(body.result.frozenFacts).toBeUndefined();
 });
 it.each([{mission_id:123}, {mission_id: id, canManage: true}, {id, mission_id:id}, {}])('rejects invalid input %j', async input => {
  const api={request:vi.fn()}; const result=await new MissionGetTool(api as never).handle(input);
  expect(result.isError).toBe(true); expect(api.request).not.toHaveBeenCalled();
 });
 it.each([
  {...detail, frozenFacts: {secret: true}},
  {...detail,id:'22222222-2222-4222-8222-222222222222'},
  {...detail,missionVersion: Number.MAX_SAFE_INTEGER+1},
  {...detail,missionVersion: 0, acceptance: {...acceptance, missionVersion: 0}},
  {...detail,missionVersion: 0, taskType: 'normal', acceptance: undefined},
  {...detail,acceptance:undefined},
  {...detail,acceptance:{...acceptance,canComplete:undefined}},
  {...detail,acceptance:{...acceptance,missionVersion:8}},
  {...detail,acceptance:{...acceptance,result:'passed'}},
 ])('rejects mismatched or unsafe backend contract',async data=>{
  const result=await new MissionGetTool({request:vi.fn().mockResolvedValue(data)} as never).handle({mission_id:id});
  expect(result.isError).toBe(true);
 });
 it('reads not_required with its saved explanation', async () => {
  const data = {...detail, acceptanceResult:'not_required', acceptance:{...acceptance, result:'not_required', explanation:'无需方案'}};
  const result = await new MissionGetTool({request:vi.fn().mockResolvedValue(data)} as never).handle({mission_id:id});
  expect(result.isError).toBeUndefined();
  expect(JSON.parse(result.content[0].text).result.acceptance.explanation).toBe('无需方案');
 });
 it('reads normal Mission without acceptance capabilities',async()=>{
  const result=await new MissionGetTool({request:vi.fn().mockResolvedValue({...detail,taskType:'normal',acceptance:undefined})} as never).handle({mission_id:id});
  expect(result.isError).toBeUndefined();
 });
});
