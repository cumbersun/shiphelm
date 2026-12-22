// @vitest-environment jsdom
import {afterEach,expect,it,vi} from 'vitest'
import {act} from 'react'
import {createRoot,type Root} from 'react-dom/client'
import {AskUserInputCard} from '../reused/components/chat/interrupt/ask-user-input-card'
import userEvent from '@testing-library/user-event'
import {waitFor} from '@testing-library/react'
import {formatClarificationAnswersToQA} from '../reused/core/clarification'
Object.assign(globalThis,{IS_REACT_ACT_ENVIRONMENT:true})
let root:Root|undefined,host:HTMLDivElement
function button(text:string){const element=[...host.querySelectorAll('button')].find(b=>b.textContent?.trim()===text);if(!element)throw Error('Missing button '+text);return element}
afterEach(async()=>{await act(async()=>root?.unmount());host?.remove()})
it('migrated Limen card keeps literal context safe, selects and submits on click, and sends original Q:/A once',async()=>{
 host=document.createElement('div');document.body.append(host);root=createRoot(host)
 const answers:string[]=[];let release:()=>void=()=>{}
 await act(async()=>root!.render(<AskUserInputCard context={'<script>不能执行</script>'} questions={[{question:'范围？',type:'single_select',options:['我的','全部']}]} onSubmitQA={text=>{answers.push(text);return new Promise<void>(resolve=>{release=resolve})}}/>))
 expect(host.querySelector('script')).toBeNull();expect(host.textContent).toContain('<script>不能执行</script>');expect(answers).toHaveLength(0)
 await act(async()=>button('我的').click())
 expect(answers).toEqual(['Q: 范围？\nA: 我的'])
 expect(button('我的').getAttribute('aria-pressed')).toBe('true')
 expect(button('全部').getAttribute('aria-pressed')).toBe('false')
 await act(async()=>{button('提交中...').click();button('我的').click()})
 expect(answers).toEqual(['Q: 范围？\nA: 我的']);expect(button('提交中...').disabled).toBe(true)
 await act(async()=>release())
 expect(button('提交').disabled).toBe(false)
})
it('multi-question navigation and skip use Limen format; disabled cards cannot dismiss',async()=>{
 host=document.createElement('div');document.body.append(host);root=createRoot(host);let dismissed=0
 const questions=[{question:'字段？',type:'multi_select' as const,options:['标题','状态']},{question:'备注？',type:'text_input' as const}]
 await act(async()=>root!.render(<AskUserInputCard disabled questions={questions} onSubmitQA={()=>{}} onDismissCard={()=>dismissed++}/>))
 expect(button('下一步').disabled).toBe(true)
 await act(async()=>host.dispatchEvent(new KeyboardEvent('keydown',{key:'Escape',bubbles:true})))
 expect(dismissed).toBe(0)
 expect(formatClarificationAnswersToQA(questions,[{question:'字段？',selected:['标题','状态']},{question:'备注？',text:'原始备注'}])).toBe('Q: 字段？\nA: 标题, 状态\n\nQ: 备注？\nA: 原始备注')
})

it('single choices advance immediately and the final click submits both latest answers without a separate submit click',async()=>{
 host=document.createElement('div');document.body.append(host);root=createRoot(host)
 const submit=vi.fn(async()=>{})
 const questions=[{question:'范围？',type:'single_select' as const,options:['当前空间','全空间']},{question:'口径？',type:'single_select' as const,options:['我参与的','我创建的']}]
 await act(async()=>root!.render(<AskUserInputCard questions={questions} onSubmitQA={submit}/>))
 const user=userEvent.setup()
 await user.click(button('当前空间'))
 await waitFor(()=>expect(host.textContent).toContain('口径？'))
 expect(submit).not.toHaveBeenCalled()
 await user.click(button('我创建的'))
 expect(submit).toHaveBeenCalledExactlyOnceWith('Q: 范围？\nA: 当前空间\n\nQ: 口径？\nA: 我创建的')
})
it('multi-select stays editable, retains choices on back, and submits only at completion',async()=>{
 host=document.createElement('div');document.body.append(host);root=createRoot(host)
 const submit=vi.fn(async()=>{})
 const questions=[{question:'字段？',type:'multi_select' as const,options:['标题','状态']},{question:'口径？',type:'single_select' as const,options:['我参与的','我创建的']}]
 await act(async()=>root!.render(<AskUserInputCard questions={questions} onSubmitQA={submit}/>))
 const user=userEvent.setup();await user.click(button('标题'));await user.click(button('状态'))
 expect(submit).not.toHaveBeenCalled();expect(button('标题').getAttribute('aria-pressed')).toBe('true');expect(button('状态').getAttribute('aria-pressed')).toBe('true')
 expect(button('状态').querySelector('svg')).not.toBeNull()
 await user.click(button('下一步'));await waitFor(()=>expect(host.textContent).toContain('口径？'))
 await user.click(button('上一步'));await waitFor(()=>expect(host.textContent).toContain('字段？'))
 expect(button('标题').getAttribute('aria-pressed')).toBe('true')
 await user.click(button('状态'));expect(button('状态').getAttribute('aria-pressed')).toBe('false')
 await user.click(button('下一步'));await waitFor(()=>expect(host.textContent).toContain('口径？'))
 await user.click(button('我参与的'))
 expect(submit).toHaveBeenCalledExactlyOnceWith('Q: 字段？\nA: 标题\n\nQ: 口径？\nA: 我参与的')
})
it('skipped answers remain no preference when the final single choice submits',async()=>{
 host=document.createElement('div');document.body.append(host);root=createRoot(host)
 const submit=vi.fn(async()=>{})
 await act(async()=>root!.render(<AskUserInputCard questions={[{question:'范围？',type:'text_input'},{question:'口径？',type:'single_select',options:['我参与的']}]} onSubmitQA={submit}/>))
 const user=userEvent.setup();await user.click(button('跳过本题'));await user.click(button('下一步'));await waitFor(()=>expect(host.textContent).toContain('口径？'));await user.click(button('我参与的'))
 expect(submit).toHaveBeenCalledExactlyOnceWith('Q: 范围？\nA: [No preference]\n\nQ: 口径？\nA: 我参与的')
})
it('custom text and Escape keep the original free-answer and dismissal protocol',async()=>{
 host=document.createElement('div');document.body.append(host);root=createRoot(host)
 const submit=vi.fn(async()=>{}),dismiss=vi.fn()
 await act(async()=>root!.render(<AskUserInputCard questions={[{question:'范围？',type:'single_select',options:['我的']}]} onSubmitQA={submit} onDismissCard={dismiss}/>))
 const user=userEvent.setup();await user.type(host.querySelector<HTMLInputElement>('[aria-label="自定义回答"]')!,'按原口径{enter}')
 expect(submit).toHaveBeenCalledExactlyOnceWith('按原口径')
 await user.keyboard('{Escape}');expect(dismiss).toHaveBeenCalledTimes(1)
})

it('multi-select and ranked/text questions do not submit before explicit completion',async()=>{
 host=document.createElement('div');document.body.append(host);root=createRoot(host)
 const submit=vi.fn(async()=>{})
 await act(async()=>root!.render(<AskUserInputCard questions={[{question:'优先级？',type:'rank_priorities',options:['甲','乙']},{question:'备注？',type:'text_input'}]} onSubmitQA={submit}/>))
 const user=userEvent.setup();await user.click(button('↑'));await user.click(button('下一步'));await waitFor(()=>expect(host.textContent).toContain('备注？'))
 await user.type(host.querySelector<HTMLInputElement>('[aria-label="备注？"]')!,'保留原格式')
 expect(submit).not.toHaveBeenCalled();await user.click(button('提交'))
 expect(submit).toHaveBeenCalledExactlyOnceWith('Q: 优先级？\nA: Ranked: 1. 乙, 2. 甲\n\nQ: 备注？\nA: 保留原格式')
})
