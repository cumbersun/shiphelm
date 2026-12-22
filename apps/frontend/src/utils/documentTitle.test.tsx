// @vitest-environment-options {"url":"https://codrive.example/"}
import { afterEach, expect, it, vi } from 'vitest';
import { renderHook } from '@testing-library/react';
import { createDocumentTitleScript, formatDocumentTitle, setDocumentTitle } from './documentTitle';
import { getPageTitle, useDocumentTitle } from '../views/navigation';
import { useQueryViewTitle } from '../views/project-space/useQueryViewTitle';

afterEach(() => {
    vi.unstubAllGlobals();
    window.history.replaceState(null, '', '/');
});

it.each([
    ['development', '【本地】'],
    ['local', '【本地】'],
    ['test', '【测试】'],
    ['pre', '【预发】'],
    ['prod', ''],
    ['production', ''],
    ['', ''],
    ['unknown', ''],
])('keeps initial, route, detail and view titles consistent for %s', (environment, prefix) => {
    vi.stubGlobal('__APP_BUILD_ENV__', environment);
    document.title = 'Gate Codrive';
    window.eval(createDocumentTitleScript(environment));
    expect(document.title).toBe(`${prefix}Gate Codrive`);

    setDocumentTitle(getPageTitle('/'));
    expect(document.title).toBe(`${prefix}工作台`);
    window.history.replaceState(null, '', '/project-space/requirements');
    setDocumentTitle(getPageTitle(window.location.pathname));
    expect(document.title).toBe(`${prefix}需求管理`);

    const detail = renderHook(({ title }) => useDocumentTitle(title), { initialProps: { title: '优化登录流程' } });
    expect(document.title).toBe(`${prefix}优化登录流程`);
    detail.rerender({ title: '新的需求名称' });
    expect(document.title).toBe(`${prefix}新的需求名称`);
    detail.unmount();
    expect(document.title).toBe(`${prefix}需求管理`);

    const view = renderHook(({ name }) => useQueryViewTitle(name), { initialProps: { name: '我的视图' } });
    expect(document.title).toBe(`${prefix}我的视图`);
    view.rerender({ name: '重命名视图' });
    expect(document.title).toBe(`${prefix}重命名视图`);
    view.unmount();
    expect(document.title).toBe(`${prefix}视图管理`);
});

it.each(['localhost', 'app.localhost', '127.0.0.1', '127.0.0.2', '[::1]', '::1'])(
    'labels a production build previewed on %s as local', (hostname) => {
        expect(formatDocumentTitle('工作台', 'production', hostname)).toBe('【本地】工作台');
    },
);

it('does not infer local from a partial hostname match', () => {
    expect(formatDocumentTitle('工作台', 'production', 'localhost.example.com')).toBe('工作台');
});
