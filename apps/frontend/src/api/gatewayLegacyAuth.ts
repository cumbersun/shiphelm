const protectedRequests = new Set([
    'POST /api/chat',
    'GET /api/usage',
    'POST /api/usage/claude/login',
    'POST /api/launch',
    'POST /api/fs/ls',
    'POST /api/workspace',
    'PUT /api/gateway/enable',
]);

/** A local browser capability, not a platform login or an internal service token. */
export async function authorizeLegacyGatewayRequest(
    gatewayUrl: string,
    path: string,
    headers: Record<string, string>,
    signal?: AbortSignal,
    method = 'GET',
): Promise<RequestInit> {
    // Fetch defaults to GET and normalizes standard HTTP method names to uppercase.
    if (!protectedRequests.has(`${method.toUpperCase()} ${path.split('?')[0]}`)) return { headers };

    const controller = new AbortController();
    const cancel = () => controller.abort(signal?.reason);
    if (signal?.aborted) cancel();
    else signal?.addEventListener('abort', cancel, { once: true });
    const timer = setTimeout(() => controller.abort(), 5000);
    let payload;
    try {
        controller.signal.throwIfAborted();
        // Do not cache a process-scoped nonce: restarting Gateway invalidates it.
        const response = await fetch(`${gatewayUrl}/api/gateway/maintenance`, {
            method: 'GET',
            credentials: 'omit',
            cache: 'no-store',
            redirect: 'error',
            signal: controller.signal,
        });
        if (!response.ok) throw new Error('无法验证本机连接，请更新本地代理并重新连接');
        payload = await response.json().catch(() => null);
        controller.signal.throwIfAborted();
    } finally {
        clearTimeout(timer);
        signal?.removeEventListener('abort', cancel);
    }
    const nonce = payload?.data?.nonce;
    if (payload?.code !== 200 || payload?.data?.protocol !== 1 || typeof nonce !== 'string' || !/^[a-f0-9]{64}$/.test(nonce)) {
        throw new Error('本地代理未提供有效连接凭据，请更新后重试');
    }

    const authenticatedHeaders = { ...headers };
    for (const name of Object.keys(authenticatedHeaders)) {
        if (name.toLowerCase() === 'authorization') delete authenticatedHeaders[name];
    }
    authenticatedHeaders.Authorization = `Bearer ${nonce}`;
    return {
        headers: authenticatedHeaders,
        credentials: 'omit',
        redirect: 'error',
        cache: 'no-store',
    };
}
