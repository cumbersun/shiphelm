import { beforeEach, expect, it, vi } from 'vitest';
beforeEach(() => {
    vi.spyOn(console, 'debug').mockImplementation(() => {});
    vi.resetModules(); delete window.collectEvent; delete window.LogAnalyticsObject;
    document.querySelectorAll('script[src*="collect-rangers"]').forEach(script => script.remove());
    vi.stubEnv('VITE_ANALYTICS_ENABLED', 'true');
});
it('重复初始化仅加载一个本地脚本，加载前事件排队且失败后丢弃', async () => {
    const { initializeAnalytics, analytics } = await import('./index');
    initializeAnalytics(); initializeAnalytics();
    analytics.track('codrive_page_view');
    const scripts = document.querySelectorAll<HTMLScriptElement>('script[src*="collect-rangers"]');
    expect(scripts).toHaveLength(1);
    expect(window.collectEvent?.q).toHaveLength(4);
    for (let i = 0; i < 200; i++) analytics.track('codrive_page_view');
    expect(window.collectEvent?.q).toHaveLength(100);
    scripts[0].dispatchEvent(new Event('error'));
    analytics.track('codrive_page_view');
    expect(window.collectEvent?.q).toHaveLength(0);
});
it('关闭采集不加载 SDK', async () => {
    vi.stubEnv('VITE_ANALYTICS_ENABLED', 'false');
    const { initializeAnalytics, analytics } = await import('./index');
    initializeAnalytics(); analytics.track('codrive_page_view');
    expect(document.querySelectorAll('script[src*="collect-rangers"]')).toHaveLength(0);
});

it('本地开发未配置开关时默认加载 SDK 并发送事件', async () => {
    vi.stubEnv('VITE_ANALYTICS_ENABLED', undefined);
    vi.stubEnv('PROD', false);
    vi.stubEnv('DEV', true);
    const { initializeAnalytics, analytics } = await import('./index');
    initializeAnalytics();
    const collector = vi.fn();
    window.collectEvent = collector;
    analytics.track('codrive_page_view');
    expect(document.querySelectorAll('script[src*="collect-rangers"]')).toHaveLength(1);
    expect(collector).toHaveBeenCalledWith('beconEvent', 'codrive_page_view', expect.objectContaining({ product: 'codrive' }));
});
