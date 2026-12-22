import {afterAll,afterEach,beforeAll,expect,test} from 'vitest';
import {setupServer} from 'msw/node';
import {http,HttpResponse} from 'msw';
import {request} from '@/utils/request';
import {getAcceptanceManagementCapabilities,getAcceptanceDiagnostics,searchAcceptanceReviewers,createManualAcceptanceReview,overrideAcceptanceAssignee,getAcceptanceMissedSchedules,resolveAcceptanceMissedSchedule} from '@/api/productAcceptanceReviewApi';
const origin='https://acceptance-management.test';
const server=setupServer();const previous=request.defaults.baseURL;
const req='11111111-1111-4111-8111-111111111111',person='22222222-2222-4222-8222-222222222222',selection='33333333-3333-4333-8333-333333333333';
beforeAll(()=>{request.defaults.baseURL=origin;server.listen({onUnhandledRequest:'error'})});afterEach(()=>server.resetHandlers());afterAll(()=>{server.close();request.defaults.baseURL=previous});

test('管理读取保留不透明游标和人员选项，使用真实请求封装解包',async()=>{
 server.use(http.get(`${origin}/api/product-acceptance-review/capabilities`,()=>HttpResponse.json({code:200,data:{canManage:true}})),http.get(`${origin}/api/product-acceptance-review/diagnostics`,({request:r})=>{expect(new URL(r.url).searchParams.get('cursor')).toBe('opaque');return HttpResponse.json({code:200,data:{entries:[],hasMore:false}})}),http.get(`${origin}/api/product-acceptance-review/reviewers`,({request:r})=>{expect(new URL(r.url).searchParams.get('keyword')).toBe('Sara');return HttpResponse.json({code:200,data:{items:[{value:person,label:'Sara',userKey:'Sara'}],hasMore:false}})}));
 expect(await getAcceptanceManagementCapabilities()).toEqual({canManage:true});expect(await getAcceptanceDiagnostics({cursor:'opaque',pageSize:25})).toEqual({entries:[],hasMore:false});expect((await searchAcceptanceReviewers({keyword:'Sara'})).items[0].value).toBe(person);
});
test('人工与改派请求仅发送业务字段、版本和幂等键，保留服务端冲突',async()=>{
 const manual={requirementId:req,role:'owner' as const,reviewerId:person,reason:'人工复核',idempotencyKey:'manual'};
 const override={reviewerId:person,reason:'调整人员',expectedVersion:4,idempotencyKey:'override'};
 server.use(http.post(`${origin}/api/product-acceptance-review/manual`,async({request:r})=>{expect(await r.json()).toEqual(manual);return HttpResponse.json({code:200,data:{selectionId:selection,mode:'manual',assignmentVersion:0,existing:false}})}),http.put(`${origin}/api/product-acceptance-review/selections/${selection}/assignee`,async({request:r})=>{expect(await r.json()).toEqual(override);return HttpResponse.json({code:409,message:'版本冲突'},{status:409})}));
 expect(await createManualAcceptanceReview(manual)).toMatchObject({mode:'manual',existing:false});await expect(overrideAcceptanceAssignee(selection,override)).rejects.toMatchObject({status:409});
});

test('旧漏跑接口退役时明确透传410，不解释成空列表或处置成功',async()=>{
 server.use(http.get(`${origin}/api/product-acceptance-review/missed-schedules`,()=>HttpResponse.json({code:410,message:'功能已移除'},{status:410})),http.put(`${origin}/api/product-acceptance-review/missed-schedules/${selection}/handling`,()=>HttpResponse.json({code:410,message:'功能已移除'},{status:410})));
 await expect(getAcceptanceMissedSchedules({state:'pending'})).rejects.toMatchObject({status:410});
 await expect(resolveAcceptanceMissedSchedule(selection,{reason:'旧客户端',expectedVersion:0,idempotencyKey:'old'})).rejects.toMatchObject({status:410});
});
test('旧漏跑权限和退役错误透传，取消不解释为空数据',async()=>{
 server.use(http.get(`${origin}/api/product-acceptance-review/missed-schedules`,()=>HttpResponse.json({code:403,message:'权限变化'},{status:403})),http.put(`${origin}/api/product-acceptance-review/missed-schedules/${selection}/handling`,()=>HttpResponse.json({code:410,message:'功能已移除'},{status:410})));
 await expect(getAcceptanceMissedSchedules({state:'pending'})).rejects.toMatchObject({status:403});
 await expect(resolveAcceptanceMissedSchedule(selection,{reason:'处理',expectedVersion:0,idempotencyKey:'key'})).rejects.toMatchObject({status:410});
 const cancel=new AbortController();cancel.abort();
 await expect(getAcceptanceMissedSchedules({state:'pending'},cancel.signal)).rejects.toBeTruthy();
 await expect(resolveAcceptanceMissedSchedule(selection,{reason:'处理',expectedVersion:0,idempotencyKey:'key'},cancel.signal)).rejects.toBeTruthy();
});
