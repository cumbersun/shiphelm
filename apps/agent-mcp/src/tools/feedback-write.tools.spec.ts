import{describe,it,expect,vi}from'vitest';import{SaveFeedbackTool,ActFeedbackTool}from'./feedback-write.tools';
const id='11111111-1111-4111-8111-111111111111';const detail={id,feedbackNo:'FB-1',version:3,title:'反馈',allowedActions:[],fieldRules:{},blockedReasons:[],participants:[{roleCode:'PD',userId:'old'},{roleCode:'QC',userId:'keep'}]};
describe('feedback write adapters',()=>{
 it('preserves unrelated participants and binds a read version',async()=>{const execute=vi.fn().mockResolvedValue({});await new SaveFeedbackTool({execute}as never,{request:vi.fn().mockResolvedValue(detail)}as never).handle({id:'FB-1',participant_changes:{remove:[{roleCode:'PD',userId:'old'}],add:[{roleCode:'PD',userId:'new'}]}});expect(execute).toHaveBeenCalledWith(expect.objectContaining({arguments:{feedback_id:id,expected_version:3,fields:{participants:[{roleCode:'QC',userId:'keep'},{roleCode:'PD',userId:'new'}]}}}));});
 it('keeps association changes on the native incremental route',async()=>{const execute=vi.fn().mockResolvedValue({});await new ActFeedbackTool({execute}as never,{request:vi.fn().mockResolvedValue(detail)}as never).handle({id:'FB-1',action:'link',fields:{targetType:'bug',targetId:'bug'}});expect(execute).toHaveBeenCalledWith(expect.objectContaining({path:`/api/agent/feedbacks/${id}/links`,arguments:expect.objectContaining({expected_version:3,action:'link'})}));});
});

it('binds deletion to the feedback identity and version',async()=>{
 const execute=vi.fn().mockResolvedValue({});
 await new ActFeedbackTool({execute} as never,{request:vi.fn().mockResolvedValue(detail)} as never).handle({id:'FB-1',action:'delete'});
 expect(execute).toHaveBeenCalledWith(expect.objectContaining({path:'/api/agent/feedbacks/'+id+'/delete',arguments:{feedback_id:id,action:'delete',expected_version:3,fields:{}}}));
});
