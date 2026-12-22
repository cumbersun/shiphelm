import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { act, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { StrictMode } from 'react';
import { MemoryRouter, useLocation, useNavigate } from 'react-router-dom';
import { ConversationPage } from '../page';
import type { HarnessClient } from '../../api';
import type { Catalog } from '../../types';

const space = '11111111-1111-4111-8111-111111111111';
const otherSpace = '22222222-2222-4222-8222-222222222222';
const first = '33333333-3333-4333-8333-333333333333';
const second = '44444444-4444-4444-8444-444444444444';
const catalog: Catalog = {experts: ['abee', 'review'].map(key => ({key, name:key, version:'v1', active:true, model:key, skills:[], tools:[]})), assistants:[]};
const identity = {username:'alice', role:'viewer' as const};
const url = (thread = '', expert = 'abee', selectedSpace = space) => `/harness/trial?e2eCase=restore&expert=${expert}&spaceId=${selectedSpace}${thread ? `&thread=${thread}` : ''}`;

function Probe() {
    const location = useLocation(), navigate = useNavigate();
    return <><output data-testid="location">{location.search}</output><button onClick={() => navigate(-1)}>浏览器后退</button><button onClick={() => navigate(1)}>浏览器前进</button></>;
}
function setup(options: {history?: (body: Record<string, unknown>) => Promise<unknown>; visibleSpaces?: string[]} = {}) {
    const calls: {path:string; body:Record<string, unknown>}[] = [];
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({code:200, data:{list:(options.visibleSpaces ?? [space, otherSpace]).map(id => ({id, name:id === space ? '空间甲' : '空间乙'})), total:(options.visibleSpaces ?? [space, otherSpace]).length}}))));
    const request = async <T,>(path: string, body: Record<string, unknown>): Promise<T> => {
        calls.push({path, body});
        if (path === 'trial/uploads/config') return {allowed_extensions:['.txt'], max_file_size_mb:2, max_total_size_mb:10, max_files_per_message:5, max_text_chars_per_file:8000} as T;
        if (path === 'trial/threads') return {threads:[{threadId:first, title:'第一条原会话', updatedAt:'2026-11-18T00:00:00Z'}, {threadId:second, title:'第二条原会话', updatedAt:'2026-11-18T01:00:00Z'}], more:false} as T;
        if (path === 'trial/history') return (options.history ? await options.history(body) : {turns:[{id:`run-${body.threadId}`, input:'原问题', status:'completed', text:body.threadId === first ? '第一条原回答' : '第二条原回答'}], before:null}) as T;
        if (path === 'trial/run') return {id:'new-run', status:'queued'} as T;
        if (path === 'trial/status') return {status:'completed', text:'新回复', events:[], more:false, messages:[], artifacts:[]} as T;
        throw Error(`Unexpected ${path}`);
    };
    const client = {request, raw:vi.fn()} as unknown as HarnessClient;
    function mount(path = url(), entries = [path], index = entries.length - 1) {
        return render(<StrictMode><MemoryRouter initialEntries={entries} initialIndex={index}><ConversationPage client={client} catalog={catalog} identity={identity} enabled/><Probe/></MemoryRouter></StrictMode>);
    }
    return {calls, mount};
}
beforeEach(() => vi.stubGlobal('ResizeObserver', class {observe(){} disconnect(){}}));
afterEach(() => vi.unstubAllGlobals());

it('restores expert, visible space and exact persistent thread from a refreshed URL without submitting a run', async () => {
    const {mount, calls} = setup(); mount(url(first, 'review'));
    await screen.findByText('第一条原回答');
    expect(screen.getByRole('combobox', {name:'对话专家'}).textContent).toBe('review');
    expect(screen.getByRole('combobox', {name:'对话空间'}).textContent).toBe('空间甲');
    expect(calls.filter(c => c.path === 'trial/history')).toEqual([{path:'trial/history', body:{threadId:first, expert:'review', spaceId:space}}]);
    expect(calls.some(c => c.path === 'trial/run')).toBe(false);
});

it('records selected history in the URL, preserves unrelated query parameters, and clears thread on new conversation', async () => {
    const {mount, calls} = setup(); mount(); const user = userEvent.setup();
    await user.click(await screen.findByRole('button', {name:/第一条原会话/}));
    await screen.findByText('第一条原回答');
    expect(screen.getByTestId('location').textContent).toContain(`thread=${first}`);
    expect(screen.getByTestId('location').textContent).toContain('e2eCase=restore');
    await user.click(screen.getByRole('button', {name:'新对话'}));
    expect(screen.getByTestId('location').textContent).not.toContain('thread=');
    expect(screen.getByText('开始与专家对话')).toBeTruthy();
    expect(calls.some(c => c.path === 'trial/run')).toBe(false);
});

it('restores the correct same-scope history on browser back and forward', async () => {
    const {mount, calls} = setup(); mount(url(second), [url(first), url(second)]); const user = userEvent.setup();
    await screen.findByText('第二条原回答');
    await user.click(screen.getByRole('button', {name:'浏览器后退'}));
    await screen.findByText('第一条原回答');
    expect(screen.queryByText('第二条原回答')).toBeNull();
    await user.click(screen.getByRole('button', {name:'浏览器前进'}));
    await screen.findByText('第二条原回答');
    expect(calls.filter(c => c.path === 'trial/history').map(c => c.body.threadId)).toEqual([second, first, second]);
    expect(calls.some(c => c.path === 'trial/run')).toBe(false);
});

it('changes expert and visible space through the URL without retaining another scope thread', async () => {
    const {mount, calls} = setup(); mount(url(first)); const user = userEvent.setup();
    await screen.findByText('第一条原回答');
    await user.click(screen.getByRole('combobox', {name:'对话专家'}));
    await user.click(await screen.findByRole('option', {name:'review'}));
    expect(screen.getByTestId('location').textContent).toContain('expert=review');
    expect(screen.getByTestId('location').textContent).not.toContain('thread=');
    await user.click(screen.getByRole('combobox', {name:'对话空间'}));
    await user.click(await screen.findByRole('option', {name:'空间乙'}));
    await waitFor(() => expect(screen.getByRole('combobox', {name:'对话空间'}).textContent).toBe('空间乙'));
    expect(screen.getByTestId('location').textContent).toContain(`spaceId=${otherSpace}`);
    expect(calls.filter(c => c.path === 'trial/history')).toHaveLength(1);
    expect(calls.at(-1)?.body).toMatchObject({expert:'review', spaceId:otherSpace});
});

it('keeps a hidden-space thread closed instead of falling back to unrestricted history', async () => {
    const {mount, calls} = setup({visibleSpaces:[otherSpace]}); mount(url(first));
    await screen.findByText('此对话的空间当前不可见，请核对入口或重试');
    expect(calls.some(c => c.path === 'trial/history' || c.path === 'trial/threads' || c.path === 'trial/run')).toBe(false);
    expect((screen.getByRole('button', {name:'发送消息'}) as HTMLButtonElement).disabled).toBe(true);
});

it.each([url('bad-id'), url(first, 'unknown'), url(first, 'abee', 'not-a-space')])('rejects an invalid thread route without loading another expert or space: %s', async path => {
    const {mount, calls} = setup(); mount(path);
    await screen.findByText('对话入口无效，请从对话记录重新打开');
    expect(calls).toEqual([]);
});

it('retains the exact owned context and one admission when sending from a new conversation', async () => {
    const {mount, calls} = setup(); mount(); const user = userEvent.setup();
    await screen.findByRole('button', {name:/第一条原会话/});
    await user.type(screen.getByRole('textbox', {name:'发送给专家的消息'}), '这次新查询');
    await user.click(screen.getByRole('button', {name:'发送消息'}));
    await screen.findByText('新回复');
    const admissions = calls.filter(c => c.path === 'trial/run');
    expect(admissions).toHaveLength(1);
    expect(admissions[0].body).toMatchObject({expert:'abee', spaceId:space, input:'这次新查询'});
    expect(screen.getByTestId('location').textContent).toContain(`thread=${admissions[0].body.threadId}`);
    expect(calls.some(c => c.path === 'trial/history')).toBe(false);
});

it('restores a running thread by following the original run and never re-admits it', async () => {
    const {mount, calls} = setup({history:async () => ({turns:[{id:'existing-run', input:'原请求', status:'running'}], before:null})}); mount(url(first));
    await screen.findByText('新回复');
    expect(calls.filter(c => c.path === 'trial/status').map(c => c.body)).toEqual([{threadId:first, expert:'abee', spaceId:space, id:'existing-run', after:0}]);
    expect(calls.some(c => c.path === 'trial/run')).toBe(false);
});

it('does not let a late response replace the history selected through browser navigation', async () => {
    let settle: (value: unknown) => void = () => {};
    const {mount, calls} = setup({history:async body => body.threadId === first ? new Promise(resolve => {settle=resolve;}) : {turns:[{id:'r2', input:'第二题', status:'completed', text:'第二条原回答'}], before:null}});
    mount(url(first), [url(second), url(first)]);
    await waitFor(() => expect(calls.some(c => c.path === 'trial/history')).toBe(true));
    await userEvent.setup().click(screen.getByRole('button', {name:'浏览器后退'}));
    await screen.findByText('第二条原回答');
    await act(async () => settle({turns:[{id:'late', input:'旧题', status:'completed', text:'迟到回答'}], before:null}));
    expect(screen.queryByText('迟到回答')).toBeNull();
});
