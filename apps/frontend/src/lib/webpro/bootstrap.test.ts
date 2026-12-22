import { JSDOM } from 'jsdom';
import { afterEach, expect, it, vi } from 'vitest';
import { createWebProBootstrapScript, WEBPRO_SDK_URL } from './bootstrap';

declare global { interface Window { apmPlus?: { (...args: unknown[]): void; q: unknown[][] }; } }
function install(env = 'prod') {
    window.eval(createWebProBootstrapScript(env));
    return window.__codriveWebPro!;
}
afterEach(() => {
    vi.clearAllTimers(); vi.useRealTimers();
    delete window.__codriveWebPro; delete window.apmPlus;
    document.head.querySelectorAll('script').forEach(node => node.remove());
});
it.each(['development', 'test', 'pre', '', undefined])('本地、测试和预发环境不生成加载或上报代码：%s', env => {
    expect(createWebProBootstrapScript(env)).toBe('');
});
it.each(['prod', 'production'])('生产使用指定应用与 CDN，启动只执行一次：%s', env => {
    vi.useFakeTimers();
    const bridge = install(env);
    expect(document.head.querySelector('script')?.getAttribute('src')).toBe(WEBPRO_SDK_URL);
    bridge.syncUser('user-1'); bridge.syncUser('user-1'); install(env);
    expect(window.apmPlus!.q.map(command => command.slice(0, command[0] === 'start' ? 1 : 2))).toEqual([
        ['init', expect.objectContaining({ aid: 1003202, token: 'c0e605bb1480468aa53a042739409255', env: 'production', userId: 'user-1', plugins: { pageview: { routeMode: 'history' }, resource: false, blankScreen: true } })],
        ['start'],
    ]);
});
it('认证超时匿名启动，晚到身份和退出登录正确切换', () => {
    vi.useFakeTimers(); const bridge = install();
    vi.advanceTimersByTime(5000);
    expect(window.apmPlus!.q[0][1]).not.toHaveProperty('userId');
    bridge.syncUser('user-1'); bridge.syncUser(null); bridge.syncUser(null); bridge.syncUser('user-2');
    expect(window.apmPlus!.q.slice(2).map(command => command.slice(0, 2))).toEqual([
        ['config', { userId: 'user-1' }],
        ['config', { userId: expect.stringMatching(/^anonymous-/) }],
        ['config', { userId: 'user-2' }],
    ]);
});

it.each([
    ['prod', 'https://gate-codriver.gatexsecurity.com'],
])('SDK 跟随当前页面域名加载：%s', (env, origin) => {
    const dom = new JSDOM('<!doctype html><html><head></head><body></body></html>', {
        url: `${origin}/board/example`, runScripts: 'outside-only',
    });
    try {
        dom.window.eval(createWebProBootstrapScript(env));
        expect(dom.window.document.querySelector('script')?.src).toBe(
            `${origin}/cdn/fe/static/libs/webpro.js?aid=0&globalName=apmPlus`,
        );
    } finally { dom.window.close(); }
});
