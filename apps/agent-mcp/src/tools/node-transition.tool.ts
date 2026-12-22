import { Injectable,Optional } from '@nestjs/common';
import { z,ZodError } from 'zod';
import { AgentApiClient } from '../backend/agent-api-client.service';
import { AgentApiError } from '../backend/agent-api-error';
import { buildConfirmSummary } from './confirmation/confirm-summary';
import type { McpTool,McpToolResult } from './mcp-tool.interface';
import { fromAgentApiError,fromValidationError,internalFailure,toToolResult } from './result';
import { AgentWriteExecutor } from './write-tool-executor.service';
import { stableId,trimmedText,withConfirmToken } from './input-schema';
const nodeTransitionInput={requirement_id:stableId.describe('需求UUID或REQ-编号。'),node_id:stableId.describe('流程节点稳定ID；新动作会重读当前预览。'),transition:z.enum(['complete','rollback','complete_own_part']),completion_note:trimmedText().optional(),preview_token:z.string().optional().describe('省略时读取node_rollback_preview并绑定当前快照。'),rollback_reason:z.enum(['REQUIREMENT_CHANGE','MISTAKE','OTHER']).optional(),reason_detail:z.string().optional()};
const strictNodeTransitionInput=z.object(nodeTransitionInput).strict();
@Injectable()
export class NodeTransitionTool implements McpTool{
 readonly name='codrive.node.transition';
 readonly description='完成指定需求节点、完成本人部分或按当前预览回滚。不开放跳过或强制完成，平台规则未满足返回blockers。rollback/complete_own_part先读取requirement.context node_rollback_preview，确认绑定目标、影响与版本，变化后重新确认。本人完成只标记当前用户，所有部分完成时原生服务可能自动完成节点，以node_status回执为准；回滚保留非审查WI与产物、重置审查，运行中执行须先处理，不隐式取消执行。任何动作失败都不得改用终止需求等其他写操作代替。';
 readonly inputSchema=withConfirmToken(nodeTransitionInput);
 constructor(private readonly executor:AgentWriteExecutor,@Optional() private readonly api?:AgentApiClient){}
 async handle(args:Record<string,unknown>):Promise<McpToolResult>{try{
  const input=strictNodeTransitionInput.parse(args);
  if(input.transition!=='complete'){
   if(!this.api)return toToolResult(internalFailure());
   const context=await this.api.request<Record<string,unknown>>('GET',`/api/agent/requirements/${encodeURIComponent(input.requirement_id)}/context?node=${encodeURIComponent(input.node_id)}&include_sections=node_rollback_preview`);
   const requirement=context.requirement as Record<string,unknown>;const node=context.node as Record<string,unknown>;const preview=node?.rollback_preview as Record<string,unknown>;
   if(typeof requirement?.id!=='string'||typeof node?.node_id!=='string'||typeof preview?.preview_token!=='string')return toToolResult(internalFailure());
   const wire={...input,requirement_id:requirement.id,node_id:node.node_id,preview_token:input.preview_token??preview.preview_token};
   return this.executor.execute({tool:this.name,target:{type:'node',id:node.node_id},arguments:wire,method:'POST',path:`/api/agent/requirements/${encodeURIComponent(requirement.id)}/nodes/${encodeURIComponent(node.node_id)}/${input.transition==='rollback'?'rollback':'own-part'}`,confirmSummary:buildConfirmSummary(input.transition==='rollback'?'回滚节点':'完成本人部分',{...wire,...preview},[['rollback_reason','回滚原因'],['reason_detail','原因说明'],['affected_cards','受影响节点'],['effects','副作用'],['own_part_semantics','本人完成语义']],{extra:[['节点',String(node.title??node.node_id)]]})});
  }
  return this.executor.execute({tool:this.name,target:{type:'node',id:input.node_id},arguments:input,method:'POST',path:`/api/agent/requirements/${encodeURIComponent(input.requirement_id)}/nodes/${encodeURIComponent(input.node_id)}:complete`});
 }catch(e){if(e instanceof ZodError)return toToolResult(fromValidationError(e,strictNodeTransitionInput));if(e instanceof AgentApiError)return toToolResult(fromAgentApiError(e));throw e;}}
}
