import { Injectable } from '@nestjs/common';
import { z,ZodError } from 'zod';
import { AgentApiClient } from '../backend/agent-api-client.service';
import { AgentApiError } from '../backend/agent-api-error';
import { AgentWriteExecutor } from './write-tool-executor.service';
import { feedbackGetResult } from './business-read.tools';
import { entityRefMatches } from './entity-ref';
import { withConfirmToken } from './input-schema';
import { buildConfirmSummary } from './confirmation/confirm-summary';
import { fromAgentApiError,fromValidationError,internalFailure,toToolResult } from './result';
import type { McpTool,McpToolResult } from './mcp-tool.interface';
const participant=z.object({roleCode:z.string(),userId:z.string()}).strict();
const saveInput={id:z.string().optional(),expected_version:z.number().int().optional(),space_id:z.string().optional(),feedback_type:z.enum(['suggestion','issue']).optional(),feedback_source:z.enum(['客户','问题转建议','咨询转建议']).optional().describe('建议类反馈新建必填，问题类反馈省略。'),title:z.string().optional(),feedback_info:z.string().optional().describe('反馈正文，沿用页面富文本；只在明确新建或修改正文时传，不写操作说明。'),business_id:z.string().optional(),attributes:z.record(z.unknown()).optional().describe('创建必填site、clientTypes、tagIds数组；tagIds恰好一项。先用enum.list entity_type=feedback读取attributes.site/attributes.clientTypes/attributes.tagIds的item_key，按用户意思选择，不猜默认；协作业务线用collaborationBusinessIds。修改时省略整个attributes保留，传入按正式完整属性DTO保存。'),user_info:z.record(z.unknown()).optional(),participant_changes:z.object({add:z.array(participant).optional(),remove:z.array(participant).optional()}).strict().optional().describe('增量修改角色/用户对；未点名的参与人保留。'),attachment_ids:z.array(z.string()).optional(),node_data:z.record(z.unknown()).optional().describe('仅当前合法模块草稿，按feedback.get的fieldRules填写，不等于提交评估。'),clear_links:z.boolean().optional()};
const actInput={id:z.string(),expected_version:z.number().int().optional(),action:z.string().describe('正式allowedActions中的code；关联增量还支持link/unlink/create_bug/create_requirement。不得用任务状态代替反馈流转。'),fields:z.record(z.unknown()).optional().describe('工作流动作的正式fields；link用targetType/targetId，派生Bug/需求用各自正式创建字段。'),link_id:z.string().optional().describe('unlink需要反馈单返回的link ID。')};
async function read(api:AgentApiClient,ref:string){const parsed=feedbackGetResult.safeParse(await api.request('GET',`/api/agent/feedbacks/${encodeURIComponent(ref)}`));return parsed.success&&entityRefMatches(ref,parsed.data.id,parsed.data.feedbackNo)?parsed.data:null;}
function fail(error:unknown,schema:z.ZodTypeAny):McpToolResult{if(error instanceof ZodError)return toToolResult(fromValidationError(error,schema));if(error instanceof AgentApiError)return toToolResult(fromAgentApiError(error));throw error;}
@Injectable()
export class SaveFeedbackTool implements McpTool{
 readonly name='codrive.feedback.save';readonly inputSchema=withConfirmToken(saveInput);
 readonly description='创建反馈单或按版本保存草稿。无id创建，有id只修改明确字段；正文feedback_info。先读feedback.get的动态规则/版本，省略字段保留；participant_changes按角色/用户增量，不清空其他人。node_data保存当前模块，不推进阶段；提交、暂停、恢复、退回用feedback.act。默认当前页面空间；创建需要反馈类型、标题、正文和主业务线及正式属性。权限、确认、幂等、审计和外部通知沿用原生反馈事务；成功不代表通知已送达。';
 constructor(private readonly executor:AgentWriteExecutor,private readonly api:AgentApiClient){}
 async handle(args:Record<string,unknown>):Promise<McpToolResult>{const schema=z.object(saveInput).strict();try{
  const input=schema.parse(args);const current=input.id?await read(this.api,input.id):null;if(input.id&&!current)return toToolResult(internalFailure());
  const fields:Record<string,unknown>={};const keys:Record<string,string>={space_id:'spaceId',feedback_type:'feedbackType',feedback_source:'feedbackSource',title:'title',feedback_info:'description',business_id:'businessId',attributes:'attributes',user_info:'userInfo',attachment_ids:'attachmentIds',node_data:'nodeData',clear_links:'clearLinks'};
  for(const [source,dest]of Object.entries(keys))if(input[source as keyof typeof input]!==undefined)fields[dest]=input[source as keyof typeof input];
  if(input.participant_changes){
   type Participant=z.infer<typeof participant>;
   const key=({roleCode,userId}:Participant)=>roleCode+'\0'+userId;
   const people=new Map<string,Participant>();
   const existing=Array.isArray(current?.participants)?current.participants:[];
   for(const raw of existing){const parsed=participant.passthrough().safeParse(raw);if(parsed.success){const {roleCode,userId}=parsed.data;const item={roleCode,userId};people.set(key(item),item);}}
   for(const item of input.participant_changes.remove??[])people.delete(key(item));
   for(const item of input.participant_changes.add??[])people.set(key(item),item);
   fields.participants=[...people.values()];
  }
  return this.executor.execute({tool:this.name,target:{type:'feedback',id:current?.id??'new'},arguments:current?{feedback_id:current.id,expected_version:input.expected_version??current.version,fields}:{fields},method:current?'PATCH':'POST',path:current?`/api/agent/feedbacks/${encodeURIComponent(current.id)}/draft`:'/api/agent/feedbacks',confirmSummary:buildConfirmSummary(current?'保存反馈草稿':'创建反馈单',fields,[['title','标题'],['description','反馈正文'],['feedbackSource','建议来源'],['participants','参与人'],['nodeData','当前模块草稿']],{longTextKeys:new Set(['description']),extra:current?[['反馈单',`${current.feedbackNo} ${current.title??''}`]]:[]})});
 }catch(error){return fail(error,schema);}}
}
@Injectable()
export class ActFeedbackTool implements McpTool{
 readonly name='codrive.feedback.act';readonly inputSchema=withConfirmToken(actInput);
 readonly description='删除反馈单使用 delete，保留关联需求和 Bug。执行正式反馈工作流合法动作，或增量link/unlink关联、create_bug/create_requirement派生对象。先读feedback.get，按allowedActions/fieldRules与期望版本填写；不猜阶段、评估结论或角色。派生复用原生Bug/需求创建、当前空间与业务线双写；不重复创建来绕过错误。确认绑定动作、版本与字段，原生事务内同时提交业务/幂等回执/Agent审计；结果不明用action.result核对。';
 constructor(private readonly executor:AgentWriteExecutor,private readonly api:AgentApiClient){}
 async handle(args:Record<string,unknown>):Promise<McpToolResult>{const schema=z.object(actInput).strict();try{const input=schema.parse(args);const current=await read(this.api,input.id);if(!current)return toToolResult(internalFailure());
  if (input.action === 'delete' && (input.link_id || Object.keys(input.fields ?? {}).length)) return toToolResult(fromValidationError(new ZodError([{code:'custom',path:['fields'],message:'删除反馈只接受目标和版本'}]),schema));
  const suffix:Record<string,string>={delete:'delete',link:'links',unlink:`links/${encodeURIComponent(input.link_id??'')}`,create_bug:'bugs',create_requirement:'requirements'};
  return this.executor.execute({tool:this.name,target:{type:'feedback',id:current.id},arguments:{feedback_id:current.id,expected_version:input.expected_version??current.version,action:input.action,...(input.link_id?{link_id:input.link_id}:{}),fields:input.fields??{}},method:input.action==='unlink'?'DELETE':'POST',path:`/api/agent/feedbacks/${encodeURIComponent(current.id)}/${suffix[input.action]??'actions'}`,confirmSummary:buildConfirmSummary(input.action==='delete'?'删除反馈单（保留关联 Bug 和需求）':`反馈单 ${input.action}`,input.fields??{},Object.keys(input.fields??{}).map(k=>[k,k] as [string,string]),{extra:[['反馈单',`${current.feedbackNo} ${current.title??''}`],['期望版本',String(input.expected_version??current.version)]]})});
 }catch(error){return fail(error,schema);}}
}
