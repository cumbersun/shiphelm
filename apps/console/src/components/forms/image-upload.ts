/** Console adapter for the shared authenticated material upload endpoint. */
export const IMAGE_ACCEPT = 'image/png,image/jpeg,image/gif,image/webp';
export function validateImage(file: File) {
    if (!IMAGE_ACCEPT.split(',').includes(file.type)) throw new Error('请选择 PNG、JPEG、GIF 或 WebP 图片');
    if (file.size > 20 * 1024 * 1024) throw new Error('单张图片不能超过 20MB');
    if (!file.size) throw new Error('图片为空，请重新选择');
}
export async function uploadImage(file: File, signal: AbortSignal): Promise<string> {
    validateImage(file);
    const body = new FormData(); body.append('file', file);
    let response: Response;
    try { response = await fetch('/api/projects/materials', { method: 'POST', credentials: 'include', body, signal: AbortSignal.any([signal, AbortSignal.timeout(60000)]) }); }
    catch { throw new Error(signal.aborted ? '已取消图片上传' : '图片上传超时或网络异常，请重试'); }
    if (response.status === 401) window.dispatchEvent(new CustomEvent('console:access-invalid'));
    const result = await response.json().catch(() => null);
    if (!response.ok) throw new Error(response.status === 401 ? '登录已失效，请重新登录后上传' : response.status === 413 ? '图片过大，请压缩后重试' : response.status === 403 ? '没有上传图片的权限' : '图片上传失败，请重试；若仍失败请联系管理员');
    const url = result?.data?.url;
    if (typeof url !== 'string' || !/^https?:\/\//i.test(url)) throw new Error('上传服务未返回有效图片地址');
    return url;
}
