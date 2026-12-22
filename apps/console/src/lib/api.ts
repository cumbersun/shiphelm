import type { Audit, Member, Me, HarnessIdentity, Mutation, Page, User } from './types';
export class ApiError extends Error {
    constructor(
        message: string,
        public status: number,
        public reason?: string,
        public fieldErrors?: Record<string, string>,
    ) {
        super(message);
    }
}
export async function request<T>(path: string, init?: RequestInit): Promise<T> {
    let response: Response;
    try {
        response = await fetch(`/api/console${path}`, {
            credentials: 'include',
            ...init,
            headers: { 'Content-Type': 'application/json', ...init?.headers },
            signal: init?.signal ?? AbortSignal.timeout(15000),
        });
    } catch {
        throw new ApiError(
            '网络请求失败，请重试；保存请求请先刷新核对实际结果。',
            0,
        );
    }
    if (!response.headers.get('content-type')?.includes('application/json')) {
        if (path !== '/me' && path !== '/harness/identity' && (response.status === 401 || response.status === 403))
            window.dispatchEvent(new CustomEvent('console:access-invalid'));
        throw new ApiError(
            '服务未返回有效数据，请检查连接后重试。',
            response.status,
        );
    }
    const body = await response.json();
    if (path !== '/me' && path !== '/harness/identity' && (response.status === 401 || response.status === 403))
        window.dispatchEvent(new CustomEvent(body.data?.reason === 'MODULE_FORBIDDEN' ? 'console:module-invalid' : 'console:access-invalid'));
    if (!response.ok)
        throw new ApiError(
            body.message || '请求失败',
            response.status,
            body.data?.reason,
            body.data?.fieldErrors,
        );
    return body.data as T;
}
export const api = {
    harnessIdentity: () => request<HarnessIdentity>('/harness/identity'),
    me: () => request<Me>('/me'),
    members: (query: string) => request<Page<Member>>(`/members?${query}`),
    users: (query: string, signal?: AbortSignal) =>
        request<Page<User>>(`/users/search?q=${encodeURIComponent(query)}`, {
            signal,
        }),
    create: (userId: string, input: Mutation) =>
        request<Member>('/members', {
            method: 'POST',
            body: JSON.stringify({
                userId,
                role: input.role,
                moduleKeys: input.moduleKeys,
            }),
        }),
    update: (userId: string, input: Mutation) =>
        request<Member>(`/members/${userId}`, {
            method: 'PUT',
            body: JSON.stringify(input),
        }),
    audits: (query: string) => request<Page<Audit>>(`/audit-logs?${query}`),
    audit: (id: string) => request<Audit>(`/audit-logs/${id}`),
};
