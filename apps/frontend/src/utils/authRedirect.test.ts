import assert from 'node:assert/strict';
import test from 'node:test';
import {
    AUTH_REDIRECT_REFRESH_WINDOW_MS,
    isAuthRedirectResponse,
    isAuthRedirectStatus,
    shouldRefreshAfterAuthRedirect,
} from './authRedirect.js';

test('recognizes manual fetch redirect responses', () => {
    assert.equal(isAuthRedirectStatus(0), true);
    assert.equal(isAuthRedirectStatus(302), true);
    assert.equal(isAuthRedirectStatus(307), true);
    assert.equal(isAuthRedirectResponse({ type: 'opaqueredirect', status: 0 }), true);
    assert.equal(isAuthRedirectResponse({ redirected: true, status: 200 }), true);
});

test('does not treat normal HTTP responses as auth redirects', () => {
    assert.equal(isAuthRedirectStatus(200), false);
    assert.equal(isAuthRedirectStatus(401), false);
    assert.equal(isAuthRedirectResponse({ type: 'basic', redirected: false, status: 200 }), false);
});

test('allows only one automatic refresh inside the redirect recovery window', () => {
    const now = 100_000;
    assert.equal(shouldRefreshAfterAuthRedirect(undefined, now), true);
    assert.equal(shouldRefreshAfterAuthRedirect(now - 1_000, now), false);
    assert.equal(shouldRefreshAfterAuthRedirect(now - AUTH_REDIRECT_REFRESH_WINDOW_MS, now), true);
});
