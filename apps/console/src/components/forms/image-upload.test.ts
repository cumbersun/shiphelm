import { afterEach, expect, it, vi } from 'vitest';
import { uploadImage, validateImage } from './image-upload';
afterEach(() => vi.unstubAllGlobals());
it('rejects unsupported, empty and oversized images before sending them', async () => {
    const request = vi.fn(); vi.stubGlobal('fetch', request);
    expect(() => validateImage(new File(['svg'], 'x.svg', {type:'image/svg+xml'}))).toThrow('PNG');
    expect(() => validateImage(new File([], 'x.png', {type:'image/png'}))).toThrow('为空');
    const large = new File(['png'], 'x.png', {type:'image/png'}); Object.defineProperty(large,'size',{value:21*1024*1024});
    await expect(uploadImage(large, new AbortController().signal)).rejects.toThrow('20MB');
    expect(request).not.toHaveBeenCalled();
});
it('uses browser multipart boundaries and rejects nonpersistent upload URLs', async () => {
    const request = vi.fn().mockResolvedValue(new Response(JSON.stringify({data:{url:'blob:temporary'}}),{status:200})); vi.stubGlobal('fetch',request);
    await expect(uploadImage(new File(['png'],'x.png',{type:'image/png'}),new AbortController().signal)).rejects.toThrow('有效图片地址');
    const init = request.mock.calls[0][1];
    expect(init.body).toBeInstanceOf(FormData); expect(init.headers).toBeUndefined(); expect(init.credentials).toBe('include');
});
it('presents an actionable message instead of exposing storage configuration errors', async () => {
    vi.stubGlobal('fetch',vi.fn().mockResolvedValue(new Response(JSON.stringify({message:'object storage not configured'}),{status:503})));
    await expect(uploadImage(new File(['png'],'x.png',{type:'image/png'}),new AbortController().signal)).rejects.toThrow('联系管理员');
});
