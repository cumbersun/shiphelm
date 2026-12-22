/** @description Console announcement contract and interaction acceptance with isolated API dependencies. @owner Codrive */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { createMemoryRouter, RouterProvider } from 'react-router-dom';
import { beforeEach, expect, it, vi } from 'vitest';
import { request, ApiError } from '@/lib/api';
import AnnouncementList from './List';
import AnnouncementDetail from './Detail';
import { Editor } from './Editor';
import { Article, safeArticleURL } from './Article';
import { announcementTypes, contentOf, emptyContent, type Announcement } from './api';
import { AnnouncementAuditChanges } from '@/pages/audit/components/AuditDetail';
vi.mock('@/lib/api', async (original) => ({ ...await original<typeof import('@/lib/api')>(), request: vi.fn() }));
const a: Announcement = { ...emptyContent(), id: 'a', title: '新版工作台', body: '## 新功能', type: 'release', status: 'draft', version: 1, sourceVersion: 0, contentRevision: 0, recipientCount: 0, createdBy: 'admin', updatedBy: 'admin', createdAt: '2026-11-17T00:00:00Z', updatedAt: '2026-11-17T00:00:00Z', publishedAt: null, bannerStoppedAt: null, withdrawnAt: null };
beforeEach(() => { vi.mocked(request).mockReset(); });
function editor() { const router = createMemoryRouter([{ path: '/edit', element: <Editor initial={a} /> }, { path: '/announcements', element: <p>公告列表页</p> }, { path: '/announcements/:id', element: <p>发布详情页</p> }], { initialEntries: ['/edit'] }); render(<RouterProvider router={router} />); return router; }
it('supports five categories, including release, without changing the system category', () => { expect(announcementTypes.map((t) => t.value)).toEqual(['maintenance', 'incident', 'product', 'release', 'other']); });
it('protects unsaved editor navigation and allows explicit discard', async () => {
    editor(); fireEvent.change(screen.getByRole('textbox', { name: '公告标题' }), { target: { value: '新的标题' } }); fireEvent.click(screen.getByRole('button', { name: '返回公告列表' }));
    expect(await screen.findByText('放弃未保存的修改？')).toBeTruthy(); fireEvent.click(screen.getByRole('button', { name: '继续填写' }));
    expect((screen.getByRole('textbox', { name: '公告标题' }) as HTMLInputElement).value).toBe('新的标题'); fireEvent.click(screen.getByRole('button', { name: '返回公告列表' })); fireEvent.click(await screen.findByRole('button', { name: '放弃修改' })); expect(await screen.findByText('公告列表页')).toBeTruthy();
});
it('uses server audience and normalized summary before committing publication', async () => {
    vi.mocked(request).mockImplementation(async (path) => {
        if (path.endsWith('/publish-preview')) return { token: 'preview-token', announcementId: a.id, version: 1, content: { ...contentOf(a), summary: '服务端摘要' }, recipientCount: 123, expiresAt: '2026-11-17T03:00:00Z' };
        if (path.includes('/recipients?')) return { items: [], total: 123, page: 1, pageSize: 20 };
        if (path.endsWith('/publish')) return { ...a, status: 'published', version: 2 };
        throw new Error(`Unexpected ${path}`);
    });
    editor(); fireEvent.click(screen.getByRole('button', { name: '发布公告' }));
    expect(await screen.findByText(/将发送给 123 位用户/)).toBeTruthy(); expect(screen.getByText('服务端摘要')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '确认发布' })); expect(await screen.findByText('发布详情页')).toBeTruthy();
    const call = vi.mocked(request).mock.calls.find(([path]) => path.endsWith('/publish'))!;
    expect(JSON.parse(String(call[1]?.body))).toMatchObject({ expectedVersion: 1, previewToken: 'preview-token' });
});
it('preserves input and reuses operation ID after an ambiguous network failure', async () => {
    let calls = 0; vi.mocked(request).mockImplementation(async () => { calls++; if (calls === 1) throw new Error('网络请求失败'); return { ...a, title: '保持内容', version: 2 }; });
    editor(); fireEvent.change(screen.getByRole('textbox', { name: '公告标题' }), { target: { value: '保持内容' } }); fireEvent.click(screen.getByRole('button', { name: '保存草稿' }));
    expect((await screen.findByRole('alert')).textContent).toContain('网络请求失败'); expect((screen.getByRole('textbox', { name: '公告标题' }) as HTMLInputElement).value).toBe('保持内容');
    fireEvent.click(screen.getByRole('button', { name: '保存草稿' })); await waitFor(() => expect(request).toHaveBeenCalledTimes(2));
    expect(JSON.parse(String(vi.mocked(request).mock.calls[0][1]?.body)).operationId).toBe(JSON.parse(String(vi.mocked(request).mock.calls[1][1]?.body)).operationId);
});
it('renders safe Markdown and blocks script/raw HTML URLs', () => {
    expect(safeArticleURL('javascript:alert(1)')).toBe(''); expect(safeArticleURL('data:image/png;base64,xxx')).toBe('');
    const { container } = render(<Article content={{ ...contentOf(a), body: '<script>alert(1)</script>\n\n[危险](javascript:alert)\n\n[说明](https://example.com)\n\n![失效](data:text/html,xxx)' }} />);
    expect(container.querySelector('script')).toBeNull(); expect(container.querySelector('a[href^="javascript"]')).toBeNull(); expect(screen.getByRole('link', { name: '说明' }).getAttribute('rel')).toBe('noopener noreferrer'); expect(screen.getByText(/图片无法显示/)).toBeTruthy();
});
it('renders announcement audit snapshots without treating them as member permissions', () => { render(<AnnouncementAuditChanges before={{ status: 'draft', type: 'release' }} after={{ status: 'published', type: 'release', recipientCount: 123 }} />); expect(screen.getByText('已发布')).toBeTruthy(); expect(screen.getByText('123')).toBeTruthy(); });

it('previews an unsaved article without saving, publishing or querying recipients', async () => {
    editor(); fireEvent.change(screen.getByLabelText('公告标题'),{target:{value:'尚未保存的新标题'}});
    fireEvent.click(screen.getByRole('button',{name:'预览'}));
    const dialog=await screen.findByRole('dialog',{name:'发布预览'});
    expect(within(dialog).getByRole('heading',{name:'尚未保存的新标题'})).toBeTruthy();
    fireEvent.mouseDown(within(dialog).getByRole('tab',{name:'列表摘要'}),{button:0,ctrlKey:false});
    expect(within(dialog).getByText('未填写摘要；发布核对时由服务端从正文生成。')).toBeTruthy();
    expect(request).not.toHaveBeenCalled();
    fireEvent.click(within(dialog).getByRole('button',{name:'关闭'}));
    expect((screen.getByLabelText('公告标题') as HTMLInputElement).value).toBe('尚未保存的新标题');
});
it('uses independent single-line columns and preserves filters when returning from detail', async () => {
    const published={...a,createdUser:{id:'a',name:'创建者'},updatedAt:'2026-11-18T03:00:00Z',status:'published',recipientCount:2,publishedAt:a.updatedAt,summary:'公告阅读摘要'};
    vi.mocked(request).mockImplementation(async (path)=>{
        if(path.startsWith('/announcements?'))return {items:[published],total:1,page:1,pageSize:20};
        if(path==='/announcements/a')return published;
        if(path.includes('audit-logs')||path.includes('/recipients?'))return {items:[],total:0,page:1,pageSize:20};
        throw new Error(path);
    });
    const router=createMemoryRouter([{path:'/announcements',element:<AnnouncementList/>},{path:'/announcements/:id',element:<AnnouncementDetail/>}],{initialEntries:['/announcements?type=release&q=新版']});
    render(<RouterProvider router={router}/>);
    const table=await screen.findByRole('table');
    expect(within(table).getAllByRole('columnheader').map((n)=>n.textContent)).toEqual(['公告标题','类型','状态','接收范围','横幅','发布时间（UTC+08）','创建时间','创建用户','修改时间','修改用户','操作']);
    const row=within(table).getAllByRole('row')[1]; const cells=within(row).getAllByRole('cell');
    expect(cells.slice(6,10).map(cell => cell.textContent)).toEqual(['2026-11-17 08:00',expect.stringContaining('创建者'),'2026-11-18 11:00','未记录']);
    expect(cells[0].textContent).toBe('新版工作台'); expect(cells[1].textContent).toBe('版本更新'); expect(cells[0].querySelector('p')).toBeNull();
    fireEvent.click(within(row).getByRole('link',{name:'查看'}));
    expect(await screen.findByText('公告阅读摘要')).toBeTruthy();
    expect(screen.getByRole('heading',{name:'发布信息'})).toBeTruthy(); expect(screen.queryByRole('button',{name:'正文与预览'})).toBeNull();
    expect(screen.getByRole('heading',{name:'新版工作台'}).closest('article')?.parentElement?.parentElement?.classList.contains('announcement-layout')).toBe(true);
    fireEvent.click(screen.getByRole('button',{name:'返回公告列表'}));
    await waitFor(()=>expect(router.state.location.pathname).toBe('/announcements'));
    expect(router.state.location.search).toContain('type=release');expect(router.state.location.search).toContain('q=');
});

it('copies Markdown code and opens images in the shared preview dialog', async () => {
    const copy=vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator,'clipboard',{configurable:true,value:{writeText:copy}});
    render(<Article content={{...a,body:'```sh\npnpm build\n```\n\n![布局示意](https://example.com/layout.png)'}}/>);
    fireEvent.click(screen.getByRole('button',{name:'复制代码'}));
    expect(await screen.findByText('已复制')).toBeTruthy();expect(copy).toHaveBeenCalledWith('pnpm build\n');
    fireEvent.click(screen.getByRole('button',{name:'放大图片：布局示意'}));
    const dialog=await screen.findByRole('dialog',{name:'布局示意'});
    expect(within(dialog).getByRole('img',{name:'布局示意'}).getAttribute('src')).toBe('https://example.com/layout.png');
    fireEvent.click(within(dialog).getByRole('button',{name:'关闭'}));
    await waitFor(()=>expect(screen.queryByRole('dialog')).toBeNull());
});

it('enables list filtering only for changed, normalized conditions and applies the search', async () => {
    vi.mocked(request).mockResolvedValue({items:[],total:0,page:1,pageSize:20});
    const router=createMemoryRouter([{path:'/announcements',element:<AnnouncementList/>}],{initialEntries:['/announcements']});
    render(<RouterProvider router={router}/>); await screen.findByText('暂无数据');
    expect((screen.getByRole('button',{name:'筛选'}) as HTMLButtonElement).disabled).toBe(true);
    fireEvent.change(screen.getByRole('textbox',{name:'搜索公告标题'}),{target:{value:'  版本更新  '}});
    fireEvent.click(screen.getByRole('button',{name:'筛选'}));
    await waitFor(()=>expect(new URLSearchParams(router.state.location.search).get('q')).toBe('版本更新'));
    await screen.findByText('暂无数据');
    expect((screen.getByRole('button',{name:'筛选'}) as HTMLButtonElement).disabled).toBe(true);
    fireEvent.click(screen.getByRole('button',{name:'清除'}));
    await waitFor(()=>expect(router.state.location.search).toBe(''));
});


it('marks conditional publication requirements while allowing an incomplete draft to be saved', async () => {
    vi.mocked(request).mockResolvedValue({...a,title:'',version:2});
    editor();
    expect(screen.getByRole('textbox',{name:'公告标题'}).getAttribute('aria-required')).toBe('true');
    expect(screen.getByRole('textbox',{name:'列表摘要'}).getAttribute('aria-required')).toBe('false');
    expect(screen.getByRole('combobox',{name:'公告类型'}).getAttribute('aria-required')).toBe('true');
    expect(screen.getByRole('radiogroup',{name:'接收范围'}).getAttribute('aria-required')).toBe('true');
    expect(screen.queryByLabelText('横幅文案')).toBeNull();
    fireEvent.click(screen.getByRole('switch',{name:'开启顶部横幅'}));
    expect(screen.getByRole('textbox',{name:'横幅文案'}).getAttribute('aria-required')).toBe('true');
    expect(screen.getByRole('button',{name:'结束时间 · UTC+08:00'}).getAttribute('aria-required')).toBe('true');
    fireEvent.click(screen.getByRole('switch',{name:'开启顶部横幅'}));
    fireEvent.change(screen.getByRole('textbox',{name:'公告标题'}),{target:{value:''}});
    fireEvent.click(screen.getByRole('button',{name:'保存草稿'}));
    await waitFor(()=>expect(request).toHaveBeenCalledTimes(1));
    expect(JSON.parse(String(vi.mocked(request).mock.calls[0][1]?.body))).toMatchObject({title:'',bannerEnabled:false});
});
it('associates publication selection errors with their control and focuses the invalid recipient input', async () => {
    vi.mocked(request).mockRejectedValue(new ApiError('请选择接收人',422,undefined,{recipientIds:'请选择至少一位接收人'}));
    editor(); fireEvent.click(screen.getByRole('radio',{name:'指定用户 选择需要收到公告的成员'}));
    fireEvent.click(screen.getByRole('button',{name:'发布公告'}));
    await screen.findByText('请选择至少一位接收人');
    const input=screen.getByRole('combobox',{name:'接收人'});
    expect(input.getAttribute('aria-invalid')).toBe('true');
    expect(input.getAttribute('aria-describedby')).toBe('error-recipientIds');
    await waitFor(()=>expect(document.activeElement).toBe(input));
});
it('associates a rejected type with the required selector instead of leaving it visually valid', async () => {
    vi.mocked(request).mockRejectedValue(new ApiError('类型不可用',422,undefined,{type:'请选择公告类型'}));
    editor(); fireEvent.click(screen.getByRole('button',{name:'发布公告'}));
    await screen.findByText('请选择公告类型');
    const select=screen.getByRole('combobox',{name:'公告类型'});
    expect(select.getAttribute('aria-invalid')).toBe('true');
    expect(select.getAttribute('aria-describedby')).toBe('error-type');
    await waitFor(()=>expect(document.activeElement).toBe(select));
});
