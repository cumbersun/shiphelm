// @vitest-environment jsdom
import {afterEach,beforeEach,expect,it,vi} from 'vitest'
import {act} from 'react'
import {createRoot,type Root} from 'react-dom/client'
import {useFileUpload} from '@/pages/harness/conversation/reused/core/hooks/use-file-upload'
import type {UploadsClient,UploadResponse,UploadsConfig} from '@/pages/harness/conversation/reused/core/api/uploads'
Object.assign(globalThis,{IS_REACT_ACT_ENVIRONMENT:true})
vi.mock('browser-image-compression',()=>({default:async(file:File)=>file}))
const config:UploadsConfig={allowed_extensions:['.png'],max_file_size_mb:2,max_total_size_mb:10,max_files_per_message:5,max_text_chars_per_file:8000}
const uploaded:UploadResponse={file_ids:[{file_id:'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa',filename:'原图.png',size:1,path:'/files/aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa'}],files:[]}
let root:Root,host:HTMLDivElement,current:ReturnType<typeof useFileUpload>
const error=vi.fn(),revoke=vi.fn(),create=vi.fn(()=> 'blob:owned-preview')
function Harness({api,scope='one'}:{api:UploadsClient;scope?:string}){current=useFileUpload({api,scope,onError:error});return <div>{current.pendingFiles.map(file=><span key={file.id}>{file.name}:{file.status}</span>)}</div>}
beforeEach(()=>{error.mockClear();revoke.mockClear();create.mockClear();vi.stubGlobal('URL',class extends URL {static createObjectURL=create;static revokeObjectURL=revoke});host=document.createElement('div');document.body.append(host);root=createRoot(host)})
afterEach(async()=>{await act(async()=>root.unmount());host.remove();vi.unstubAllGlobals()})
it('removed and disposed uploads abort their transport, revoke previews and cannot return into the current composer',async()=>{
 let settle:(value:UploadResponse)=>void=()=>{},signal:AbortSignal|undefined
 const api:UploadsClient={fetchConfig:async()=>config,upload:async(_files,value)=>{signal=value;return new Promise(resolve=>{settle=resolve})}}
 await act(async()=>root.render(<Harness api={api}/>))
 await act(async()=>current.addFiles([new File(['x'],'原图.png',{type:'image/png'})]))
 expect(current.isProcessing).toBe(true)
 await act(async()=>current.removeFile(current.pendingFiles[0]!.id))
 expect(signal?.aborted).toBe(true);expect(revoke).toHaveBeenCalledWith('blob:owned-preview')
 await act(async()=>settle(uploaded))
 expect(current.pendingFiles).toEqual([]);expect(error).not.toHaveBeenCalled()
 await act(async()=>current.addFiles([new File(['x'],'next.png',{type:'image/png'})]))
 await act(async()=>root.render(<Harness api={api} scope="other-user-or-expert"/>))
 expect(signal?.aborted).toBe(true);expect(current.pendingFiles).toEqual([])
 await act(async()=>settle(uploaded));expect(current.pendingFiles).toEqual([])
})
it('a pending configuration read cannot start an upload after its identity scope has changed',async()=>{
 let settle:(value:UploadsConfig)=>void=()=>{}
 const api:UploadsClient={fetchConfig:()=>new Promise(resolve=>{settle=resolve}),upload:vi.fn(async()=>uploaded)}
 await act(async()=>root.render(<Harness api={api}/>))
 let adding:Promise<void>
 await act(async()=>{adding=current.addFiles([new File(['x'],'original.png',{type:'image/png'})])})
 await act(async()=>root.render(<Harness api={api} scope="new-scope"/>))
 await act(async()=>{settle(config);await adding})
 expect(api.upload).not.toHaveBeenCalled();expect(create).not.toHaveBeenCalled();expect(current.pendingFiles).toEqual([])
})
it('simultaneous file selection enforces one total quota and failed uploads stay visible and block sending',async()=>{
 const api:UploadsClient={fetchConfig:async()=>config,upload:async()=>{throw new Error('PRIVATE_UPSTREAM_DETAIL')}}
 await act(async()=>root.render(<Harness api={api}/>))
 const batch=()=>Array.from({length:3},(_,i)=>new File(['x'],`image-${i}.png`,{type:'image/png'}))
 await act(async()=>Promise.all([current.addFiles(batch()),current.addFiles(batch())]))
 expect(current.pendingFiles).toHaveLength(3);expect(current.pendingFiles.every(file=>file.status==='error')).toBe(true)
 expect(current.hasFiles).toBe(true);expect(current.allReady).toBe(false);expect(current.isProcessing).toBe(false)
 expect(error.mock.calls.flat().join(' ')).toContain('最多上传 5 个文件');expect(error.mock.calls.flat().join(' ')).not.toContain('PRIVATE_UPSTREAM_DETAIL')
 await act(async()=>current.clearFiles());expect(revoke).toHaveBeenCalledTimes(3);expect(current.pendingFiles).toEqual([])
})

it('a text read finishing after a scope change cannot upload or report old file details',async()=>{
 for(const rejected of [false,true]){
  let finish:(value:string)=>void=()=>{},fail:(error:Error)=>void=()=>{}
  const api:UploadsClient={fetchConfig:async()=>({...config,allowed_extensions:['.txt']}),upload:vi.fn(async()=>uploaded)}
  const file=new File(['x'],'private-old-context.txt',{type:'text/plain'})
  Object.defineProperty(file,'text',{value:()=>new Promise<string>((resolve,reject)=>{finish=resolve;fail=reject})})
  await act(async()=>root.render(<Harness api={api} scope={`before-${rejected}`}/>))
  let adding:Promise<void>
  await act(async()=>{adding=current.addFiles([file])})
  await act(async()=>root.render(<Harness api={api} scope={`after-${rejected}`}/>))
  await act(async()=>{if(rejected)fail(new Error('old-file-read-failed'));else finish('x');await adding})
  expect(api.upload).not.toHaveBeenCalled();expect(current.pendingFiles).toEqual([]);expect(error).not.toHaveBeenCalled()
 }
})

it('parallel text reads recheck the shared file quota before uploading',async()=>{
 const api:UploadsClient={fetchConfig:async()=>({...config,allowed_extensions:['.txt']}),upload:vi.fn(async()=>uploaded)}
 await act(async()=>root.render(<Harness api={api}/>))
 const batch=()=>Array.from({length:3},(_,i)=>{const file=new File(['x'],`text-${i}.txt`,{type:'text/plain'});Object.defineProperty(file,'text',{value:async()=> 'x'});return file})
 await act(async()=>Promise.all([current.addFiles(batch()),current.addFiles(batch())]))
 expect(current.pendingFiles).toHaveLength(5);expect(api.upload).toHaveBeenCalledTimes(5)
 expect(error.mock.calls.flat().join(' ')).toContain('最多上传 5 个文件')
})

it('an old rejected config promise cannot evict the new scope config cache',async()=>{
 let rejectOld:(reason:Error)=>void=()=>{}
 const oldApi:UploadsClient={fetchConfig:()=>new Promise((_resolve,reject)=>{rejectOld=reject}),upload:async()=>uploaded}
 const newApi:UploadsClient={fetchConfig:vi.fn(async()=>config),upload:async()=>uploaded}
 await act(async()=>root.render(<Harness api={oldApi}/>))
 const pending=current.getAcceptString().catch(()=>{})
 await act(async()=>root.render(<Harness api={newApi} scope="new-config-scope"/>))
 await current.getAcceptString();rejectOld(new Error('old-config-failed'));await pending
 await current.getAcceptString();expect(newApi.fetchConfig).toHaveBeenCalledTimes(1)
})
