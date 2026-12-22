import { Select } from '@/components/ui/select';
import {useCallback,useEffect,useMemo,useRef,useState} from 'react'
import {Plus,PanelLeft,X,Search,Send,Square,Loader2,RefreshCw,Paperclip} from '@/pages/harness/conversation/icons'
import {AskUserInputCard} from '@/pages/harness/conversation/reused/components/chat/interrupt/ask-user-input-card'
import {USER_DISMISS_CARD_MESSAGE} from '@/pages/harness/conversation/reused/core/clarification'
import {useFileUpload,type FileInMessage} from '@/pages/harness/conversation/reused/core/hooks/use-file-upload'
import {QueryClient,QueryClientProvider} from '@tanstack/react-query'
import {AttachmentContentContext} from '@/pages/harness/conversation/reused/components/chat/attachment-image'
import {FilePreviewBar} from '@/pages/harness/conversation/reused/components/chat/file-preview-bar'
import type {UploadsConfig} from '@/pages/harness/conversation/reused/core/api/uploads'
import {Transcript} from './transcript'
import {applyProgress} from './live-fold'
import type {Bridge,Expert,Identity,RunView,StatusView,ThreadRow,TrialContext,Space} from './types'
const waiting=(run:RunView)=>['queued','running'].includes(run.status)
const contextKey=(context:TrialContext)=>JSON.stringify([context.expert,context.spaceId,context.threadId])
/** Adapts Limen's conversation lifecycle to the existing authenticated ISH admission/Worker API. */
export function Trial({bridge,experts,identity,selection,portalContainer,routeContext,onNavigate}:{bridge:Bridge;experts:Expert[];identity:Identity;selection?:{key:string;revision:number};portalContainer?:HTMLElement;routeContext?:TrialContext;onNavigate?:(context:TrialContext,replace:boolean)=>void}){
 const [queryClient]=useState(()=>new QueryClient())
 useEffect(()=>()=>queryClient.clear(),[queryClient])
 const [expert,setExpert]=useState(routeContext?.expert??selection?.key??experts[0]?.key??''),[spaceId,setSpace]=useState(()=>bridge.loadSpaces?'':routeContext?.spaceId??bridge.initialSpaceId??''),[threadId,setThread]=useState<string>(()=>crypto.randomUUID())
 const routeKey=routeContext?contextKey(routeContext):'',routeRef=useRef(routeKey),pendingRoute=useRef(routeContext),[routeRevision,setRouteRevision]=useState(0)
 const [spaces,setSpaces]=useState<Space[]>([]),[spacesLoading,setSpacesLoading]=useState(!!bridge.loadSpaces),[spacesError,setSpacesError]=useState(''),[spacesRetry,retrySpaces]=useState(0)
 const spaceReady=!spacesLoading&&!spacesError
 useEffect(()=>{
  if(!bridge.loadSpaces)return
  const controller=new AbortController();setSpacesLoading(true);setSpacesError('')
  void bridge.loadSpaces(controller.signal).then(rows=>{if(controller.signal.aborted)return;setSpaces(rows);if(pendingRoute.current?.threadId&&pendingRoute.current.spaceId&&!rows.some(row=>row.id===pendingRoute.current!.spaceId)){setSpacesError('此对话的空间当前不可见，请核对入口或重试');return}setSpace(rows.find(row=>row.id===bridge.initialSpaceId)?.id??'')}).catch(()=>{if(!controller.signal.aborted)setSpacesError('无法加载可见空间，请重试')}).finally(()=>{if(!controller.signal.aborted)setSpacesLoading(false)})
  return()=>controller.abort()
 },[bridge.loadSpaces,bridge.initialSpaceId,spacesRetry])
 const [runs,setRuns]=useState<RunView[]>([]),[threads,setThreads]=useState<ThreadRow[]>([]),[query,setQuery]=useState('')
 const [input,setInput]=useState(''),[error,setError]=useState(''),[busy,setBusy]=useState(false),[sidebar,setSidebar]=useState(false),[before,setBefore]=useState<string|null>(null),[moreThreads,setMoreThreads]=useState(false)
 const epoch=useRef(0),runsRef=useRef(runs),contextRef=useRef<TrialContext>({threadId,expert,spaceId}),inputRef=useRef<HTMLTextAreaElement>(null)
 const admitted=useRef<{threadId:string;expert:string;spaceId:string;input:string;requestId:string;attachments?:FileInMessage[]}|null>(null)
 function navigate(context:TrialContext,replace=false){
  pendingRoute.current=undefined
  const key=contextKey(context)
  if(key===routeRef.current)return
  routeRef.current=key;onNavigate?.(context,replace)
 }
 useEffect(()=>{
  if(!routeContext||routeKey===routeRef.current)return
  routeRef.current=routeKey;pendingRoute.current=routeContext
  setExpert(routeContext.expert);setSpace(routeContext.spaceId);setRouteRevision(value=>value+1)
 },[routeKey])
 useEffect(()=>()=>{epoch.current++},[])
 runsRef.current=runs;contextRef.current={threadId,expert,spaceId}
 const uploadApi=useMemo(()=>({fetchConfig:()=>bridge.request<UploadsConfig>('trial/uploads/config',{threadId,expert,spaceId}),upload:(files:File[],signal:AbortSignal)=>{if(!bridge.upload)throw new Error('此环境尚未接入附件上传');return bridge.upload({threadId,expert,spaceId},files,signal)}}),[bridge,threadId,expert,spaceId])
 const uploads=useFileUpload({api:uploadApi,scope:`${identity.username}:${expert}:${spaceId}:${threadId}`,onError:setError}),[accept,setAccept]=useState('')
 useEffect(()=>{let live=true;if(spaceReady&&bridge.upload)void uploads.getAcceptString().then(value=>{if(live)setAccept(value)}).catch(error=>{if(live)setError(error instanceof Error?error.message:'无法读取附件配置')});return()=>{live=false}},[spaceReady,bridge.upload,uploads.getAcceptString])
 const addFiles=(files:File[])=>{if(!spaceReady||busy||active||resume||admitted.current)return;setError('');const current=epoch.current;void uploads.addFiles(files).catch(error=>{if(current===epoch.current)setError(error instanceof Error?error.message:'附件处理失败')})}
 const [resume,setResume]=useState<string|null>(null)
 const active=runs.find(waiting),pendingCard=!active?runs.at(-1)?.clarification:null
 useEffect(()=>{if(!expert&&experts[0])setExpert(experts[0].key)},[expert,experts])
 useEffect(()=>{if(selection&&selection.key!==expert)setExpert(selection.key)},[selection])
 useEffect(()=>{if(!sidebar)return;const escape=(event:KeyboardEvent)=>{if(event.key==='Escape')setSidebar(false)};window.addEventListener('keydown',escape);return()=>window.removeEventListener('keydown',escape)},[sidebar])
 const list=useCallback(async(offset=0)=>{
  if(!expert||!spaceReady)return
  const current=epoch.current,result=await bridge.request<{threads:ThreadRow[];more:boolean}>('trial/threads',{threadId:crypto.randomUUID(),expert,spaceId,offset})
  if(current===epoch.current){setThreads(previous=>offset?[...new Map([...previous,...result.threads].map(row=>[row.threadId,row])).values()]:result.threads);setMoreThreads(result.more)}
 },[bridge,expert,spaceId,spaceReady])
 useEffect(()=>{
  epoch.current++;setThread(crypto.randomUUID());setRuns([]);setThreads([]);setBefore(null);setResume(null);setError('');setBusy(false);admitted.current=null
  const current=epoch.current
  if(spaceReady){
   const target=pendingRoute.current
   if(target?.expert===expert&&target.spaceId===spaceId){pendingRoute.current=undefined;if(target.threadId)void openThread(target.threadId)}
   void list().catch(e=>{if(current===epoch.current)setError(e.message)})
  }
  return()=>{epoch.current++}
 },[expert,spaceId,list,routeRevision])
 const patch=(id:string,update:(r:RunView)=>RunView)=>setRuns(rows=>rows.map(r=>r.id===id?update(r):r))
 const follow=useCallback(async(id:string,context:TrialContext,current:number)=>{
  let cursor=0
  while(current===epoch.current){
   try{
    const state=await bridge.request<StatusView>('trial/status',{...context,id,after:cursor})
    if(current!==epoch.current)return
    patch(id,run=>{
     const next=applyProgress(run,state);cursor=next.cursor??cursor
     return state.more?next:state.status==='completed'?{...next,status:state.status,text:state.text,messages:state.messages,clarification:state.clarification,artifacts:state.artifacts}:waiting(state)?{...next,status:state.status}:{...next,status:state.status}
    })
    // Cursor advances independently of React's deferred state updater.
    cursor=Math.max(cursor,...state.events.map(e=>e.seq))
    if(!state.more&&!waiting(state)){setResume(null);void list().catch(()=>{});return}
    await new Promise(resolve=>setTimeout(resolve,state.more?0:250))
   }catch(e){if(current===epoch.current){setError(e instanceof Error?e.message:'连接中断，可继续查看同一运行');setResume(id)}return}
  }
 },[bridge,list])
 async function openThread(id:string){
  const current=++epoch.current;setBusy(true);setError('');setResume(null);admitted.current=null
  const context={threadId:id,expert,spaceId}
  try{
   const page=await bridge.request<{turns:RunView[];before:string|null}>('trial/history',context)
   if(current!==epoch.current)return
   setThread(id);setRuns(page.turns);setBefore(page.before);setSidebar(false);navigate(context)
   const pending=page.turns.find(waiting);if(pending)void follow(pending.id,context,current)
  }catch(e){if(current===epoch.current)setError(e instanceof Error?e.message:'无法打开对话')}
  finally{if(current===epoch.current)setBusy(false)}
 }
 async function send(text=input){
  if(!spaceReady||busy||active||resume||(!text.trim()&&!uploads.hasFiles)||uploads.isProcessing||(uploads.hasFiles&&!uploads.allReady)||!expert)return
  const current=epoch.current,context={threadId,expert,spaceId}
  const attached=uploads.getUploadedFiles()
  const request=admitted.current??{...context,input:text.trim()||'请分析上传的附件。',requestId:crypto.randomUUID(),...(attached.length?{attachments:attached}:{})}
  admitted.current=request;setBusy(true);setError('')
  try{
   const result=await bridge.request<{id:string;status:string}>('trial/run',request)
   if(current!==epoch.current)return
   admitted.current=null;setInput('');uploads.clearFiles();setRuns(previous=>previous.some(run=>run.id===result.id)?previous:[...previous,{id:result.id,input:request.input,status:result.status,attachments:request.attachments}]);navigate(context,true)
   void follow(result.id,context,current)
  }catch(e){if(current===epoch.current)setError((e instanceof Error?e.message:'提交结果未确认')+'；可核对同一请求，不会重复创建任务')}
  finally{if(current===epoch.current)setBusy(false)}
 }
 function newThread(){epoch.current++;setThread(crypto.randomUUID());setRuns([]);setBefore(null);setResume(null);setError('');admitted.current=null;setBusy(false);setSidebar(false);navigate({expert,spaceId,threadId:''});const current=epoch.current;void list().catch(e=>{if(current===epoch.current)setError(e.message)});inputRef.current?.focus()}
 async function cancel(){
  if(!active||busy)return
  const current=epoch.current;setBusy(true)
  try{await bridge.request('trial/cancel',{threadId,expert,spaceId,id:active.id})}
  catch(e){if(current===epoch.current)setError(e instanceof Error?e.message:'停止结果未确认')}
  finally{if(current===epoch.current)setBusy(false)}
 }
 const options=experts.some(e=>e.key===expert)?experts:expert?[{key:expert,version:''},...experts]:experts
 const attachmentClient=useMemo(()=>({scope:`${identity.username}:${expert}:${spaceId}`,container:portalContainer,load:(thread:string,path:string,fileId:string|undefined,signal:AbortSignal)=>{if(!fileId||path!==`/files/${fileId}`||!bridge.previewUpload)throw new Error('附件读取未配置');return bridge.previewUpload({threadId:thread,expert,spaceId},fileId,signal)}}),[identity.username,expert,spaceId,portalContainer,bridge])
 return <QueryClientProvider client={queryClient}><AttachmentContentContext.Provider value={attachmentClient}><div className="trial-shell">
  {sidebar&&<button className="thread-scrim" aria-label="收起对话记录" onClick={()=>setSidebar(false)}/>}
  <aside className={`thread-sidebar ${sidebar?'is-open':''}`}><div className="thread-heading"><span>对话记录</span><button className="thread-close" aria-label="关闭对话记录" onClick={()=>setSidebar(false)}><X size={17}/></button><button title="新建对话" aria-label="新建对话" disabled={busy} onClick={newThread}><Plus size={17}/></button></div><label className="thread-search"><Search size={14}/><input aria-label="搜索对话" value={query} placeholder="搜索对话" onChange={e=>setQuery(e.target.value)}/></label>
   <div className="thread-list">{threads.filter(t=>t.title.toLowerCase().includes(query.toLowerCase())).map(t=><button className={t.threadId===threadId?'is-selected':''} key={t.threadId} disabled={busy} onClick={()=>void openThread(t.threadId)} title={t.title}>{t.title}<time>{new Date(t.updatedAt).toLocaleDateString('zh-CN')}</time></button>)}{!threads.length&&<p>暂无对话记录</p>}{moreThreads&&<button onClick={()=>{const current=epoch.current;void list(threads.length).catch(e=>{if(current===epoch.current)setError(e.message)})}}>加载更多对话</button>}</div><div className="thread-account">{identity.username} · 仅本人会话</div>
  </aside>
  <div className="chat-main"><header className="chat-toolbar"><button className="mobile-threads" aria-label="显示对话记录" onClick={()=>setSidebar(v=>!v)}><PanelLeft size={18}/></button><label>专家<Select aria-label="对话专家" value={expert} disabled={busy||!!active||!!admitted.current} onValueChange={value=>{navigate({expert:value,spaceId,threadId:''});setExpert(value)}} options={options.map(e=>({value:e.key,label:e.name||e.key}))}/></label><label className="space-context">空间<Select aria-label="对话空间" value={spaceId} disabled={!spaceReady||busy||!!active||!!admitted.current} onValueChange={value=>{navigate({expert,spaceId:value,threadId:''});setSpace(value)}} options={[{value:'',label:spacesLoading?'加载空间…':'不限定空间'},...spaces.map(space=>({value:space.id,label:space.name}))]}/></label>{spacesError&&<span role="alert">{spacesError}<button onClick={()=>retrySpaces(value=>value+1)}>重试</button></span>}<button className="new-chat" disabled={busy} onClick={newThread}><Plus size={16}/>新对话</button></header>
   {before&&<button className="load-history" disabled={busy} onClick={async()=>{const current=epoch.current;setBusy(true);try{const page=await bridge.request<{turns:RunView[];before:string|null}>('trial/history',{threadId,expert,spaceId,before});if(current===epoch.current){setRuns(rows=>[...page.turns,...rows]);setBefore(page.before)}}catch(e){if(current===epoch.current)setError(e instanceof Error?e.message:'历史加载失败')}finally{if(current===epoch.current)setBusy(false)}}}>加载更早消息</button>}
   <Transcript runs={runs} threadKey={threadId} onUploadDownload={bridge.downloadUpload?((fileId,name)=>{const current=epoch.current;return bridge.downloadUpload!({threadId,expert,spaceId},fileId,name,()=>current===epoch.current)}):undefined} onDownload={(id,path)=>{const current=epoch.current;return bridge.download({threadId,expert,spaceId},id,path,()=>current===epoch.current)}}/>
   <footer className="composer-wrap">{error&&<div role="alert" className="composer-error">{error}{resume&&<button onClick={()=>{setError('');setResume(null);void follow(resume,{threadId,expert,spaceId},epoch.current)}}><RefreshCw size={14}/>继续查看结果</button>}{admitted.current&&<button disabled={busy} onClick={()=>void send(admitted.current!.input)}>核对同一请求</button>}</div>}
    {pendingCard&&!resume?<AskUserInputCard key={`${threadId}:${pendingCard.card_id}`} questions={pendingCard.questions} clarificationType={pendingCard.clarification_type} context={pendingCard.context} disabled={busy||!!admitted.current} onSubmitQA={text=>send(text)} onDismissCard={()=>void send(USER_DISMISS_CARD_MESSAGE)}/>:<div className="composer" onDragOver={event=>event.preventDefault()} onDrop={event=>{event.preventDefault();addFiles(Array.from(event.dataTransfer.files))}}><FilePreviewBar files={uploads.pendingFiles} onRemove={id=>{if(!busy&&!admitted.current)uploads.removeFile(id)}}/><input aria-label="选择对话附件" type="file" multiple accept={accept} className="hidden" ref={uploads.fileInputRef} onChange={event=>{addFiles(Array.from(event.target.files??[]));event.target.value=''}}/><textarea ref={inputRef} aria-label="发送给专家的消息" value={input} placeholder={expert?'向专家提问…':'请先选择专家'} rows={2} disabled={!spaceReady||busy||!!active||!!resume||!!admitted.current||!expert} onChange={e=>setInput(e.target.value)} onPaste={event=>{const files=Array.from(event.clipboardData.items).filter(item=>item.type.startsWith('image/')).map(item=>item.getAsFile()).filter((file):file is File=>file!==null);if(files.length){event.preventDefault();addFiles(files)}}} onKeyDown={e=>{if(e.key==='Enter'&&!e.shiftKey&&!e.nativeEvent.isComposing){e.preventDefault();void send()}}}/><div className="composer-actions">{bridge.upload&&<button aria-label="添加附件" title="添加附件，也可拖放文件或粘贴图片" disabled={!spaceReady||busy||!!active||!!resume||!!admitted.current||!expert} onClick={uploads.openFilePicker}><Paperclip size={16}/></button>}<span>Enter 发送 · Shift + Enter 换行</span>{active?<button aria-label="停止生成" disabled={busy} onClick={()=>void cancel()}><Square size={15}/></button>:<button aria-label="发送消息" disabled={!spaceReady||busy||!!resume||(!input.trim()&&!uploads.hasFiles)||uploads.isProcessing||(uploads.hasFiles&&!uploads.allReady)||!expert||!!admitted.current} onClick={()=>void send()}>{busy?<Loader2 size={16} className="animate-spin"/>:<Send size={16}/>}</button>}</div></div>}
   </footer>
  </div>
 </div></AttachmentContentContext.Provider></QueryClientProvider>
}
