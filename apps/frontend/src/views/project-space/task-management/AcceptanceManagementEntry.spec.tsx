import {beforeEach,expect,test,vi} from 'vitest';
import {fireEvent,render,screen,waitFor} from '@testing-library/react';
import {QueryClient,QueryClientProvider} from '@tanstack/react-query';
const api=vi.hoisted(()=>({capabilities:vi.fn(),diagnostics:vi.fn(),people:vi.fn(),manual:vi.fn(),override:vi.fn()}));
vi.mock('@/api/productAcceptanceReviewApi',()=>({getAcceptanceManagementCapabilities:api.capabilities,getAcceptanceDiagnostics:api.diagnostics,searchAcceptanceReviewers:api.people,createManualAcceptanceReview:api.manual,overrideAcceptanceAssignee:api.override}));
import {AcceptanceManagementEntry,acceptanceRequirementID} from './AcceptanceManagementEntry';
const req='11111111-1111-4111-8111-111111111111';
const space='22222222-2222-4222-8222-222222222222';
function mount(){const client=new QueryClient({defaultOptions:{queries:{retry:false},mutations:{retry:false}}});return{client,...render(<QueryClientProvider client={client}><AcceptanceManagementEntry userId="manager"/></QueryClientProvider>)}}
beforeEach(()=>{vi.clearAllMocks();api.capabilities.mockResolvedValue({canManage:true});api.diagnostics.mockResolvedValue({entries:[],hasMore:false});api.people.mockResolvedValue({items:[{value:'reviewer',label:'实际复核人甲',userKey:'reviewer'}],hasMore:false})});
async function open(){fireEvent.click(await screen.findByRole('button',{name:'产品验收复核管理'}));await screen.findByRole('button',{name:'人工新增'})}
test('普通用户不显示管理入口，也不请求异常或人员目录',async()=>{
 api.capabilities.mockResolvedValue({canManage:false});mount();
 await waitFor(()=>expect(api.capabilities).toHaveBeenCalled());
 expect(screen.queryByRole('button',{name:'产品验收复核管理'})).toBeNull();expect(api.diagnostics).not.toHaveBeenCalled();expect(api.people).not.toHaveBeenCalled();
});
test('能力加载失败显示重试，不把失败解释成无管理权限',async()=>{
 api.capabilities.mockRejectedValueOnce(new Error('网络异常')).mockResolvedValue({canManage:true});mount();
 fireEvent.click(await screen.findByRole('button',{name:'验收管理权限加载失败，重试'}));
 await screen.findByRole('button',{name:'产品验收复核管理'});
});
test('异常分页透传游标，已建任务使用自身空间链接，空结果不生成未揭晓提示',async()=>{
 api.diagnostics.mockResolvedValueOnce({entries:[{kind:'selection',id:'1',requirementId:req,spaceId:space,requirementNo:'REQ-1',title:'可见的复核任务',role:'owner',state:'created',missionId:'mission',assignmentVersion:0}],hasMore:true,nextCursor:'opaque-cursor'}).mockResolvedValue({entries:[],hasMore:false});
 mount();await open();
 expect((await screen.findByRole('link',{name:'打开任务处理'})).getAttribute('href')).toBe(`/project-space/tasks?spaceId=${space}&independentTask=mission`);
 fireEvent.click(screen.getByRole('button',{name:'加载更多异常'}));
 await waitFor(()=>expect(api.diagnostics).toHaveBeenLastCalledWith({cursor:'opaque-cursor',pageSize:25},expect.any(AbortSignal)));
 expect(screen.queryByText(/已被抽中/)).toBeNull();
});
test('人工新增提交真实角色人员与原因，网络重试复用幂等键，不传客户端权限',async()=>{
 api.manual.mockRejectedValueOnce(new Error('响应丢失')).mockResolvedValue({selectionId:'selection',missionId:'mission',spaceId:space,mode:'manual',reviewerId:'reviewer',assignmentVersion:0,existing:false});
 mount();await open();fireEvent.click(screen.getByRole('button',{name:'人工新增'}));
 await screen.findByRole('option',{name:'实际复核人甲'});
 fireEvent.change(screen.getByLabelText('需求 ID 或链接'),{target:{value:`https://codrive.test/project-space/requirements-v2?spaceId=${space}&previewRequirementId=${req}`}});
 fireEvent.change(screen.getByLabelText('复核角色'),{target:{value:'leader'}});
 fireEvent.change(screen.getByLabelText('实际复核人'),{target:{value:'reviewer'}});
 fireEvent.change(screen.getByLabelText('操作原因'),{target:{value:'人工质量复核'}});
 fireEvent.click(screen.getByRole('button',{name:'创建验收复核任务'}));await screen.findByText('响应丢失');
 fireEvent.click(screen.getByRole('button',{name:'创建验收复核任务'}));await screen.findByText('已创建验收复核任务。');
 expect(api.manual.mock.calls[0][0]).toEqual({requirementId:req,role:'leader',reviewerId:'reviewer',reason:'人工质量复核',idempotencyKey:expect.any(String)});
 expect(api.manual.mock.calls[0][0].idempotencyKey).toBe(api.manual.mock.calls[1][0].idempotencyKey);
 expect(screen.getByRole('link',{name:'查看任务'}).getAttribute('href')).toContain(`spaceId=${space}`);
});
test('未建单改派带服务器版本，冲突不宣称创建成功且保留原因',async()=>{
 api.diagnostics.mockResolvedValue({entries:[{kind:'selection',id:'selection',selectionId:'selection',requirementId:req,requirementNo:'REQ-1',title:'待处理需求',role:'leader',state:'error',assignmentVersion:7}],hasMore:false});
 api.override.mockRejectedValue(Object.assign(new Error('冲突'),{status:409}));
 mount();await open();fireEvent.click(await screen.findByRole('button',{name:'指派复核人'}));await screen.findByRole('option',{name:'实际复核人甲'});
 fireEvent.change(screen.getByLabelText('实际复核人'),{target:{value:'reviewer'}});fireEvent.change(screen.getByLabelText('操作原因'),{target:{value:'修复指派'}});
 fireEvent.click(screen.getByRole('button',{name:'确认指派'}));await screen.findByText('复核安排已更新，请返回列表刷新后重新选择。');
 expect(api.override).toHaveBeenCalledWith('selection',{reviewerId:'reviewer',reason:'修复指派',expectedVersion:7,idempotencyKey:expect.any(String)});
 expect((screen.getByLabelText('操作原因') as HTMLInputElement).value).toBe('修复指派');expect(screen.queryByText('已创建验收复核任务。')).toBeNull();expect(api.manual).not.toHaveBeenCalled();
});
test('拒绝访问后清除私有记录并重新读取服务端能力',async()=>{
 api.diagnostics.mockRejectedValue(Object.assign(new Error('无权'),{status:403}));api.capabilities.mockResolvedValueOnce({canManage:true}).mockResolvedValue({canManage:false});
 const {client}=mount();await open();
 await waitFor(()=>expect(screen.queryByRole('button',{name:'产品验收复核管理'})).toBeNull());
 expect(client.getQueryData(['acceptance-management','manager','diagnostics'])).toBeUndefined();
});
test('需求链接优先解析需求参数，不误取空间 ID',()=>{
 expect(acceptanceRequirementID(`https://codrive.test/project-space/requirements-v2?spaceId=${space}&previewRequirementId=${req}`)).toBe(req);
 expect(acceptanceRequirementID(`https://codrive.test/board/${req}`)).toBe(req);
 expect(acceptanceRequirementID(`https://codrive.test/project-space/requirements-v2?spaceId=${space}`)).toBeNull();
 expect(acceptanceRequirementID('00000000-0000-0000-0000-000000000000')).toBeNull();
});

test('关闭管理入口移除私有查询缓存，再次打开重新请求',async()=>{
 const {client}=mount();await open();await screen.findByText('暂无待处理异常');
 expect(client.getQueryData(['acceptance-management','manager','diagnostics'])).toBeTruthy();
 fireEvent.click(screen.getByRole('button',{name:'关闭'}));
 await waitFor(()=>expect(client.getQueryData(['acceptance-management','manager','diagnostics'])).toBeUndefined());
 await open();await waitFor(()=>expect(api.diagnostics).toHaveBeenCalledTimes(2));
});

test('隔离候选说明修复后进入后续批次，已建任务缺空间时不提供未建单改派',async()=>{
 api.diagnostics.mockResolvedValue({entries:[{kind:'candidate',id:'candidate',requirementId:req,requirementNo:'REQ-1',title:'缺少依据',state:'quarantined',message:'report_evidence_missing',assignmentVersion:0},{kind:'selection',id:'published',selectionId:'published',missionId:'mission',requirementId:req,requirementNo:'REQ-2',title:'已有任务',state:'created',assignmentVersion:0}],hasMore:false});
 mount();await open();await screen.findByText('缺少 PD 验收完成时的报告依据。');expect(screen.getByText('补齐验收依据或修复资格后进入后续批次。')).toBeTruthy();
 expect(screen.getByText('任务链接暂不可用，请刷新后重试。')).toBeTruthy();expect(screen.queryByRole('button',{name:'指派复核人'})).toBeNull();
});


test('重核异常展示服务端重试进度，不提供人员指派或声称已建单',async()=>{
 api.diagnostics.mockResolvedValue({entries:[
  {kind:'source_change',id:'source',requirementId:req,requirementNo:'REQ-1',title:'待重核需求',state:'error',message:'source_reconciliation_failed',assignmentVersion:0,attempts:2,nextAttemptAt:'2026-11-06T09:02:00Z'},
  {kind:'identity_change',id:'identity',requirementId:req,requirementNo:'REQ-1',title:'待重核需求',state:'error',message:'identity_reconciliation_failed',assignmentVersion:0,attempts:3,nextAttemptAt:'2026-11-06T09:03:00Z'}
 ],hasMore:false});
 mount();await open();
 await screen.findByText('需求重核异常');expect(screen.getByText('人员重核异常')).toBeTruthy();
 expect(screen.getByText('需求资格重核暂未完成，系统将自动重试。')).toBeTruthy();
 expect(screen.getByText('人员变更重核暂未完成，系统将自动重试。')).toBeTruthy();
 expect(screen.getByText('连续失败 2 次。')).toBeTruthy();expect(screen.getByText('连续失败 3 次。')).toBeTruthy();
 expect(document.querySelector('time[datetime="2026-11-06T09:02:00Z"]')?.textContent).toContain('17:02:00');
 expect(screen.queryByRole('button',{name:'指派复核人'})).toBeNull();expect(screen.queryByRole('link',{name:'打开任务处理'})).toBeNull();
 expect(screen.queryByText('已创建验收复核任务。')).toBeNull();
});

test('重核进度缺失或时间无效时不编造重试次数和时间',async()=>{
 api.diagnostics.mockResolvedValue({entries:[{kind:'source_change',id:'source',requirementId:req,requirementNo:'REQ-1',title:'待重核需求',state:'error',message:'source_reconciliation_failed',assignmentVersion:0,nextAttemptAt:'invalid-time'}],hasMore:false});
 mount();await open();await screen.findByText('重试进度暂不可用。');
 expect(document.querySelector('time')).toBeNull();expect(screen.queryByText(/Invalid Date/)).toBeNull();expect(screen.queryByText(/连续失败/)).toBeNull();
});


test('当前通知异常展示自动重试进度并保留原任务导航',async()=>{
 api.diagnostics.mockResolvedValue({entries:[{kind:'delivery',id:'delivery',requirementId:req,spaceId:space,requirementNo:'REQ-1',title:'已有复核任务',role:'owner',state:'error',message:'notification_failed',missionId:'mission',assignmentVersion:0,attempts:2,nextAttemptAt:'2026-11-06T09:05:00Z'}],hasMore:false});
 mount();await open();await screen.findByText('通知投递暂未成功，系统将自动重试。');
 expect(screen.getByText('已尝试 2 次。')).toBeTruthy();expect(document.querySelector('time')?.textContent).toContain('17:05:00');
 expect(screen.getByRole('link',{name:'打开任务处理'}).getAttribute('href')).toBe(`/project-space/tasks?spaceId=${space}&independentTask=mission`);
 expect(screen.queryByRole('button',{name:'指派复核人'})).toBeNull();expect(api.override).not.toHaveBeenCalled();expect(api.manual).not.toHaveBeenCalled();
});

for (const mode of ['manual', 'assign'] as const) {
 for (const exit of ['关闭', '返回列表'] as const) {
  test(`${mode}未保存原因在${exit}前确认，继续填写保留草稿，放弃后清空`, async () => {
   if (mode === 'assign') api.diagnostics.mockResolvedValue({entries:[{kind:'selection',id:'pending',selectionId:'pending',requirementId:req,requirementNo:'REQ-1',title:'待指派',state:'pending',assignmentVersion:2}],hasMore:false});
   const {client}=mount();await open();
   fireEvent.click(await screen.findByRole('button',{name:mode === 'manual' ? '人工新增' : '指派复核人'}));
   fireEvent.change(screen.getByLabelText('操作原因'),{target:{value:'尚未提交的私有处置原因'}});
   fireEvent.click(screen.getByRole('button',{name:exit}));
   await screen.findByRole('dialog',{name:'放弃未保存的处置原因？'});
   fireEvent.click(screen.getByRole('button',{name:'继续填写'}));
   expect((screen.getByLabelText('操作原因') as HTMLInputElement).value).toBe('尚未提交的私有处置原因');
   fireEvent.click(screen.getByRole('button',{name:exit}));
   fireEvent.click(await screen.findByRole('button',{name:exit === '关闭' ? '放弃并关闭' : '放弃并返回'}));
   if (exit === '关闭') {
    await waitFor(()=>expect(client.getQueryData(['acceptance-management','manager','diagnostics'])).toBeUndefined());
    await open();
   }
   fireEvent.click(await screen.findByRole('button',{name:mode === 'manual' ? '人工新增' : '指派复核人'}));
   expect((screen.getByLabelText('操作原因') as HTMLInputElement).value).toBe('');
   expect(api.manual).not.toHaveBeenCalled();expect(api.override).not.toHaveBeenCalled();
  });
 }
}


test('切换身份直接清除未提交原因与放弃确认，不将旧草稿带给新身份', async () => {
 const {client,rerender}=mount();await open();fireEvent.click(screen.getByRole('button',{name:'人工新增'}));
 fireEvent.change(screen.getByLabelText('操作原因'),{target:{value:'旧身份私有原因'}});
 fireEvent.click(screen.getByRole('button',{name:'返回列表'}));
 await screen.findByRole('dialog',{name:'放弃未保存的处置原因？'});
 rerender(<QueryClientProvider client={client}><AcceptanceManagementEntry userId="new-manager"/></QueryClientProvider>);
 await waitFor(()=>expect(screen.queryByRole('dialog',{name:'放弃未保存的处置原因？'})).toBeNull());
 await open();fireEvent.click(screen.getByRole('button',{name:'人工新增'}));
 expect((screen.getByLabelText('操作原因') as HTMLInputElement).value).toBe('');
 expect(client.getQueryData(['acceptance-management','manager','diagnostics'])).toBeUndefined();
 expect(api.manual).not.toHaveBeenCalled();expect(api.override).not.toHaveBeenCalled();
});

test('后端未授予测试能力时隐藏测试台入口', async () => {
 mount();await screen.findByRole('button',{name:'产品验收复核管理'});
 expect(screen.queryByRole('button',{name:'验收测试台'})).toBeNull();
});
test('仅显式授予测试能力的管理账号显示测试台入口', async () => {
 api.capabilities.mockResolvedValue({canManage:true,canTest:true});mount();
 expect(await screen.findByRole('button',{name:'验收测试台'})).toBeTruthy();
});
