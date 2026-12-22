import type {UploadedFileId,UploadResponse,UploadContent} from '@/pages/harness/conversation/reused/core/api/uploads'
import type {Message} from '@/pages/harness/conversation/reused/core/types/thread'
import type {ClarificationCardPayload} from '@/pages/harness/conversation/reused/core/clarification'
export type {Message}
export type TrialContext={threadId:string;expert:string;spaceId:string}
export type RunView={id:string;input:string;status:string;attachments?:(UploadedFileId&{unavailable?:boolean})[];text?:string|null;messages?:Message[];clarification?:ClarificationCardPayload|null;artifacts?:string[];cursor?:number}
export type DisplayEntry={kind:'start'|'text'|'end';id:string;text?:string}|{kind:'message';message:Message}
export type Progress={events:{seq:number;entries:DisplayEntry[]}[];more:boolean}
export type StatusView=RunView&Progress
export type ThreadRow={threadId:string;title:string;updatedAt:string}
export type Space={id:string;name:string}
export type Bridge={initialSpaceId?:string;loadSpaces?:(signal:AbortSignal)=>Promise<Space[]>;previewUpload?:(context:TrialContext,fileId:string,signal:AbortSignal)=>Promise<UploadContent>;downloadUpload?:(context:TrialContext,fileId:string,name:string,isCurrent:()=>boolean)=>Promise<void>;upload?:(context:TrialContext,files:File[],signal:AbortSignal)=>Promise<UploadResponse>;request:<T>(path:string,body:Record<string,unknown>)=>Promise<T>;download:(context:TrialContext,id:string,path:string,isCurrent:()=>boolean)=>Promise<void>}
export type Expert={key:string;name?:string;version:string}
export type Identity={username:string;role:string}
