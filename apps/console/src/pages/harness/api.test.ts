import {afterEach, expect, it, vi} from 'vitest';
import {createHarnessClient} from './api';

afterEach(() => {vi.restoreAllMocks(); vi.unstubAllGlobals();});

it.each([
    ['THREAD_RECOVERY_REQUIRED', '核对已有执行结果'],
    ['THREAD_BUSY', '仍有请求处理中'],
])('explains %s as an execution state without claiming the expert version changed', async (code, explanation) => {
    let admissions = 0;
    vi.stubGlobal('fetch', vi.fn(async (path: string) => {
        if (path.endsWith('/login')) return Response.json({username:'operator', role:'viewer', csrf:'fixture'});
        if (path.endsWith('/public-config')) return Response.json({});
        admissions++;
        return Response.json({error:code}, {status:409});
    }));
    await expect(createHarnessClient().request('trial/run', {requestId:'same-request'})).rejects.toMatchObject({status:409, message:expect.stringContaining(explanation)});
    expect(admissions).toBe(1);
});

it.each(['ACTOR_CAPACITY_EXCEEDED', 'OWNER_QUEUE_FULL', 'QUEUE_FULL'])('explains %s without retrying admission or treating capacity as a sign-in failure', async (code) => {
    let admissions = 0;
    const accessInvalid = vi.fn();
    window.addEventListener('console:access-invalid', accessInvalid);
    try {
        vi.stubGlobal('fetch', vi.fn(async (path: string) => {
            if (path.endsWith('/login')) return Response.json({username:'operator', role:'viewer', csrf:'fixture'});
            if (path.endsWith('/public-config')) return Response.json({});
            admissions++;
            return Response.json({error:code}, {status:429});
        }));
        await expect(createHarnessClient().request('trial/run', {requestId:'same-request'})).rejects.toMatchObject({
            status:429, message:expect.stringContaining('本次尚未开始处理'),
        });
        expect(admissions).toBe(1);
        expect(accessInvalid).not.toHaveBeenCalled();
    } finally {
        window.removeEventListener('console:access-invalid', accessInvalid);
    }
});

it('an already open tab uses the shared current CSRF after another tab signs in, without replaying its write', async () => {
    let cookie = '', serial = 0, writes = 0;
    vi.spyOn(document, 'cookie', 'get').mockImplementation(() => cookie);
    vi.stubGlobal('fetch', vi.fn(async (path: string, init?: RequestInit) => {
        if (path.endsWith('/login')) {
            const csrf = String(++serial).padStart(64, 'a');
            cookie = `ish_admin_csrf=${csrf}`;
            return Response.json({username:'operator', role:'editor', csrf});
        }
        if (path.endsWith('/public-config')) return Response.json({});
        const live = cookie.split('=')[1];
        if (new Headers(init?.headers).get('X-CSRF-Token') !== live)
            return Response.json({error:'ISH_ADMIN_SESSION_DENIED'}, {status:401});
        writes++;
        return Response.json({archived:true});
    }));
    const older = createHarnessClient(), newer = createHarnessClient();
    await older.open(); await newer.open();
    await expect(older.request('system-mcps/archive', {key:'owned', revision:'4', archived:true})).resolves.toEqual({archived:true});
    expect(writes).toBe(1); expect(serial).toBe(2);
});

it('keeps the legacy handshake fallback and never retries an unknown write failure', async () => {
    vi.spyOn(document, 'cookie', 'get').mockReturnValue('unrelated=1');
    let writes = 0;
    vi.stubGlobal('fetch', vi.fn(async (path: string, init?: RequestInit) => {
        if (path.endsWith('/login')) return Response.json({username:'operator', role:'editor', csrf:'legacy-csrf'});
        if (path.endsWith('/public-config')) return Response.json({});
        expect(new Headers(init?.headers).get('X-CSRF-Token')).toBe('legacy-csrf');
        writes++;
        return Response.json({error:'ISH_MCP_UNAVAILABLE'}, {status:503});
    }));
    await expect(createHarnessClient().request('system-mcps/archive', {key:'owned', revision:'4', archived:true})).rejects.toMatchObject({status:503});
    expect(writes).toBe(1);
});
