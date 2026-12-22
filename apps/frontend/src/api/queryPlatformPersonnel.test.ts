import {expect,it,vi} from 'vitest';
const mocks=vi.hoisted(()=>({post:vi.fn(),patch:vi.fn()}));
vi.mock('@/utils/request',()=>({request:mocks,getApiErrorCode:(error:{code?:string})=>error.code}));
vi.mock('@/store/useCurrentUserStore',()=>({useCurrentUserStore:{getState:()=>({user:{userId:'actual-user',username:'李四'}})}}));
import {searchQueryPlatform,queryGroupsPlatform,createQueryView,patchQueryView,saveQueryViewAs,createQueryViewQuickFilter,patchQueryViewQuickFilter} from './queryPlatformApi';
it('forwards cancellation to the query transport', async () => {
    const controller = new AbortController();
    mocks.post.mockResolvedValueOnce({ data: { items: [], pagination: { page: 1, pageSize: 20, total: 0, hasMore: false } } });
    await searchQueryPlatform({ entity: 'work_item', filter: { field: 'status', operator: 'equals', value: 'new' } }, controller.signal);
    expect(mocks.post).toHaveBeenLastCalledWith('/api/query/search', expect.anything(), { skipErrorToast: true, signal: controller.signal });
    mocks.post.mockClear();
});
it('queries and every view save path send a concrete UUID-compatible personnel value',async()=>{
 for(const call of [(p:never)=>searchQueryPlatform(p),(p:never)=>queryGroupsPlatform(p),(p:never)=>createQueryView(p),(p:never)=>patchQueryView('v',p),(p:never)=>saveQueryViewAs('v',p),(p:never)=>createQueryViewQuickFilter('v',p),(p:never)=>patchQueryViewQuickFilter('v','q',p)]){
  mocks.post.mockResolvedValue({data:{items:[],pagination:{page:1,pageSize:20,total:0,hasMore:false}}});mocks.patch.mockResolvedValue({data:{}});
  const payload={entity:'mission',filter:{field:'created_by',operator:'equals',value:'$current_user'}};
  await call(payload as never);
  const calls=(mocks.patch.mock.calls.length?mocks.patch:mocks.post).mock.calls;
  const sent=calls[calls.length-1]?.[1];
  expect(sent.filter.value).toBe('actual-user');expect(payload.filter.value).toBe('$current_user');
  mocks.post.mockClear();mocks.patch.mockClear();
 }
});

it('keeps master query error localization together with legacy personnel conversion', async () => {
    const payload = { entity: 'work_item', filter: { field: 'created_by', operator: 'equals', value: '$current_user' } };
    mocks.post.mockRejectedValueOnce({ code: '403' });
    await expect(searchQueryPlatform(payload)).rejects.toThrow('无权查看该空间的查询数据。');
    expect(mocks.post).toHaveBeenLastCalledWith('/api/query/search', expect.objectContaining({ filter: expect.objectContaining({ value: 'actual-user' }) }), { skipErrorToast: true });
    mocks.post.mockRejectedValueOnce({ code: '400' });
    await expect(queryGroupsPlatform({ ...payload, groupBy: [] })).rejects.toThrow('请先选择空间后再查询。');
    expect(mocks.post).toHaveBeenLastCalledWith('/api/query/groups', expect.objectContaining({ filter: expect.objectContaining({ value: 'actual-user' }) }), { skipErrorToast: true });
    mocks.post.mockClear();
});
