import {beforeEach,expect,test,vi} from 'vitest';
import {fireEvent,render,screen,waitFor} from '@testing-library/react';
import {QueryClient,QueryClientProvider,useQuery} from '@tanstack/react-query';
const http=vi.hoisted(()=>({get:vi.fn(),post:vi.fn(),put:vi.fn(),patch:vi.fn()}));
vi.mock('@/utils/request',()=>({request:http}));
vi.mock('@/store/useCurrentUserStore',()=>({useCurrentUserStore:()=>null}));
import {getMission,type MissionData} from '@/api/taskMissionApi';
import {useWorkbenchBoardQuery,workbenchBoardQueryKey} from '@/api/workbenchApi';
import {useActivityTimelineQuery,activityTimelineKey,type ActivityTimelineResponse} from '@/api/activityApi';
import {missionToTask} from './missionTaskGateway';
import {MissionAcceptancePanel} from './MissionAcceptancePanel';
const context={spaceId:'space',userId:'reviewer',userName:'复核人'};
const timestamp='2026-11-06T09:00:00Z';
const initial:MissionData={id:'mission',missionNo:'MIS-1',spaceId:'space',taskType:'acceptance',title:'产品验收复核',description:'https://codrive.test/board/req',priority:'P2',status:'pending',iterationId:'',estimateDays:1.5,plannedStartAt:null,plannedEndAt:null,startedAt:null,completedAt:null,businesses:[],members:[],createdBy:'system',creator:{userId:'system',memberType:''},updatedBy:'system',createdAt:timestamp,updatedAt:timestamp,acceptance:{requirementId:'req',role:'owner',reviewerId:'reviewer',assignmentState:'assigned',result:null,resultVersion:0,canSubmitAcceptance:true,canComplete:true,canManage:true}};
const dto=(status:MissionData['status'],version:number,result:'passed'|null):MissionData=>({...initial,status,updatedAt:new Date(Date.parse(timestamp)+version*1000).toISOString(),acceptanceResult:result,acceptance:{...initial.acceptance!,result,resultVersion:result?1:0,canSubmitAcceptance:status!=='canceled',canComplete:status!=='completed'}});
const transferred:MissionData={...dto('pending',6,'passed'),assigneeUserId:'other',acceptance:{...dto('pending',6,'passed').acceptance!,reviewerId:'other',canSubmitAcceptance:false,canComplete:false}};
const responses=[initial,dto('completed',2,'passed'),dto('in_progress',3,'passed'),dto('completed',4,'passed'),dto('pending',5,'passed'),transferred];
const sourceEvents=[['created'],['created','confirmed','completed'],['created','confirmed','completed'],['created','confirmed','completed'],['created','confirmed','completed'],['created','confirmed','completed']];
let stage=0;
let failRefresh:'board'|'requirement'|'mission'|null=null;
function timeline(objectType:'mission'|'requirement',objectId:string):ActivityTimelineResponse{
 const ids=objectType==='requirement'?sourceEvents[stage]:[`mission-${stage}`];
 return{objectType,objectId,items:ids.map((id,index)=>({id,objectType,objectId,itemType:'system_event',occurredAt:1+index,createdAt:1+index})),hasMore:false,permissions:{canView:true,canComment:true,canCreateTopic:true,canReply:true,canMention:true,canViewSystemEvents:true}};
}
function Harness(){
 const task=useQuery({queryKey:['independent-tasks','space','reviewer','mission'],queryFn:()=>getMission('mission')});
 const board=useWorkbenchBoardQuery();
 const source=useActivityTimelineQuery('requirement','req');
 const events=useActivityTimelineQuery('mission','mission');
 return<>
  <output data-testid="task-status">{task.data?.status}</output>
  <output data-testid="lanes">{board.data?.columns.map(column=>`${column.status}:${column.groups.flatMap(group=>group.cards).map(card=>card.id).join(',')}`).join('|')}</output>
  <output data-testid="source-events">{source.data?.items.map(item=>item.id).join(',')}</output>
  <output data-testid="mission-events">{events.data?.items.map(item=>item.id).join(',')}</output>
  {task.data&&<MissionAcceptancePanel task={missionToTask(task.data,context)} context={context}/>}
 </>;
}
function mount(){
 const client=new QueryClient({defaultOptions:{queries:{retry:false,staleTime:Infinity,gcTime:Infinity},mutations:{retry:false}}});
 const view=render(<QueryClientProvider client={client}><Harness/></QueryClientProvider>);
 return{client,...view};
}
beforeEach(()=>{
 vi.clearAllMocks();stage=0;failRefresh=null;
 http.get.mockImplementation(async(path:string,options?:{params?:{objectType:'mission'|'requirement';objectId:string}})=>{
  if(path==='/api/product-acceptance-review/reviewers')return{data:{items:[{value:'other',label:'其他复核人',userKey:'other'}],hasMore:false}};
  if(path==='/api/missions/mission'){if(failRefresh==='mission')throw new Error('任务刷新失败');return{data:structuredClone(responses[stage])};}
  if(path==='/api/activity/timeline'){if(failRefresh==='requirement'&&options!.params!.objectType==='requirement')throw new Error('需求动态刷新失败');return{data:timeline(options!.params!.objectType,options!.params!.objectId)};}
  throw new Error(`unexpected GET ${path}`);
 });
 http.post.mockImplementation(async(path:string)=>{
  if(path!=='/api/workbench/board/query')throw new Error(`unexpected POST ${path}`);
  if(failRefresh==='board')throw new Error('工作台刷新失败');
  return{data:{generatedAt:timestamp,columns:['pending','in_progress','pending_review','completed'].map(status=>({status,count:0,groups:[],missionCount:stage<5&&responses[stage].status===status?1:0,missions:stage<5&&responses[stage].status===status?[{id:'mission',kind:'mission',taskType:'acceptance',canEdit:false,title:'产品验收复核',status,updatedAt:timestamp,assignee:{id:'reviewer',name:'复核人'}}]:[]}))}};
 });
 http.put.mockImplementation(async()=>{stage=1;return{data:{result:'passed',resultVersion:1,changed:true,status:'completed'}}});
 http.patch.mockImplementation(async()=>{stage++;return{data:structuredClone(responses[stage])}});
});
async function settled(){await waitFor(()=>expect(screen.queryByText('正在保存验收结果…')).toBeNull());}
test('真实缓存串起结果、外部状态更新、重开及外部转派，列状态与当前经办人一致',async()=>{
 const{client}=mount();await screen.findByRole('radio',{name:'通过'});
 await waitFor(()=>expect(screen.getByTestId('lanes').textContent).toBe('pending:mission|in_progress:|pending_review:|completed:'));
 client.setQueryData(['projects','unrelated'],{title:'保留'});
 fireEvent.click(screen.getByRole('radio',{name:'通过'}));
 await waitFor(()=>expect(screen.getByTestId('source-events').textContent).toBe('created,confirmed,completed'));await settled();
 expect(screen.getByTestId('lanes').textContent).toBe('pending:|in_progress:|pending_review:|completed:mission');expect(http.patch).not.toHaveBeenCalled();
 expect(screen.getByTestId('task-status').textContent).toBe('completed');
 expect(screen.queryByRole('button',{name:'开始任务'})).toBeNull();
 stage=2;await client.invalidateQueries({queryKey:['independent-tasks']});await client.invalidateQueries({queryKey:['workbench','board']});await client.invalidateQueries({queryKey:['activity-timeline']});
 await waitFor(()=>expect(screen.getByTestId('lanes').textContent).toBe('pending:|in_progress:mission|pending_review:|completed:'));await settled();
 expect(screen.getByTestId('source-events').textContent).toBe('created,confirmed,completed');
 expect(screen.queryByRole('button',{name:'完成任务'})).toBeNull();
 stage=3;await client.invalidateQueries({queryKey:['independent-tasks']});await client.invalidateQueries({queryKey:['workbench','board']});await client.invalidateQueries({queryKey:['activity-timeline']});
 await waitFor(()=>expect(screen.getByTestId('lanes').textContent).toBe('pending:|in_progress:|pending_review:|completed:mission'));await settled();
 expect(screen.getByTestId('source-events').textContent).toBe('created,confirmed,completed');
 stage=4;await client.invalidateQueries({queryKey:['independent-tasks']});await client.invalidateQueries({queryKey:['workbench','board']});await client.invalidateQueries({queryKey:['activity-timeline']});
 await waitFor(()=>expect(screen.getByTestId('lanes').textContent).toBe('pending:mission|in_progress:|pending_review:|completed:'));await settled();
 expect(screen.getByTestId('source-events').textContent).toBe('created,confirmed,completed');expect(screen.getByTestId('mission-events').textContent).toBe('mission-4');
 stage=5;await client.invalidateQueries({queryKey:['independent-tasks']});await client.invalidateQueries({queryKey:['workbench','board']});await client.invalidateQueries({queryKey:['activity-timeline']});
 await waitFor(()=>expect(screen.getByTestId('lanes').textContent).toBe('pending:|in_progress:|pending_review:|completed:'));await settled();
 expect(screen.getByTestId('source-events').textContent).toBe('created,confirmed,completed');expect(screen.getByTestId('mission-events').textContent).toBe('mission-5');
 expect((screen.getByRole('radio',{name:'通过'})as HTMLInputElement).disabled).toBe(true);expect(screen.queryByRole('button',{name:'完成任务'})).toBeNull();
 expect(http.patch).not.toHaveBeenCalled();
 expect(client.getQueryState(['projects','unrelated'])?.isInvalidated).toBe(false);client.clear();
});
test.each(['board','requirement','mission']as const)('写入成功但 %s 刷新失败会提示，重新加载不重复写入',async(failed)=>{
 const{client}=mount();await screen.findByRole('radio',{name:'通过'});await waitFor(()=>expect(http.post).toHaveBeenCalledTimes(1));
 failRefresh=failed;fireEvent.click(screen.getByRole('radio',{name:'通过'}));
 await screen.findByText('已保存，刷新失败，请重新加载。');
 expect(screen.getByTestId('task-status').textContent).toBe('completed');
 expect((screen.getByRole('radio',{name:'通过'})as HTMLInputElement).checked).toBe(true);expect(http.put).toHaveBeenCalledTimes(1);
 // Another failed reload keeps a recoverable hint and no unhandled promise.
 fireEvent.click(screen.getByRole('button',{name:'重新加载'}));await screen.findByText('刷新失败，请重新加载。');
 failRefresh=null;fireEvent.click(screen.getByRole('button',{name:'重新加载'}));
 await waitFor(()=>expect(screen.queryByText('刷新失败，请重新加载。')).toBeNull());
 await waitFor(()=>{expect(client.getQueryState(workbenchBoardQueryKey('all'))?.status).toBe('success');expect(client.getQueryState(activityTimelineKey('requirement','req'))?.status).toBe('success');});
 expect(http.put).toHaveBeenCalledTimes(1);expect(http.patch).not.toHaveBeenCalled();client.clear();
});


test('验收详情没有指派或取消入口，也不请求人员目录',async()=>{
 const{client}=mount();await screen.findByRole('radio',{name:'通过'});
 expect(screen.queryByRole('button',{name:'指派复核人'})).toBeNull();
 expect(screen.queryByRole('button',{name:'取消任务'})).toBeNull();
 expect(http.get.mock.calls.some(([path])=>path==='/api/product-acceptance-review/reviewers')).toBe(false);
 expect(http.patch).not.toHaveBeenCalled();expect(http.put).not.toHaveBeenCalled();client.clear();
});
