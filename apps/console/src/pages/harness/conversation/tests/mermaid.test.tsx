// @vitest-environment jsdom
import {afterEach,beforeEach,expect,it,vi} from 'vitest'
import {act} from 'react'
import {createRoot,type Root} from 'react-dom/client'
import {MermaidBlock} from '../reused/components/markdown/mermaid-block'

const engine=vi.hoisted(()=>({initialize:vi.fn(),render:vi.fn()}))
vi.mock('mermaid',()=>({default:engine}))
vi.mock('../reused/providers/theme-provider',()=>({useTheme:()=>({resolvedTheme:'light'})}))
Object.assign(globalThis,{IS_REACT_ACT_ENVIRONMENT:true})
let root:Root,host:HTMLDivElement
const created:Blob[]=[],revoked:string[]=[]
beforeEach(()=>{
 engine.initialize.mockReset();engine.render.mockReset();created.length=0;revoked.length=0
 vi.stubGlobal('URL',class extends URL {
  static createObjectURL(blob:Blob){created.push(blob);return `blob:diagram-${created.length}`}
  static revokeObjectURL(url:string){revoked.push(url)}
 })
 host=document.createElement('div');document.body.append(host);root=createRoot(host)
})
afterEach(async()=>{await act(async()=>root.unmount());host.remove();vi.unstubAllGlobals()})
function blobText(blob:Blob){return new Promise<string>((resolve,reject)=>{const reader=new FileReader();reader.onload=()=>resolve(String(reader.result));reader.onerror=()=>reject(reader.error);reader.readAsText(blob)})}
it('keeps diagram labels and CSS inside a non-interactive SVG image, not the page DOM',async()=>{
 engine.render.mockResolvedValue({svg:'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 400 80" style="max-width:400px"><style>.node{fill:#eee}</style><text>用户提问</text><text>专家处理</text><text>回答结果</text><foreignObject><div>blocked</div></foreignObject><script>alert(1)</script><rect onload="alert(1)"/></svg>'})
 await act(async()=>root.render(<MermaidBlock code={'flowchart LR\n A[用户提问] --> B[专家处理] --> C[回答结果]'}/>))
 const image=host.querySelector('img')
 expect(image?.getAttribute('src')).toBe('blob:diagram-1');expect(image?.getAttribute('alt')).toContain('图表')
 expect(host.querySelector('svg,style,script,foreignObject')).toBeNull()
 expect(engine.initialize.mock.calls[0]?.[0]).toMatchObject({securityLevel:'strict',htmlLabels:false})
 expect(engine.initialize.mock.calls[0]?.[0].secure).toEqual(expect.arrayContaining(['securityLevel','htmlLabels','themeCSS','fontFamily']))
 expect(created[0]?.type).toBe('image/svg+xml')
 const source=await blobText(created[0]!)
 expect(source).toContain('用户提问');expect(source).toContain('<style>');expect(source).toContain('max-width:400px')
 expect(source).not.toMatch(/<script|onload|foreignObject/)
 await act(async()=>root.unmount());expect(revoked).toEqual(['blob:diagram-1'])
})
it('discards an old render, releases the replaced image and reports render/decode failures',async()=>{
 engine.render.mockResolvedValueOnce({svg:'<svg xmlns="http://www.w3.org/2000/svg"><text>First</text></svg>'})
 await act(async()=>root.render(<MermaidBlock code="first"/>))
 let resolveOld:(value:{svg:string})=>void=()=>{}
 engine.render.mockImplementationOnce(()=>new Promise(resolve=>{resolveOld=resolve}))
 await act(async()=>root.render(<MermaidBlock code="old"/>));expect(revoked).toEqual(['blob:diagram-1'])
 engine.render.mockResolvedValueOnce({svg:'<svg xmlns="http://www.w3.org/2000/svg"><text>New</text></svg>'})
 await act(async()=>root.render(<MermaidBlock code="new"/>))
 await act(async()=>resolveOld({svg:'<svg><text>Late</text></svg>'}))
 expect(created).toHaveLength(2);expect(host.querySelector('img')?.getAttribute('src')).toBe('blob:diagram-2')
 await act(async()=>host.querySelector('img')!.dispatchEvent(new Event('error')))
 expect(host.textContent).toContain('图表');expect(host.querySelector('img')).toBeNull()
 engine.render.mockRejectedValueOnce(new Error('Invalid diagram'))
 await act(async()=>root.render(<MermaidBlock code="invalid"/>))
 expect(host.textContent).toContain('Invalid diagram');expect(revoked).toContain('blob:diagram-2')
})
