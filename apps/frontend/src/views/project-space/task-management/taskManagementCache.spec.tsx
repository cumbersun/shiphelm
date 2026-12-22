import { QueryClient, QueryObserver } from '@tanstack/react-query';
import { test, expect } from 'vitest';
import { invalidateTaskQueries } from './taskManagementCache';
test('任务编辑使详情、列表、工作台、日历缓存失效，保留无关实体缓存', async () => {
    const client = new QueryClient();
    const keys = [['independent-tasks', 's', 'u', 'id'], ['independent-tasks', 's', 'u', 'list'], ['workbench', 'board'], ['schedule-calendar', 'data'], ['projects', 'list']];
    keys.forEach(key => client.setQueryData(key, { title: '旧值' }));
    await invalidateTaskQueries(client);
    keys.slice(0, 4).forEach(key => expect(client.getQueryState(key)?.isInvalidated).toBe(true));
    expect(client.getQueryState(keys[4])?.isInvalidated).toBe(false);
    client.clear();
});

test('删除任务后刷新列表和投影，但不再次请求已删除详情', async () => {
    const client = new QueryClient();
    const detail = ['independent-tasks', 's', 'u', 'deleted'];
    const list = ['independent-tasks', 's', 'u', 'list'];
    client.setQueryData(detail, {});
    client.setQueryData(list, []);
    await invalidateTaskQueries(client, 'deleted');
    expect(client.getQueryState(detail)?.isInvalidated).toBe(false);
    expect(client.getQueryState(list)?.isInvalidated).toBe(true);
    client.clear();
});


test('普通任务保留刷新失败的默认行为，验收可显式获取刷新错误',async()=>{
    let failed=false;
    const client=new QueryClient({defaultOptions:{queries:{retry:false,staleTime:Infinity}}});
    const queryKey=['workbench','board','all'];
    const queryFn=async()=>{if(failed)throw new Error('刷新失败');return{columns:[]};};
    await client.fetchQuery({queryKey,queryFn});
    const observer=new QueryObserver(client,{queryKey,queryFn});
    const unsubscribe=observer.subscribe(()=>undefined);
    try{
        failed=true;
        await expect(invalidateTaskQueries(client)).resolves.toBeUndefined();
        await expect(invalidateTaskQueries(client,undefined,{throwOnError:true})).rejects.toThrow('刷新失败');
    }finally{unsubscribe();client.clear();}
});
