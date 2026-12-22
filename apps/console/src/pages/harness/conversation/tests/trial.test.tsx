import userEvent from '@testing-library/user-event'
import {screen,waitFor} from '@testing-library/react'
// @vitest-environment jsdom
import {afterEach,beforeEach,expect,it,vi} from 'vitest'
import {act} from 'react'
import {createRoot,type Root} from 'react-dom/client'
import {Trial} from '../trial'
import type {Bridge} from '../types'
Object.assign(globalThis,{IS_REACT_ACT_ENVIRONMENT:true})
let root:Root,host:HTMLDivElement
beforeEach(()=>{vi.stubGlobal('ResizeObserver',class {observe(){}disconnect(){}});host=document.createElement('div');document.body.append(host);root=createRoot(host)})
afterEach(async()=>{await act(async()=>root.unmount());host.remove();vi.unstubAllGlobals()})
const identity={username:'alice',role:'viewer'},experts=[{key:'accepted',version:'v'}]
function button(name:string){const found=[...host.querySelectorAll('button')].find(b=>b.textContent?.includes(name)||b.getAttribute('aria-label')===name);if(!found)throw Error('Missing button '+name);return found}
it('opens persistent own history through the authenticated bridge and returns to an empty new conversation',async()=>{
 const calls:{path:string;body:Record<string,unknown>}[]=[]
 const bridge:Bridge={download:async()=>{},request:async<T,>(path:string,body:Record<string,unknown>)=>{calls.push({path,body});return (path==='trial/threads'?{threads:[{threadId:'stored',title:'上次的查询',updatedAt:'2026-11-13T00:00:00Z'}],more:false}:{turns:[{id:'r',input:'原始问题',status:'completed',text:'**原始回答**'}],before:null}) as T}}
 await act(async()=>root.render(<Trial bridge={bridge} experts={experts} identity={identity}/>))
 await act(async()=>button('上次的查询').click())
 expect(calls.at(-1)).toEqual({path:'trial/history',body:{threadId:'stored',expert:'accepted',spaceId:''}})
 expect(host.querySelector('strong')?.textContent).toBe('原始回答')
 await act(async()=>button('新对话').click())
 expect(host.textContent).toContain('开始与专家对话');expect(host.textContent).not.toContain('原始回答')
})
it('discards late history after external expert selection and closes the mobile drawer with Escape',async()=>{
 let settle:(value:object)=>void=()=>{}
 const bridge:Bridge={download:async()=>{},request:async<T,>(path:string)=>path==='trial/history'?new Promise<T>(resolve=>{settle=value=>resolve(value as T)}):{threads:[{threadId:'stored',title:'原专家记录',updatedAt:'2026-11-13T00:00:00Z'}],more:false} as T}
 await act(async()=>root.render(<Trial bridge={bridge} experts={experts} identity={identity}/>))
 await act(async()=>button('原专家记录').click())
 await act(async()=>root.render(<Trial bridge={bridge} experts={[...experts,{key:'next',version:'v'}]} identity={identity} selection={{key:'next',revision:1}}/>))
 await act(async()=>settle({turns:[{id:'late',input:'旧问题',text:'旧账号内容',status:'completed'}],before:null}))
 expect(host.textContent).not.toContain('旧账号内容')
 await act(async()=>button('显示对话记录').click());expect(host.querySelector('.thread-sidebar')?.classList.contains('is-open')).toBe(true)
 await act(async()=>window.dispatchEvent(new KeyboardEvent('keydown',{key:'Escape'})));expect(host.querySelector('.thread-sidebar')?.classList.contains('is-open')).toBe(false)
})

it('a failed attachment configuration from the previous expert cannot populate the new conversation error',async()=>{
 const rejectOld:Array<(error:Error)=>void>=[]
 const config={allowed_extensions:['.txt'],max_file_size_mb:2,max_total_size_mb:10,max_files_per_message:5,max_text_chars_per_file:8000}
 const upload=vi.fn(async()=>({file_ids:[],files:[]}))
 const bridge:Bridge={download:async()=>{},upload,request:async<T,>(path:string,body:Record<string,unknown>)=>{
  if(path==='trial/uploads/config')return body.expert==='accepted'?new Promise<T>((_resolve,reject)=>rejectOld.push(reject)):config as T
  return {threads:[],more:false} as T
 }}
 await act(async()=>root.render(<Trial bridge={bridge} experts={experts} identity={identity}/>))
 const picker=host.querySelector<HTMLInputElement>('input[type=file]')!
 Object.defineProperty(picker,'files',{value:[new File(['x'],'old-expert.txt',{type:'text/plain'})]})
 await act(async()=>picker.dispatchEvent(new Event('change',{bubbles:true})))
 await act(async()=>root.render(<Trial bridge={bridge} experts={[...experts,{key:'next',version:'v'}]} identity={identity} selection={{key:'next',revision:1}}/>))
 await act(async()=>{for(const reject of rejectOld)reject(new Error('OLD_EXPERT_ATTACHMENT_CONFIG_FAILURE'))})
 expect(host.textContent).not.toContain('OLD_EXPERT_ATTACHMENT_CONFIG_FAILURE');expect(upload).not.toHaveBeenCalled()
})

it('defaults to the visible entry space and switches persistent history with the selection',async()=>{
 const a={id:'11111111-1111-4111-8111-111111111111',name:'空间甲'},b={id:'22222222-2222-4222-8222-222222222222',name:'空间乙'},calls:Record<string,unknown>[]=[]
 const bridge:Bridge={initialSpaceId:b.id,loadSpaces:async()=>[a,b],download:async()=>{},request:async<T,>(_path:string,body:Record<string,unknown>)=>{calls.push(body);return {threads:[],more:false} as T}}
 await act(async()=>root.render(<Trial bridge={bridge} experts={experts} identity={identity}/>))
 const select=host.querySelector<HTMLButtonElement>('[aria-label="对话空间"]')!
 expect(select.textContent).toContain('空间乙');expect(calls.every(body=>body.spaceId===b.id)).toBe(true)
 const user=userEvent.setup();await user.click(select);await user.click(await screen.findByRole('option',{name:'空间甲'}))
 expect(calls.at(-1)?.spaceId).toBe(a.id)
})

it('does not issue conversation requests while the visible-space directory failed',async()=>{
 let requestCount=0
 const request:Bridge['request']=async<T,>()=>{requestCount++;return {threads:[],more:false} as T}
 const bridge:Bridge={initialSpaceId:'not-visible',loadSpaces:async()=>{throw new Error('denied')},download:async()=>{},request}
 await act(async()=>root.render(<Trial bridge={bridge} experts={experts} identity={identity}/>))
 expect(requestCount).toBe(0);expect(host.textContent).toContain('无法加载可见空间')
 expect(host.querySelector<HTMLButtonElement>('[aria-label="发送消息"]')!.disabled).toBe(true)
})

it('mouse single-choice navigation reaches the original bridge once and closes the clarification after admission',async()=>{
 const calls:{path:string;body:Record<string,unknown>}[]=[]
 const card={card_id:'card-1',questions:[{question:'范围？',type:'single_select',options:['当前空间','全空间']},{question:'口径？',type:'single_select',options:['我参与的','我创建的']}]}
 const turns=[{id:'r0',input:'待办需求？',status:'completed',clarification:card}]
 const bridge:Bridge={download:async()=>{},request:async<T,>(path:string,body:Record<string,unknown>)=>{
  calls.push({path,body})
  return (path==='trial/threads'?{threads:[{threadId:'original-thread',title:'待办需求',updatedAt:'2026-11-17T00:00:00Z'}],more:false}:path==='trial/history'?{turns,before:null}:path==='trial/run'?{id:'r1',status:'queued'}:{status:'completed',text:'已按刚才选择继续。',events:[],more:false,messages:[],artifacts:[]}) as T
 }}
 await act(async()=>root.render(<Trial bridge={bridge} experts={experts} identity={identity}/>))
 const user=userEvent.setup();await user.click(button('待办需求'));await user.click(button('当前空间'))
 await waitFor(()=>expect(button('我创建的')).toBeDefined());expect(calls.filter(c=>c.path==='trial/run')).toHaveLength(0)
 await user.click(button('我创建的'))
 await waitFor(()=>expect(host.textContent).toContain('已按刚才选择继续。'))
 expect(host.querySelector('[role="dialog"]')).toBeNull()
 const admissions=calls.filter(c=>c.path==='trial/run');expect(admissions).toHaveLength(1)
 expect(admissions[0].body).toMatchObject({threadId:'original-thread',expert:'accepted',spaceId:'',input:'Q: 范围？\nA: 当前空间\n\nQ: 口径？\nA: 我创建的'})
 expect(admissions[0].body.requestId).toEqual(expect.any(String))
})

it('an uncertain answer submission preserves the same admission and blocks changing choices until reconciled',async()=>{
 const admissions:Record<string,unknown>[]=[]
 const bridge:Bridge={download:async()=>{},request:async<T,>(path:string,body:Record<string,unknown>)=>{
  if(path==='trial/threads')return {threads:[{threadId:'stored',title:'待确认会话',updatedAt:'2026-11-17T00:00:00Z'}],more:false} as T
  if(path==='trial/history')return {turns:[{id:'r0',input:'问题',status:'completed',clarification:{card_id:'c',questions:[{question:'口径？',type:'single_select',options:['我的','全部']}]}}],before:null} as T
  if(path==='trial/run'){admissions.push(body);if(admissions.length===1)throw new Error('响应结果未知');return {id:'r1',status:'queued'} as T}
  return {status:'completed',text:'已核对原回答',events:[],more:false,messages:[],artifacts:[]} as T
 }}
 await act(async()=>root.render(<Trial bridge={bridge} experts={experts} identity={identity}/>))
 const user=userEvent.setup();await user.click(button('待确认会话'));await user.click(button('我的'))
 expect(host.textContent).toContain('响应结果未知');expect(button('全部').disabled).toBe(true)
 await user.click(button('核对同一请求'));await waitFor(()=>expect(host.textContent).toContain('已核对原回答'))
 expect(admissions).toHaveLength(2);expect(admissions[1]).toEqual(admissions[0]);expect(admissions[1].input).toBe('Q: 口径？\nA: 我的');expect(host.querySelector('[role="dialog"]')).toBeNull()
})
