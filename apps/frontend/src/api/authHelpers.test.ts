import assert from 'node:assert/strict';
import { test } from 'node:test';
import {
    DEFAULT_GITHUB_LOGIN_PATH,
    isSafeRelativeAuthPath,
    mapLocalLoginError,
    parseAuthProviders,
    resolveGitHubLoginUrl,
    resolveOAuthCallbackError,
} from './authHelpers';

const origin = 'https://shiphelm.example';

test('parseAuthProviders handles valid, partial, and malformed payloads safely', () => {
    assert.deepEqual(
        parseAuthProviders({
            github: { enabled: true, login_url: '/api/auth/github/login' },
            local: { enabled: true },
            sso: { enabled: false },
        }),
        {
            github: { enabled: true, loginUrl: '/api/auth/github/login' },
            local: { enabled: true },
            sso: { enabled: false },
        },
    );

    assert.deepEqual(parseAuthProviders(null), {
        github: { enabled: false, loginUrl: null },
        local: { enabled: false },
        sso: { enabled: false },
    });

    assert.deepEqual(parseAuthProviders({ github: { enabled: false, login_url: '/api/auth/github/login' } }), {
        github: { enabled: false, loginUrl: null },
        local: { enabled: false },
        sso: { enabled: false },
    });
});

test('isSafeRelativeAuthPath rejects external, protocol-relative, and encoded unsafe paths', () => {
    assert.equal(isSafeRelativeAuthPath('/api/auth/github/login', origin), true);
    assert.equal(isSafeRelativeAuthPath('/project-space?tab=1', origin), true);
    for (const unsafe of [
        '',
        'https://evil.example/oauth',
        '//evil.example/oauth',
        '/\\evil.example',
        '/%5cevil.example',
        '/%2fevil.example',
        '/login%0a',
        '/%ZZ',
    ]) {
        assert.equal(isSafeRelativeAuthPath(unsafe, origin), false, `expected unsafe: ${unsafe}`);
    }
});

test('resolveGitHubLoginUrl uses safe provider login_url, preserves redirect, and falls back on unsafe URLs', () => {
    const enabledProviders = parseAuthProviders({
        github: { enabled: true, login_url: '/api/auth/github/login' },
        local: { enabled: false },
        sso: { enabled: false },
    });
    assert.equal(
        resolveGitHubLoginUrl(enabledProviders, '/', origin),
        '/api/auth/github/login',
    );
    assert.equal(
        resolveGitHubLoginUrl(enabledProviders, '/project-space/tasks?tab=all', origin),
        '/api/auth/github/login?redirect=%2Fproject-space%2Ftasks%3Ftab%3Dall',
    );
    assert.equal(
        resolveGitHubLoginUrl(enabledProviders, 'https://evil.example', origin),
        '/api/auth/github/login',
    );

    const maliciousProvider = parseAuthProviders({
        github: { enabled: true, login_url: 'https://evil.example/phish' },
        local: { enabled: false },
        sso: { enabled: false },
    });
    assert.equal(
        resolveGitHubLoginUrl(maliciousProvider, '/workbench', origin),
        `${DEFAULT_GITHUB_LOGIN_PATH}?redirect=%2Fworkbench`,
    );

    const disabledProviders = parseAuthProviders({
        github: { enabled: false },
        local: { enabled: true },
        sso: { enabled: false },
    });
    assert.equal(resolveGitHubLoginUrl(disabledProviders, '/', origin), null);
});

test('mapLocalLoginError maps status codes to clear user-facing messages', () => {
    assert.equal(mapLocalLoginError(400), '请输入用户名和密码');
    assert.equal(mapLocalLoginError(401, 'invalid username or password'), '用户名或密码错误');
    assert.equal(mapLocalLoginError(403, 'local login is disabled'), '当前环境未开启本地账号登录');
    assert.equal(mapLocalLoginError(403, 'account unavailable'), '当前账号不可用，请联系管理员');
    assert.equal(mapLocalLoginError(429, 'too many failed login attempts'), '登录失败次数过多，请稍后再试');
    assert.equal(mapLocalLoginError(500, 'db stack trace'), '登录服务暂时不可用，请稍后重试');
    assert.equal(mapLocalLoginError(0), '网络异常，无法完成登录，请稍后重试');
});

test('resolveOAuthCallbackError maps error query params without reflecting raw input', () => {
    assert.equal(resolveOAuthCallbackError(null), null);
    assert.equal(resolveOAuthCallbackError(''), null);
    assert.equal(resolveOAuthCallbackError('access_denied'), '已取消 GitHub 授权登录，请重试');
    assert.equal(resolveOAuthCallbackError('invalid_state'), 'GitHub 登录状态已失效，请重新发起登录');
    assert.equal(resolveOAuthCallbackError('<script>alert(1)</script>'), 'GitHub 登录失败，请重试');
});
