import {expect,test,vi} from 'vitest';
import {render,screen} from '@testing-library/react';
import {createTaskQueryConfig} from './taskQueryConfig';
import {missionToTask} from './missionTaskGateway';
import {acceptanceResultLabel} from './taskManagementModel';
import type {QueryEntityMetadata} from '../requirementManagementQueryAdapter';
import type {MissionData} from '@/api/taskMissionApi';
const context={spaceId:'s',userId:'u',userName:'我'};
const task=(type:'normal'|'acceptance',result:MissionData['acceptanceResult'])=>missionToTask({
 id:'m',spaceId:'s',missionNo:'MIS-1',taskType:type,acceptanceResult:result,title:'任务',description:'',priority:'P2',status:'pending',iterationId:'',estimateDays:1.5,
 plannedStartAt:null,plannedEndAt:null,startedAt:null,completedAt:null,members:[],businesses:[],createdBy:'u',creator:{userId:'u',memberType:''},updatedBy:'u',createdAt:'2026-11-02T00:00:00Z',updatedAt:'2026-11-02T00:00:00Z',
} satisfies MissionData,context);
test('列表使用显式任务类型和公开结果，普通任务无验收结果不显示未选择',()=>{
 expect(acceptanceResultLabel(task('normal',null))).toBe('—');
 expect(acceptanceResultLabel(task('acceptance',null))).toBe('未选择');
 expect(acceptanceResultLabel(task('acceptance','conditional_passed'))).toBe('条件通过');
});
test('schema 驱动列渲染验收类型和中文结果，不要求返回私有指派与批次',()=>{
 const metadata={fields:[{key:'task_type',sortable:true,groupable:true},{key:'acceptance_result',sortable:true,groupable:true}],schema:{entity:'mission',fieldGroups:[{dataType:'enum',displayName:'字段',description:'',fields:[
 {key:'task_type',label:'任务类型',dataType:'enum',capability:{columnable:true,filterable:true,groupable:true},columnDisplay:{jsonPath:'$.taskType'}},
 {key:'acceptance_result',label:'验收结果',dataType:'enum',capability:{columnable:true,filterable:true,groupable:true},columnDisplay:{jsonPath:'$.acceptanceResult'}},
 ]}]},collaboratorOptions:[],loadFieldOptions:vi.fn()} as unknown as QueryEntityMetadata;
 const config=createTaskQueryConfig(metadata,context);
 const row=task('acceptance','failed');
 const resultColumn=config.columns.find(column=>column.key==='acceptance_result');
 const typeColumn=config.columns.find(column=>column.key==='task_type');
 expect(resultColumn).toBeTruthy();expect(typeColumn).toBeTruthy();
 render(<>{typeColumn!.render?.(row)}{resultColumn!.render?.(row)}</>);
 expect(screen.getByText('验收任务')).toBeTruthy();expect(screen.getByText('不通过')).toBeTruthy();
 expect(row.acceptance).toBeUndefined();
});

test('旧普通任务和未选结果在本地筛选及分组中与展示一致',async()=>{
 const {createTaskManagementConfig}=await import('./taskManagementConfig');
 const legacy={...task('normal',null),id:'normal',taskType:undefined};
 const acceptance={...task('acceptance',null),id:'review'};
 const gateway={list:async()=>[legacy,acceptance]} as unknown as import('./taskManagementGateway').TaskGateway;
 const config=createTaskManagementConfig(gateway,context,{users:[],businessLines:[],iterations:[],canCreate:false});
 const queryContext={spaceId:'s',currentUserId:'u',currentUserName:'我'};
 const ordinary=await config.query({...queryContext,pageSize:20,config:{filter:{type:'group',logic:'and',children:[{type:'condition',field:'taskType',op:'eq',value:'normal'}]}}});
 expect(ordinary.list.map(row=>row.id)).toEqual(['normal']);
 const groups=await config.queryGroups!({...queryContext,config:{groupBy:['acceptanceResult']}});
 expect(groups.groups.some(group=>group.value==='unselected'&&group.count===1)).toBe(true);
});

test('旧视图配置也将无创建人的验收任务显示为 Codrive，普通任务仍为空', async () => {
    const {createTaskManagementConfig} = await import('./taskManagementConfig');
    const config = createTaskManagementConfig({} as import('./taskManagementGateway').TaskGateway, context, {users: [], businessLines: [], iterations: [], canCreate: false});
    const column = config.columns.find(item => item.key === 'creatorId')!;
    const systemTask = {...task('acceptance', null), creatorId: '', creatorName: undefined};
    const ordinaryTask = {...task('normal', null), creatorId: '', creatorName: undefined};
    render(<><div data-testid="system">{column.render!(systemTask)}</div><div data-testid="ordinary">{column.render!(ordinaryTask)}</div></>);
    expect(screen.getByTestId('system').textContent).toBe('Codrive');
    expect(screen.getByTestId('ordinary').textContent).toBe('-');
});
