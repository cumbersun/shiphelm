import {afterAll, afterEach, beforeAll, expect, test} from 'vitest';
import {setupServer} from 'msw/node';
import {http, HttpResponse} from 'msw';
import {request} from '@/utils/request';
import {actTestBench, getTestBenchPage, getTestBenchSettings} from '@/api/acceptanceTestBenchApi';
const origin='https://acceptance-testbench.test';
const base=`${origin}/api/product-acceptance-review/testbench`;
const server=setupServer();const previous=request.defaults.baseURL;
beforeAll(()=>{request.defaults.baseURL=origin;server.listen({onUnhandledRequest:'error'});});
afterEach(()=>server.resetHandlers());afterAll(()=>{server.close();request.defaults.baseURL=previous;});
test('真实传输封装保留查询字段、分页、分组 JSON 与结果解包',async()=>{
 const row={id:'row',state:'selected',group:{Percent:30,Population:10,DistinctPDs:6,Requested:3,Actual:3,PDShortfall:0,SharedPDShortfall:0}};
 server.use(http.get(base,({request:r})=>{const params=new URL(r.url).searchParams;
  if(params.get('kind')==='settings')return HttpResponse.json({code:200,data:{ready:true,schedule:'17:00',initialWeekStart:'2026-11-02',automaticEnabled:false}});
  expect(Object.fromEntries(params)).toEqual({kind:'selections',runId:'batch-1',cursor:'cursor-1'});
  return HttpResponse.json({code:200,data:{entries:[row],hasMore:true,nextCursor:'row'}});
 }));
 expect((await getTestBenchSettings()).ready).toBe(true);
 expect(await getTestBenchPage({kind:'selections',runId:'batch-1',cursor:'cursor-1'})).toEqual({entries:[row],hasMore:true,nextCursor:'row'});
});
test('动作提交不修改批次身份，环境关闭和冲突保留为错误',async()=>{
 server.use(http.post(`${base}/actions`,async({request:r})=>{expect(await r.json()).toEqual({action:'resume',runId:'batch-1'});return HttpResponse.json({code:409,message:'处理中'},{status:409});}),http.get(base,()=>HttpResponse.json({code:404,message:'已关闭'},{status:404})));
 await expect(actTestBench({action:'resume',runId:'batch-1'})).rejects.toMatchObject({status:409});
 await expect(getTestBenchPage({kind:'runs'})).rejects.toMatchObject({status:404});
});
