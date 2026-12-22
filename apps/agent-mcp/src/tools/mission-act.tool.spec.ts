import { describe, expect, it, vi } from 'vitest';
import { MissionActTool } from './mission-act.tool';
import { AgentWriteExecutor } from './write-tool-executor.service';
import { PendingConfirmationStore } from './confirmation/pending-confirmation.store';
import { WriteConfirmationService } from './confirmation/write-confirmation.service';
import { userContext } from '../auth/user-context';
import { toolCallContext } from '../mcp/tool-call-context';
const id='11111111-1111-4111-8111-111111111111';
const args={mission_id:id,action:'save_result',result:'passed',expected_result_version:0};
describe('MissionActTool',()=>{
    it.each([
        {expected_result_version: -1},
        {expected_result_version: Number.MAX_SAFE_INTEGER + 1},
        {expected_result_version: 0.5},
    ])('rejects invalid or lossy versions before confirmation %j', async invalid => {
        const executor = {execute: vi.fn()};
        const result = await new MissionActTool(executor as never).handle({...args, ...invalid});
        expect(result.isError).toBe(true);
        expect(executor.execute).not.toHaveBeenCalled();
    });
    it('preserves the safe integer boundary without rounding', async () => {
        const executor = {execute: vi.fn().mockResolvedValue({content: []})};
        const boundary = {...args, expected_result_version: Number.MAX_SAFE_INTEGER};
        await new MissionActTool(executor as never).handle(boundary);
        expect(executor.execute).toHaveBeenCalledWith(expect.objectContaining({arguments: boundary}));
    });
    it('passes exact versions and result through the shared confirmed writer',async()=>{
        const executor={execute:vi.fn().mockResolvedValue({content:[]})};
        await new MissionActTool(executor as never).handle(args);
        expect(executor.execute).toHaveBeenCalledWith(expect.objectContaining({tool:'codrive.mission.act',target:{type:'mission',id},arguments:args,method:'POST',path:`/api/agent/missions/${id}/acceptance/result`,confirmSummary:expect.objectContaining({fields:expect.arrayContaining([{label:'验收结果',value:'通过'},{label:'结果版本',value:'0'}])})}));
    });
    it('includes the exemption explanation in confirmed arguments', async () => {
        const executor = {execute: vi.fn().mockResolvedValue({content: []})};
        await new MissionActTool(executor as never).handle({...args, result: 'not_required', explanation: '无需设计'});
        expect(executor.execute).toHaveBeenCalledWith(expect.objectContaining({arguments: expect.objectContaining({result: 'not_required', explanation: '无需设计'}), confirmSummary: expect.objectContaining({fields: expect.arrayContaining([{label: '不需要复验说明', value: '无需设计'}])})}));
    });
    it('routes completion independently without inventing a result',async()=>{
        const executor={execute:vi.fn().mockResolvedValue({content:[]})};
        await new MissionActTool(executor as never).handle({mission_id:id,action:'complete',confirm_missing_result:true,expected_result_version:0});
        expect(executor.execute).toHaveBeenCalledWith(expect.objectContaining({path:`/api/agent/missions/${id}/acceptance/actions`,arguments:expect.objectContaining({action:'complete',confirm_missing_result:true})}));
        expect(executor.execute.mock.calls[0][0].arguments).not.toHaveProperty('result');
    });
    it('does not write before confirmation and rejects parameter drift',async()=>{
        const api={request:vi.fn()};const ids={create:vi.fn(()=> 'act_1793550000000_11111111-1111-4111-8111-111111111111')};
        const gate=new WriteConfirmationService(new PendingConfirmationStore(),{writeConfirmationEnabled:true,mcpWriteConfirmTtlMs:60000} as never);
        const tool=new MissionActTool(new AgentWriteExecutor(api as never,ids as never,gate));
        await userContext.run({userId:'reviewer',token:'token',requestId:'request'},async()=>{
            const first=await tool.handle(args);const envelope=JSON.parse(first.content[0].text);
            expect(envelope.error.code).toBe('CONFIRM_REQUIRED');expect(api.request).not.toHaveBeenCalled();expect(ids.create).not.toHaveBeenCalled();
            const token=envelope.error.details.confirm_token;
            const drifted=await toolCallContext.run({confirmToken:token,rpcRequestId:'rpc',signal:new AbortController().signal},()=>tool.handle({...args,result:'failed'}));
            expect(JSON.parse(drifted.content[0].text).error.code).toBe('CONFIRM_PARAMS_DRIFTED');expect(api.request).not.toHaveBeenCalled();
            api.request.mockResolvedValue({ok:true,status:'succeeded',action_id:'act_1793550000000_11111111-1111-4111-8111-111111111111',result:{mission_id:id,action:'save_result',status:'pending',result:'passed',result_version:1,changed:true},error:null,change_records:[],result_ref:'/api/agent/actions/act_1793550000000_11111111-1111-4111-8111-111111111111/result'});
            const confirmed=await toolCallContext.run({confirmToken:token,rpcRequestId:'rpc',signal:new AbortController().signal},()=>tool.handle(args));
            expect(confirmed.isError).toBeUndefined();expect(api.request).toHaveBeenCalledTimes(1);

        });
    });
    it.each([null, undefined])('requires a durable operation receipt for HTTP success %j',async response=>{
        const api={request:vi.fn().mockResolvedValue(response)};
        const gate=new WriteConfirmationService(new PendingConfirmationStore());
        const executor=new AgentWriteExecutor(api as never,{create:()=> 'act_1793550000000_11111111-1111-4111-8111-111111111111'} as never,gate);
        const result=await new MissionActTool(executor).handle(args);
        expect(result.isError).toBe(true);
        expect(JSON.parse(result.content[0].text).error.code).toBe('DELIVERY_STATUS_UNKNOWN');
    });
    it('rejects unknown privilege fields without reaching the executor',async()=>{
        const executor={execute:vi.fn()};const result=await new MissionActTool(executor as never).handle({...args,canManage:true});
        expect(result.isError).toBe(true);expect(executor.execute).not.toHaveBeenCalled();
    });
});
