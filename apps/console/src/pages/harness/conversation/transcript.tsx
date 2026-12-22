import {memo,useMemo,useRef,useState} from 'react'
import {Check,ChevronDown,ChevronRight,Copy,Download,Loader2,MessageCircle} from '@/pages/harness/conversation/icons'
import {buildTurns} from '@/pages/harness/conversation/reused/core/utils/build-turns'
import {useRafCoalesced} from '@/pages/harness/conversation/reused/core/hooks/use-raf-coalesced'
import {useStickToBottom} from '@/pages/harness/conversation/reused/core/hooks/use-stick-to-bottom'
import {AttachmentImage} from '@/pages/harness/conversation/reused/components/chat/attachment-image'
import {StreamText} from '@/pages/harness/conversation/reused/components/chat/stream-text'
import {AskUserInputCard} from '@/pages/harness/conversation/reused/components/chat/interrupt/ask-user-input-card'
import {DebugToolStep,Dot} from '@/pages/harness/conversation/reused/components/chat/turns/process-timeline'
import {isPlanTool} from '@/pages/harness/conversation/reused/core/utils/classify'
import {runMessages} from './live-fold'
import type {RunView} from './types'
import type {Turn} from '@/pages/harness/conversation/reused/core/types/turn'

/** Limen's turn fold owns message grouping; its timeline and Markdown own rendering. */
export function Transcript({runs,threadKey,onDownload,onUploadDownload}:{runs:RunView[];threadKey:string;onUploadDownload?:(fileId:string,name:string)=>Promise<void>;onDownload?:(id:string,path:string)=>Promise<void>}){
 const viewport=useRef<HTMLDivElement>(null),{atBottom,scrollToBottom}=useStickToBottom(viewport)
 const active=runs.some(r=>['queued','running'].includes(r.status))
 const messages=useMemo(()=>runs.flatMap(runMessages),[runs])
 const painted=useRafCoalesced(messages,active,threadKey)
 const turns=useMemo(()=>buildTurns(painted),[painted])
 return <div className="transcript-wrap"><div className="transcript-scroll" ref={viewport}><div className="transcript-content">
  {!runs.length?<div className="chat-welcome"><MessageCircle size={28}/><h2>开始与专家对话</h2><p>选择专家后直接提问，例如“我的 Bug”</p><span>使用你当前登录的身份与权限</span></div>:null}
  {turns.map((turn,index)=><TurnView key={turn.id??index} turn={turn} run={runs[index]} threadKey={threadKey} onUploadDownload={onUploadDownload} onDownload={onDownload}/>)}</div></div>
  {!atBottom&&<button className="scroll-bottom" onClick={scrollToBottom} aria-label="回到最新消息"><ChevronDown size={18}/></button>}
 </div>
}
const TurnView=memo(function TurnView({turn,run,onDownload,onUploadDownload,threadKey}:{turn:Turn;run:RunView;threadKey:string;onUploadDownload?:(fileId:string,name:string)=>Promise<void>;onDownload?:(id:string,path:string)=>Promise<void>}){
 const [open,setOpen]=useState(false),[copied,setCopied]=useState(false)
 const live=['running','queued'].includes(run.status)
 const tools=turn.steps.filter(s=>s.kind==='tool'),steps=turn.steps.filter(s=>s.kind!=='tool'||s.toolCall.name!=='ask_user_input')
 const expanded=open||live
 const text=turn.terminal.filter(b=>b.kind==='text').map(b=>b.text).join('\n\n')
 return <article className="chat-turn">
  <div className="human-bubble">{String(turn.human.content)}{run.attachments?.length?<div className="message-attachments">{run.attachments.map(file=><div key={file.file_id}>{file.unavailable?<span>附件已不可用</span>:<>{/\.(png|jpe?g|gif|webp)$/i.test(file.filename??'')&&file.path?<AttachmentImage threadId={threadKey} path={file.path} fileId={file.file_id} filename={file.filename??'图片'} size={file.size??0}/>:null}{onUploadDownload?<Artifact path={file.filename??'附件'} download={()=>onUploadDownload(file.file_id,file.filename??'附件')}/>:<span>{file.filename??'附件'}</span>}</>}</div>)}</div>:null}</div>
  <div className="assistant-label"><span className="assistant-avatar">✦</span><span>专家</span></div>
  {!!steps.length&&<div className="process-capsule"><button className="process-toggle" onClick={()=>setOpen(v=>!v)} aria-expanded={expanded}>
    {live?<Loader2 size={14} className="animate-spin"/>:<Check size={14}/>}<span>{live?'正在处理…':`已完成 ${tools.length} 步`}</span><ChevronRight size={14} className={expanded?'rotate-90':''}/></button>
    {expanded&&<div className="process-timeline">{steps.map((step,index)=><div key={step.kind==='tool'?step.toolCall.id??index:index}>
     {step.kind==='tool'?<><DebugToolStep step={step}/>{step.result?.status==='error'&&<p className="tool-error">工具返回错误；展开查看结果</p>}</>:step.kind==='narration'?<p className="text-muted-foreground text-sm py-1.5">{step.text}</p>:null}
    </div>)}</div>}
  </div>}
  {turn.plan&&<details className="plan-card"><summary>执行计划</summary><ol>{turn.plan.items.map(item=><li key={item.id} data-state={item.status}>{item.title}<span>{({pending:'待处理',running:'进行中',done:'已完成',failed:'失败'})[item.status]}</span></li>)}</ol></details>}
  <div className="assistant-content">{turn.terminal.map((block,index)=>block.kind==='text'?<StreamText key={index} text={block.text} streaming={live&&index===turn.terminal.length-1}/>:null)}</div>
  {!live&&text&&<button className="copy-answer" onClick={()=>void navigator.clipboard.writeText(text).then(()=>{setCopied(true);setTimeout(()=>setCopied(false),1400)})}>{copied?<Check size={13}/>:<Copy size={13}/>} {copied?'已复制':'复制'}</button>}
  {run.clarification&&<details className="clarification-history"><summary>提问记录 · {run.clarification.questions.length} 项</summary><AskUserInputCard questions={run.clarification.questions} readOnly clarificationType={run.clarification.clarification_type} context={run.clarification.context}/></details>}
  {run.artifacts?.length&&onDownload?<div className="artifact-list">{run.artifacts.map(path=><Artifact key={path} path={path} download={()=>onDownload(run.id,path)}/>)}</div>:null}
  {live&&!turn.terminal.length&&!steps.length&&<p className="chat-loading"><Loader2 size={15} className="animate-spin"/>专家正在处理…</p>}
  {!live&&!['completed'].includes(run.status)&&<p className="chat-error">{run.status==='cancelled'?'已停止生成':'本次执行未完成'}；已执行的工具操作不会撤销，请核对结果</p>}
 </article>
})
function Artifact({path,download}:{path:string;download:()=>Promise<void>}){
 const [busy,setBusy]=useState(false),[error,setError]=useState('')
 return <div><button disabled={busy} className="artifact-button" onClick={async()=>{setBusy(true);setError('');try{await download()}catch(error){setError(error instanceof Error?error.message:'下载失败，请重试')}finally{setBusy(false)}}}><Download size={15}/>{path.split('/').at(-1)}{busy?' · 正在读取…':''}</button>{error&&<p role="alert" className="chat-error">{error}；可重试下载，不会重新执行专家</p>}</div>
}
