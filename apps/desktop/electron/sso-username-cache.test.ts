import assert from 'node:assert/strict';
import test from 'node:test';
import {
	buildRememberedSsoUsernameCookie,
	isCompanySsoLoginPage,
	readRememberedSsoUsernameCookie,
	SSO_REMEMBERED_USERNAME_COOKIE,
	SSO_REMEMBERED_USERNAME_STORAGE_KEY,
	SSO_REMEMBERED_USERNAME_URL,
	syncRememberedSsoUsernameStorage,
} from './sso-username-cache.ts';

test('builds the 30-day username cookie expected by the SSO login page', () => {
	const cookie = buildRememberedSsoUsernameCookie('  user.name-test  ', 1_000);

	assert.deepEqual(cookie, {
		url: SSO_REMEMBERED_USERNAME_URL,
		name: SSO_REMEMBERED_USERNAME_COOKIE,
		value: 'user.name-test',
		path: '/',
		secure: true,
		httpOnly: false,
		sameSite: 'lax',
		expirationDate: 2_593_000,
	});
});

test('encodes non-ASCII usernames and rejects invalid values', () => {
	assert.equal(buildRememberedSsoUsernameCookie('\u674e\u96f7', 1)?.value, '%E6%9D%8E%E9%9B%B7');
	assert.equal(buildRememberedSsoUsernameCookie('local-demo'), null);
	assert.equal(buildRememberedSsoUsernameCookie('   '), null);
	assert.equal(buildRememberedSsoUsernameCookie('bad\nname'), null);
	assert.equal(buildRememberedSsoUsernameCookie('x'.repeat(257)), null);
});

test('recognizes only the company SSO account login page', () => {
	assert.equal(isCompanySsoLoginPage('https://sso.gatexsecurity.com/user/login?redirect=x'), true);
	assert.equal(isCompanySsoLoginPage('https://sso.gatexsecurity.com/user/login/?redirect=x'), true);
	assert.equal(isCompanySsoLoginPage('https://sso.gatexsecurity.com/landing/'), false);
	assert.equal(isCompanySsoLoginPage('https://sso.gatexsecurity.com/user/login/extra'), false);
	assert.equal(isCompanySsoLoginPage('https://example.com/user/login'), false);
});

test('reads the remembered username from the SSO cookie', () => {
	assert.equal(
		readRememberedSsoUsernameCookie('other=1; sso_remembered_username=%E6%9D%8E%E9%9B%B7'),
		'\u674e\u96f7',
	);
	assert.equal(readRememberedSsoUsernameCookie('sso_remembered_username=%E0%A4%A'), null);
});

test('overwrites stale SSO localStorage with the desktop remembered username', () => {
	const values = new Map([[SSO_REMEMBERED_USERNAME_STORAGE_KEY, 'local-demo']]);
	const storage = {
		getItem: (key: string) => values.get(key) ?? null,
		setItem: (key: string, value: string) => values.set(key, value),
		removeItem: (key: string) => values.delete(key),
	};

	assert.equal(syncRememberedSsoUsernameStorage(storage, 'real.user', ''), 'real.user');
	assert.equal(values.get(SSO_REMEMBERED_USERNAME_STORAGE_KEY), 'real.user');
	assert.equal(syncRememberedSsoUsernameStorage(storage, null, ''), null);
	assert.equal(values.has(SSO_REMEMBERED_USERNAME_STORAGE_KEY), false);
});

test('uses the cookie as a migration fallback when desktop settings are empty', () => {
	const values = new Map<string, string>();
	const storage = {
		getItem: (key: string) => values.get(key) ?? null,
		setItem: (key: string, value: string) => values.set(key, value),
		removeItem: (key: string) => values.delete(key),
	};

	assert.equal(
		syncRememberedSsoUsernameStorage(storage, null, 'sso_remembered_username=previous.user'),
		'previous.user',
	);
	assert.equal(
		syncRememberedSsoUsernameStorage(storage, null, 'sso_remembered_username=local-demo'),
		null,
	);
	assert.equal(values.has(SSO_REMEMBERED_USERNAME_STORAGE_KEY), false);
});
