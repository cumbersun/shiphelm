import { recordColumns, recordWidths, RecordCells } from '@/components/ui/record-columns';
import { harnessMetadata, type HarnessRecordMetadata } from '../types';
import {useEffect,useRef,useState} from 'react'
import {IconPlus as Plus,IconUpload as Upload,IconDownload as Download,IconRotate2 as RotateCcw,IconArchive as Archive,IconRefresh as RefreshCw} from '@/components/ui/icons'
import {SkillFileExplorer} from './file-explorer'
import {SkillLiveSaveProvider,resolveSkillLiveSave,useSkillLiveSave} from './live-save'
import {Dialog} from '@/components/ui/dialog'
import {DataTable} from '@/components/ui/data-table'
import {Checkbox} from '@/components/ui/checkbox'
import {Select} from '@/components/ui/select'
import {useUnsavedNavigation} from '@/components/forms/useUnsavedNavigation'
import {DiscardChangesDialog} from '@/components/forms/DiscardChangesDialog'
import {Button} from '@/components/ui/button'
import {newFileSeed} from './file-tree'
import type {SkillFileEntry} from './types'
import type {Identity} from '../types'
type Request=<T>(path:string,body:object)=>Promise<T>
export type SkillBridge={request:Request;download:(id:string,version:string)=>Promise<void>;applied:(draft:object)=>void;prepareApply:()=>Promise<{draftId:string;draftRevision:number}|null>}
type Access={owner:string;revision:number;editors:string[];viewers:string[];capabilities:{manage:boolean}}
type Item=HarnessRecordMetadata & {id:string;description:string;version:string;revision:number;archived:boolean;owner:string}
type Detail=Item&{files:SkillFileEntry[];versions:{version:string;created_by:string;created_at:string}[];currentVersion:string;hasApiExecution:boolean;capabilities:{edit:boolean;delete:boolean;manage:boolean}}
type Plan={id:string;version:string;revision:number;previewDigest:string;changes:{added:string[];changed:string[];removed:string[];unchanged:string[]};unchanged:boolean;publishedExpertsChanged:false;sharedChildren?:string[];addedTools?:string[];hasApiExecution?:boolean}
export type DraftContext={draftId?:string;draftRevision?:number;expert?:string}
type Pending={payload:object;plan:Plan;action:'commit'|'apply';resolve?:(value:boolean)=>void}
const short=(value:string)=>value.slice(0,8)
const fileBase64=(file:File)=>new Promise<string>((resolve,reject)=>{const reader=new FileReader();reader.onload=()=>resolve(String(reader.result).split(',')[1]!);reader.onerror=()=>reject(new Error('未能读取所选文件'));reader.readAsDataURL(file)})

/** Limen's system-Skill list/detail lifecycle with ISH immutable versions and explicit draft use. */
function SkillLibraryBody({bridge,identity,draft,selection:externalSelection}:{bridge:SkillBridge;identity:Identity;draft?:DraftContext;selection?:{id:string;revision:number}}) {
 const [items,setItems]=useState<Item[]>([]),[q,setQ]=useState(''),[archived,setArchived]=useState(false),[after,setAfter]=useState<string|null>(null),[loading,setLoading]=useState(false),[listError,setListError]=useState('')
 const [detail,setDetail]=useState<Detail>(),[path,setPath]=useState<string|null>(null),[text,setText]=useState(''),[loaded,setLoaded]=useState(''),[fileError,setFileError]=useState(''),[busy,setBusy]=useState(false),[note,setNote]=useState('')
 const [access,setAccess]=useState<Access>(),[editors,setEditors]=useState(''),[viewers,setViewers]=useState('')
 const [pending,setPending]=useState<Pending>(),[revision,setRevision]=useState(0),[version,setVersion]=useState(''),[inject,setInject]=useState(true)
 const input=useRef<HTMLInputElement>(null),uploadMode=useRef<'new'|'replace'>('new'),selection=useRef(0),listSequence=useRef(0),active=useRef(true),lock=useRef(false),pendingRef=useRef<Pending|undefined>(undefined),currentDetail=useRef<Detail|undefined>(undefined)
 const confirm=useSkillLiveSave(),dirty=text!==loaded,canWrite=identity.role!=='viewer'
 const navigation=useUnsavedNavigation(dirty,busy)
 const [queryInput,setQueryInput]=useState('')
 const request=bridge.request
 useEffect(()=>{active.current=true;return()=>{active.current=false;selection.current++;listSequence.current++;pendingRef.current?.resolve?.(false)}},[])
 useEffect(()=>{if(!dirty)return;const warn=(e:BeforeUnloadEvent)=>{e.preventDefault();e.returnValue=''};window.addEventListener('beforeunload',warn);return()=>window.removeEventListener('beforeunload',warn)},[dirty])
 useEffect(()=>{let cancelled=false;const n=++listSequence.current;const timer=setTimeout(()=>{
  setLoading(true);setListError('')
  request<{items:Item[];nextAfter:string|null}>('skills/list',{q,archived}).then(result=>{if(!cancelled&&n===listSequence.current){setItems(result.items);setAfter(result.nextAfter)}},error=>{if(!cancelled&&n===listSequence.current)setListError(error.message)}).finally(()=>{if(!cancelled&&n===listSequence.current)setLoading(false)})
 },200);return()=>{cancelled=true;clearTimeout(timer)}},[q,archived,revision,request])
 async function loadDetail(id:string,fixedVersion?:string) {
  const n=++selection.current;setBusy(true);setFileError('');setNote('正在读取 Skill…')
  try {
   const result=await request<Detail>('skills/read',{id,...(fixedVersion?{version:fixedVersion}:{})})
   if(!active.current||n!==selection.current)return
   const first=result.files.find(f=>f.path==='SKILL.md')?.path??null
   const file=first?await request<{content:string}>('skills/file',{id,version:result.version,path:first}):{content:''}
   if(!active.current||n!==selection.current)return
   currentDetail.current=result;setDetail(result);setVersion(result.version);setPath(first);setText(file.content);setLoaded(file.content);setNote('')
  }catch(error){if(active.current&&n===selection.current)setNote(error instanceof Error?error.message:'读取失败，请重试')}
  finally{if(active.current&&n===selection.current)setBusy(false)}
 }
 async function preview(payload:object,action:'commit'|'apply'='commit'):Promise<boolean> {
  if(lock.current)return false;lock.current=true;setBusy(true);setNote('正在核对变更…')
  try {
   const plan=await request<Plan>(action==='commit'?'skills/preview':'skills/applyPreview',payload)
   if(!active.current)return false
   if(plan.unchanged){setNote('内容没有变化，未创建新版本');return true}
   setNote('')
   return await new Promise<boolean>(resolve=>{const next={payload,plan,action,resolve};pendingRef.current=next;setPending(next)})
  }catch(error){if(active.current)setNote(error instanceof Error?error.message:'预检失败');return false}
  finally{lock.current=false;if(active.current)setBusy(false)}
 }
 function settle(value:boolean){const p=pendingRef.current;pendingRef.current=undefined;setPending(undefined);p?.resolve?.(value)}
 async function commit() {
  const p=pendingRef.current;if(!p)return
  // One click owns this confirmation. A lost response is reconciled by rereading;
  // neither this dialog nor the transport automatically retries mutations.
  pendingRef.current=undefined;setPending(undefined);setNote('正在保存，请稍候…')
  try {
   const result=await request<Item&object>('skills/'+p.action,{...p.payload,previewDigest:p.plan.previewDigest,confirm:true})
   if(!active.current){p.resolve?.(false);return}
   if(p.action==='apply'){bridge.applied(result);setNote('固定版本已加入当前专家，提交配置后生效')}
   else {setRevision(v=>v+1);await loadDetail(result.id);setNote('已保存库内版本；已发布专家保持不变')}
   p.resolve?.(true)
  }catch(error){if(active.current)setNote((error instanceof Error?error.message:'保存结果未确认')+'；当前修改保留，请刷新核对后再操作');p.resolve?.(false)}
 }
 async function saveFile():Promise<boolean> {
  if(!detail||!path||!dirty)return true
  const content=text===loaded.replace(/\r\n?/g,'\n')?loaded:text
  return preview({id:detail.id,revision:detail.revision,path,content})
 }
 const externalRevision=useRef(0)
 useEffect(()=>{if(!externalSelection||busy||externalSelection.revision===externalRevision.current)return;externalRevision.current=externalSelection.revision;void select(externalSelection.id)},[externalSelection,busy])
 const canLeave=()=>resolveSkillLiveSave(dirty,confirm,saveFile)
 async function select(id:string){if(!busy&&await canLeave())await loadDetail(id)}
 async function selectFile(next:string) {
  if(!detail||busy||next===path||!await canLeave())return
  const current=currentDetail.current;if(!current)return
  const n=++selection.current;setBusy(true);setFileError('')
  try {
   const file=current.files.find(f=>f.path===next)
   const result=file?.is_text?await request<{content:string}>('skills/file',{id:current.id,version:current.version,path:next}):{content:''}
   if(!active.current||n!==selection.current)return
   setPath(next);setText(result.content);setLoaded(result.content)
  }catch(error){if(active.current&&n===selection.current)setFileError(error instanceof Error?error.message:'读取文件失败')}
  finally{if(active.current&&n===selection.current)setBusy(false)}
 }
 async function upload(file?:File) {
  if(!file||busy)return
  if(file.size>2*1024*1024){setNote('ZIP 不得超过 2 MiB');return}
  if(!await canLeave())return
  setBusy(true)
  try {
   const zipBase64=await fileBase64(file),info=await request<{id:string}>('skills/inspect',{zipBase64})
   if(!active.current)return
   const replacing=uploadMode.current==='replace'&&currentDetail.current
   if(replacing&&info.id!==replacing.id){setNote('SKILL.md 标识与当前 Skill 不同，请作为新 Skill 导入');return}
   setBusy(false)
   await preview({id:info.id,revision:replacing?replacing.revision:0,zipBase64})
  }catch(error){if(active.current)setNote(error instanceof Error?error.message:'读取 ZIP 失败')}
  finally{if(active.current)setBusy(false);if(input.current)input.current.value=''}
 }
 async function archive() {
  if(!detail||busy||!await canLeave())return
  const current=currentDetail.current;if(!current)return;setBusy(true)
  try {await request('skills/archive',{id:current.id,revision:current.revision,archived:!current.archived});if(!active.current)return;setRevision(v=>v+1);await loadDetail(current.id);setNote('归档状态已更新，历史版本仍保留')}
  catch(error){if(active.current)setNote(error instanceof Error?error.message:'操作结果未确认，请刷新核对')}
  finally{if(active.current)setBusy(false)}
 }
 async function openAccess() {
  if(!detail||busy)return;setBusy(true)
  try {const result=await request<Access>('skills/accessRead',{id:detail.id});if(!active.current)return;setAccess(result);setEditors(result.editors.join('\n'));setViewers(result.viewers.join('\n'))}
  catch(error){if(active.current)setNote(error instanceof Error?error.message:'读取权限失败')}
  finally{if(active.current)setBusy(false)}
 }
 async function saveAccess() {
  if(!detail||!access||busy)return;setBusy(true)
  const names=(value:string)=>value.split('\n').map(s=>s.trim()).filter(Boolean)
  try {await request('skills/accessSave',{id:detail.id,revision:access.revision,owner:access.owner,editors:names(editors),viewers:names(viewers)});if(!active.current)return;setAccess(undefined);await loadDetail(detail.id);setNote('Skill 协作权限已保存')}
  catch(error){if(active.current)setNote(error instanceof Error?error.message:'权限保存结果未确认，请重读核对')}
  finally{if(active.current)setBusy(false)}
 }
 async function apply() {
  if(!detail||busy||!await canLeave())return
  setBusy(true)
  try {
   const context=await bridge.prepareApply()
   if(!active.current)return
   if(!context){setNote('请先在专家配置中选择可编辑的专家');return}
   const current=currentDetail.current;if(!current)return
   await preview({id:current.id,version:current.version,...context,injectPrompt:inject},'apply')
  }catch(error){if(active.current)setNote(error instanceof Error?error.message:'未能准备当前专家配置，原输入已保留')}
  finally{if(active.current)setBusy(false)}
 }
 return <div className="skill-library">
  <aside className="skill-library-list">
   <header><h2>Skill 库</h2><Button size="sm" disabled={!canWrite||busy} onClick={()=>{uploadMode.current='new';input.current?.click()}}><Plus aria-hidden="true" className="icon-small"/>导入 ZIP</Button></header>
   <form className="skill-search" onSubmit={e=>{e.preventDefault();setQ(queryInput)}}><input className="field" aria-label="搜索 Skill" value={queryInput} onChange={e=>setQueryInput(e.target.value)} placeholder="搜索标识 / 描述" onKeyDown={e=>{if(e.key==='Enter'&&e.nativeEvent.isComposing)e.preventDefault()}}/><Button type="submit" size="sm" variant="secondary">筛选 Skill</Button></form>
   <label className="skill-archive-filter"><Checkbox checked={archived} onChange={e=>setArchived(e.target.checked)}/>显示已归档</label>
   {listError?<p role="alert">{listError}<Button variant="subtle" onClick={()=>setRevision(v=>v+1)}>重试</Button></p>:null}
   {loading?<p role="status">正在读取…</p>:null}
   {!!items.length && <DataTable label="Skill 列表" className="compact-list harness-skills"
      columns={['Skill 标识', '描述', '当前版本', '状态', ...recordColumns]} widths={[180, null, 130, 90, ...recordWidths]}>
      {items.map(item => <tr key={item.id} aria-current={item.id === detail?.id || undefined}>
       <td><Button aria-label={[item.id, item.description].filter(Boolean).join(' ')} className="max-w-full" size="sm" variant="subtle" disabled={busy} onClick={() => void select(item.id)}><span className="truncate">{item.id}</span></Button></td>
       <td title={item.description}>{item.description || '—'}</td><td title={item.version}><code>{short(item.version)}</code></td>
       <td>{item.archived ? '已归档' : '未归档'}</td><RecordCells record={harnessMetadata(item)} />
      </tr>)}
   </DataTable>}
   {!loading && !items.length && <p>{q?'没有匹配结果':'暂无全局 Skill；专家原包内的 Skill 仍保留在专家配置中'}</p>}
   <footer><Button size="sm" variant="subtle" disabled={loading} onClick={()=>setRevision(v=>v+1)}><RefreshCw aria-hidden="true" className="icon-small"/>刷新</Button>{after?<Button size="sm" variant="secondary" disabled={loading} onClick={async()=>{const n=++listSequence.current;setLoading(true);try{const r=await request<{items:Item[];nextAfter:string|null}>('skills/list',{q,archived,after});if(active.current&&n===listSequence.current){setItems(old=>[...old,...r.items]);setAfter(r.nextAfter)}}catch(error){if(active.current&&n===listSequence.current)setListError(error instanceof Error?error.message:'读取失败')}finally{if(active.current&&n===listSequence.current)setLoading(false)}}}>加载更多</Button>:null}</footer>
  </aside>
  <section className="skill-library-detail" aria-busy={busy}>
   <p className="skill-library-note" role="status">{note||'库内变更保存为独立版本；加入专家并提交配置后才影响新会话'}</p>
   {detail?<>
    <header className="skill-detail-heading"><div><h2>{detail.id}</h2><p>{detail.description}</p><small>所有者：{detail.owner??'未分配'} · 修订 {detail.revision}{detail.archived?' · 已归档':''}{detail.hasApiExecution?' · 含 API 执行配置（仅保存，当前不能绑定执行）':''}</small></div>
     <div className="skill-detail-actions">{detail.capabilities.manage?<Button variant="secondary" size="sm" disabled={busy} onClick={()=>void openAccess()}>协作权限</Button>:null}<Button variant="secondary" size="sm" disabled={busy} onClick={async()=>{setBusy(true);try{await bridge.download(detail.id,detail.version)}catch(error){setNote(error instanceof Error?error.message:'导出失败')}finally{if(active.current)setBusy(false)}}}><Download aria-hidden="true" className="icon-small"/>导出</Button><Button variant="secondary" size="sm" disabled={busy||!detail.capabilities.edit} onClick={()=>{uploadMode.current='replace';input.current?.click()}}><Upload aria-hidden="true" className="icon-small"/>替换 ZIP</Button><Button variant="subtle" size="sm" disabled={busy||!detail.capabilities.delete} onClick={()=>void archive()}><Archive aria-hidden="true" className="icon-small"/>{detail.archived?'恢复':'归档'}</Button></div>
    </header>
    <div className="skill-version-toolbar"><label>版本<Select aria-label="Skill 版本" value={version} disabled={busy} onValueChange={async next=>{if(await canLeave())await loadDetail(detail.id,next)}} options={detail.versions.map(v=>({value:v.version,label:`${short(v.version)}${v.version===detail.currentVersion?' · 当前':''} · ${v.created_by}`}))}/></label><Button variant="secondary" size="sm" disabled={busy||!detail.capabilities.edit||detail.version===detail.currentVersion} onClick={()=>void preview({id:detail.id,revision:detail.revision,restoreVersion:detail.version})}><RotateCcw aria-hidden="true" className="icon-small"/>恢复为当前版本</Button></div>
    {fileError?<p role="alert">{fileError}<Button variant="subtle" onClick={()=>void loadDetail(detail.id,detail.version)}>重新读取</Button></p>:null}
    <div className="skill-explorer-host"><SkillFileExplorer files={detail.files} selectedPath={path} draft={text} canEdit={!!detail.files.find(f=>f.path===path)?.is_text&&!fileError} readOnly={!detail.capabilities.edit||detail.version!==detail.currentVersion||busy} dirty={dirty} saving={busy} deleting={busy} onSelect={p=>void selectFile(p)} onDraftChange={value=>setText(value===loaded.replace(/\r\n?/g,'\n')?loaded:value)} onSave={()=>void saveFile()} onCreate={async p=>{if(!await canLeave())return false;const current=currentDetail.current;return !!current&&preview({id:current.id,revision:current.revision,path:p,content:newFileSeed(p)})}} onDelete={async p=>{if(!await canLeave())return;const current=currentDetail.current;if(current)await preview({id:current.id,revision:current.revision,path:p,remove:true})}}/></div>
    <footer className="skill-apply"><label><Checkbox checked={inject} disabled={busy} onChange={e=>setInject(e.target.checked)}/>注入 Skill 索引</label><Button size="sm" disabled={busy||!draft||!canWrite||detail.archived||detail.hasApiExecution} onClick={()=>void apply()}>加入当前专家</Button><span>{draft?`当前：${draft.expert??draft.draftId} · 提交配置后生效`:'先在专家配置中选择专家，才能加入此版本'}</span></footer>
   </>:<div className="skill-library-empty">从左侧选择 Skill，查看文件与版本</div>}
  </section>
  <input ref={input} type="file" accept=".zip,application/zip" hidden onChange={e=>void upload(e.target.files?.[0])}/>
  <Dialog open={!!access} busy={busy} dismissOnOutside={false} title="Skill 协作权限" description="维护已有账号的库内编辑与查看权限，不改变业务访问范围。" onOpenChange={open=>{if(!open&&!busy)setAccess(undefined)}}><p>所有者：{access?.owner}</p><label>协作编辑账号（每行一个）<textarea className="field h-auto" aria-label="Skill 协作编辑账号" value={editors} disabled={busy} rows={3} onChange={e=>setEditors(e.target.value)}/></label><label>只读账号（每行一个）<textarea className="field h-auto" aria-label="Skill 只读账号" value={viewers} disabled={busy} rows={3} onChange={e=>setViewers(e.target.value)}/></label><p role="status">{note}</p><div className="mt-4 flex justify-end gap-2"><Button variant="secondary" disabled={busy} onClick={()=>setAccess(undefined)}>取消</Button><Button disabled={busy} onClick={()=>void saveAccess()}>保存权限</Button></div></Dialog>
  <Dialog open={!!pending} nested title={pending?.action==='apply'?'加入当前专家':'确认 Skill 变更'} description="请核对完整文件差异。当前已发布专家保持不变。" onOpenChange={open=>{if(!open)settle(false)}}>{pending?<><p>{pending.plan.id} · {short(pending.plan.version)}</p><div className="skill-changes">{(['added','changed','removed'] as const).map(kind=><div key={kind}><h3>{({added:'新增',changed:'修改',removed:'移除'})[kind]}</h3><ul>{pending.plan.changes[kind].map(p=><li key={p}>{p}</li>)}</ul></div>)}</div>{pending.plan.addedTools?.length?<p>此草稿同时加入受控 read_file，仅可读取绑定的包内资源。</p>:null}{pending.plan.sharedChildren?.length?<p>此包内同时引用该 Skill 的子专家：{pending.plan.sharedChildren.join('、')}</p>:null}{pending.plan.hasApiExecution?<p>包含 API 执行配置：仅保存原文件，不增加执行权限。</p>:null}</>:null}<div className="mt-4 flex justify-end gap-2"><Button variant="secondary" onClick={()=>settle(false)}>取消</Button><Button onClick={()=>void commit()}>确认{pending?.action==='apply'?'加入专家':'保存版本'}</Button></div></Dialog>
 <DiscardChangesDialog open={navigation.open} onContinue={navigation.cancel} onDiscard={navigation.discard}/>
 </div>
}
export function SkillLibrary({bridge,identity,draft,selection}:{bridge:SkillBridge;identity:Identity;draft?:DraftContext;selection?:{id:string;revision:number}}) {
 return <div className="skill-library-container"><SkillLiveSaveProvider><SkillLibraryBody bridge={bridge} identity={identity} draft={draft} selection={selection}/></SkillLiveSaveProvider></div>
}
