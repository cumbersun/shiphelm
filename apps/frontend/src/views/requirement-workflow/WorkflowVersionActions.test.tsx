import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ThemeProvider } from '@gate/gate-ui';
import { WorkflowVersionActions } from './WorkflowVersionActions';
import type { TaskWorkflow } from './runtimeApi';
import { request } from '@/utils/request';
import { readFileSync } from 'node:fs';
const workflowStyles = readFileSync('src/views/requirement-workflow/workflow.css', 'utf8');
const manualStyles = readFileSync('src/views/requirement-workflow/manualWorkflow.css', 'utf8');
vi.mock('@/utils/request', () => ({ request: { post: vi.fn() } }));
let data: TaskWorkflow;
const updated = vi.fn(async () => {}), history = vi.fn();
beforeEach(() => {
 vi.stubGlobal('matchMedia', (query: string) => ({ matches: false, media: query, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {} }));
 data={workItemId:'task',publication:{id:'p1',version:1,graph:{nodes:[]}},instance:{id:'i1',currentStepId:null,status:'ACTIVE',stateVersion:1,steps:[]},update:{publication:{id:'p2',version:2},processed:true,running:false,changes:[{node:'检索',field:'节点指令',before:'旧规则',after:'新规则'}]},history:[{id:'i1',version:1,roundNo:2,status:'ACTIVE'},{id:'old',version:0,roundNo:1,status:'SUPERSEDED'}]};
 vi.mocked(request.post).mockResolvedValue({data:{}});
});
afterEach(()=>{cleanup();vi.clearAllMocks();vi.unstubAllGlobals();});
function mount(historical=false){render(<QueryClientProvider client={new QueryClient()}><ThemeProvider><WorkflowVersionActions taskId="task" data={data} canUpdate historical={historical} onUpdated={updated} onHistory={history}/></ThemeProvider></QueryClientProvider>);}
test('sidebar styles preserve warning color and full-size update icon', () => {
 mount();
 const trigger = screen.getByRole('button', { name: '按最新版本重新开始' }).cloneNode(true) as HTMLButtonElement;
 const host = document.createElement('section');
 host.className = 'wf-workspace wf-manual-workspace';
 host.innerHTML = '<aside class="wf-sidebar"><div class="wf-side-title"></div></aside>';
 const styles = document.createElement('style');
 // JSDOM does not resolve inherited custom properties; substitute only the color token.
 styles.textContent = (workflowStyles + manualStyles).split('var(--tag-status-warning-fg)').join('#ff8800');
 document.head.append(styles);
 document.body.append(host);
 host.querySelector('.wf-side-title')!.append(trigger);
 try {
  expect(parseFloat(getComputedStyle(trigger).padding)).toBe(0);
  expect(getComputedStyle(trigger).color).toBe('rgb(255, 136, 0)');
  expect(getComputedStyle(trigger.querySelector('svg')!).width).toBe('14px');
  expect(getComputedStyle(trigger.querySelector('svg')!).flexShrink).toBe('0');
 } finally { styles.remove(); host.remove(); }
});
test('shows changes, asks before restarting processed workflow, and No performs no mutation',async()=>{
 mount();
 const trigger = screen.getByRole('button',{name:'按最新版本重新开始'});
 expect(trigger.querySelector('svg.tabler-icon-alert-triangle')).toBeTruthy();
 expect(trigger.textContent).toBe('');
 fireEvent.click(trigger);
 expect(await screen.findByText(/所有节点需重新处理/)).toBeTruthy();expect(screen.getByText('旧规则')).toBeTruthy();expect(screen.getByText('新规则')).toBeTruthy();expect(request.post).not.toHaveBeenCalled();
 fireEvent.click(screen.getByRole('button',{name:'否'}));expect(request.post).not.toHaveBeenCalled();
});
test.each([true,false])('sends explicit current and target identities (processed=%s)',async processed=>{
 data.update!.processed=processed;mount();fireEvent.click(screen.getByRole('button',{name:'按最新版本重新开始'}));
 if(!processed)expect(await screen.findByText(/尚未处理/)).toBeTruthy();
 fireEvent.click(await screen.findByRole('button',{name:'是，更新'}));await waitFor(()=>expect(updated).toHaveBeenCalledOnce());
 expect(request.post).toHaveBeenCalledWith('/api/work-items/task/workflow/restart',expect.objectContaining({expectedPublicationId:'p1',targetPublicationId:'p2',expectedInstanceId:'i1',confirmRestart:processed}));expect(history).toHaveBeenCalledWith(undefined);
});
test('active AI disables confirmation and shows explanation',async()=>{
 data.update!.running=true;mount();fireEvent.click(screen.getByRole('button',{name:'按最新版本重新开始'}));expect(await screen.findByText(/AI 正在运行、排队或保存结果/)).toBeTruthy();
 expect(screen.getByRole('button',{name:'是，更新'}).hasAttribute('disabled')).toBe(true);expect(request.post).not.toHaveBeenCalled();
});
test('backend race rejection stays visible and reloads latest update information',async()=>{
 vi.mocked(request.post).mockRejectedValue(Object.assign(new Error('AI 正在运行'),{status:409}));mount();fireEvent.click(screen.getByRole('button',{name:'按最新版本重新开始'}));fireEvent.click(await screen.findByRole('button',{name:'是，更新'}));expect(await screen.findByText('AI 正在运行')).toBeTruthy();expect(updated).toHaveBeenCalledOnce();
});
test('history navigates to the old instance and offers a return to current',async()=>{
 mount();expect(screen.queryByRole('button',{name:'历史'})).toBeNull();fireEvent.mouseEnter(screen.getByRole('button',{name:'发布版本：v1'}));fireEvent.click(await screen.findByRole('button',{name:'历史'}));fireEvent.click(await screen.findByRole('button',{name:'第 1 轮 · v0 · 只读历史'}));expect(history).toHaveBeenCalledWith('old');cleanup();mount(true);expect(screen.queryByRole('button',{name:'按最新版本重新开始'})).toBeNull();fireEvent.click(screen.getByRole('button',{name:'返回当前流程'}));expect(history).toHaveBeenCalledWith(undefined);
});

test('version summary separates versions and compact preservation notice', async () => {
 mount(); fireEvent.click(screen.getByRole('button', { name: '按最新版本重新开始' }));
 expect(await screen.findByText('当前 v1')).toBeTruthy();
 expect(screen.getByText('最新 v2')).toBeTruthy();
 expect(screen.getByText('旧对话、文档保留在执行历史中。')).toBeTruthy();
 expect(screen.queryByText(/是否更新/)).toBeNull();
 expect(request.post).not.toHaveBeenCalled();
});
test('displays readable policy and nested configuration returned by the difference endpoint', async () => {
 data.update!.changes = [{ node: '业务节点', field: '会话策略', before: '未配置', after: '启用：是' }, { node: '生成文档', field: '确认与重新处理规则', before: '无文档时允许跳过：否', after: '无文档时允许跳过：是' }];
 mount(); fireEvent.click(screen.getByRole('button', { name: '按最新版本重新开始' }));
 expect(await screen.findByText('业务节点 · 会话策略')).toBeTruthy();
 expect(screen.getByText('启用：是')).toBeTruthy();
 expect(screen.getByText('无文档时允许跳过：是')).toBeTruthy();
 expect(screen.queryByText(/conversationPolicy|allowEmptyDocuments/)).toBeNull();
});

test('update uses a tooltip instead of the native title', async () => {
 mount();
 const trigger = screen.getByRole('button', { name: '按最新版本重新开始' });
 expect(trigger.hasAttribute('title')).toBe(false);
 fireEvent.mouseEnter(trigger);
 expect(await screen.findByRole('tooltip')).toHaveProperty('textContent', 'Workflow 有新版本，点击更新');
});
