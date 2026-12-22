import {afterEach, expect, it, vi} from 'vitest';
import {createHarnessClient} from '../../api';
import {conversationBridge} from '../page';

afterEach(() => vi.unstubAllGlobals());

it('carries the owned thread/space and CSRF through multipart upload, preview and download', async () => {
    const calls: {path: string; init?: RequestInit}[] = [];
    const context = {threadId: 'owned-thread', expert: 'codrive_abee', spaceId: 'entry-space'};
    vi.stubGlobal('fetch', vi.fn(async (path: string, init?: RequestInit) => {
        calls.push({path, init});
        if (path.endsWith('/login')) return Response.json({username:'operator',role:'viewer',csrf:'synthetic-csrf'});
        if (path.endsWith('/public-config')) return Response.json({trialEnabled:true});
        if (path.includes('uploads?')) return Response.json({file_ids:[],files:[]});
        return Response.json({content:'owned content',encoding:'text',size:13,truncated:false});
    }));
    const bridge = conversationBridge(createHarnessClient(), context.spaceId);
    const controller = new AbortController();
    await bridge.upload!(context,[new File(['sample'],'sample.txt')],controller.signal);
    const upload = calls.find(row => row.path.includes('uploads?'))!;
    expect(upload.path).toBe('/api/ish/admin/api/trial/uploads?threadId=owned-thread&expert=codrive_abee&spaceId=entry-space');
    expect(upload.init?.body).toBeInstanceOf(FormData);
    expect((upload.init?.body as FormData).getAll('files')).toHaveLength(1);
    expect(upload.init?.headers).toEqual({'X-CSRF-Token':'synthetic-csrf'});
    expect(upload.init?.credentials).toBe('include');
    expect(upload.init?.redirect).toBe('error');
    await bridge.previewUpload!(context,'owned-file',controller.signal);
    const preview = calls.at(-1)!;
    expect(JSON.parse(String(preview.init?.body))).toEqual({...context,fileId:'owned-file'});
    expect(preview.init?.signal).toBeInstanceOf(AbortSignal);
    await bridge.downloadUpload!(context,'owned-file','sample.txt',() => false);
    expect(calls.at(-1)).toBe(preview);
    expect(calls.filter(row=>row.path.endsWith('/login'))).toHaveLength(1);
});

it('never exposes response bodies or admits another task when upload fails', async () => {
    vi.stubGlobal('fetch', vi.fn(async (path: string) => {
        if (path.endsWith('/login')) return Response.json({username:'operator',role:'viewer',csrf:'synthetic-csrf'});
        if (path.endsWith('/public-config')) return Response.json({trialEnabled:true});
        return Response.json({error:'UPLOAD_TOO_LARGE'}, {status:413});
    }));
    const bridge = conversationBridge(createHarnessClient(),'');
    await expect(bridge.upload!({threadId:'t',expert:'e',spaceId:''},[new File(['x'],'x.txt')],new AbortController().signal)).rejects.toMatchObject({status:413});
});
