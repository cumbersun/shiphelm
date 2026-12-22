import {beforeEach,expect,test,vi} from 'vitest';
const http=vi.hoisted(()=>({get:vi.fn(),post:vi.fn(),put:vi.fn(),patch:vi.fn(),delete:vi.fn()}));
vi.mock('@/utils/request',()=>({request:http,getApiErrorCode:()=>''}));
import {saveMissionAcceptanceResult,applyMissionAcceptanceAction} from '@/api/taskMissionApi';
beforeEach(()=>vi.clearAllMocks());
test('验收结果只使用 PUT 结果接口，任务动作只使用原 Mission PATCH，路径参数编码',async()=>{
 const result={result:'conditional_passed' as const,expectedVersion:3,idempotencyKey:'result-key'};
 http.put.mockResolvedValue({data:{result:'conditional_passed',resultVersion:4,changed:true}});
 expect(await saveMissionAcceptanceResult('mission/1',result)).toEqual({result:'conditional_passed',resultVersion:4,changed:true});
 expect(http.put).toHaveBeenCalledWith('/api/missions/mission%2F1/acceptance/result',result,{skipErrorToast:true});
 const action={acceptanceAction:'complete' as const,expectedResultVersion:4,idempotencyKey:'complete-key',confirmMissingResult:false};
 http.patch.mockResolvedValue({data:{id:'mission/1',status:'completed'}});
 await applyMissionAcceptanceAction('mission/1',action);
 expect(http.patch).toHaveBeenCalledWith('/api/missions/mission%2F1',action,{skipErrorToast:true});
 expect(http.post).not.toHaveBeenCalled();
});
test('网络和业务错误交给调用方，保留冲突状态与请求幂等键',async()=>{
 const failure=Object.assign(new Error('conflict'),{status:409});http.put.mockRejectedValue(failure);
 await expect(saveMissionAcceptanceResult('m',{result:'failed',expectedVersion:1,idempotencyKey:'stable'})).rejects.toBe(failure);
});

test('属性 PATCH 保留显式 null 和双版本，不混入状态动作或来源',async()=>{
 const {patchMissionAcceptanceMetadata}=await import('@/api/taskMissionApi');
 const input={estimateDays:null,expectedResultVersion:5,idempotencyKey:'metadata'};
 http.patch.mockResolvedValue({data:{id:'m'}});
 await patchMissionAcceptanceMetadata('m',input);
 expect(http.patch).toHaveBeenCalledWith('/api/missions/m',input,{skipErrorToast:true});
});
