import assert from 'node:assert/strict';
import test from 'node:test';
import {
	applyRequestHeaderProfile,
	isRequestHeaderProfile,
	shouldInjectRequestHeaders,
} from './request-header-profiles.ts';

test('lane request header profiles inject swim only for allowed origins', () => {
	const next = applyRequestHeaderProfile('lane1', {
		Accept: 'application/json',
		swim: 'old',
	});

	assert.equal(next.Accept, 'application/json');
	assert.equal(next.swim, 'lane1');
	assert.equal(shouldInjectRequestHeaders('https://gate-codriver-test.gatexsecurity.com/api/user/me', new Set(['https://gate-codriver-test.gatexsecurity.com'])), true);
	assert.equal(shouldInjectRequestHeaders('https://sso.gatexsecurity.com/login', new Set(['https://gate-codriver-test.gatexsecurity.com'])), false);
});

test('default profile removes managed swim header and unknown profile is rejected', () => {
	const next = applyRequestHeaderProfile('default', {
		swim: 'lane1',
		'X-Other': 'kept',
	});

	assert.deepEqual(next, { 'X-Other': 'kept' });
	assert.equal(isRequestHeaderProfile('lane2'), true);
	assert.equal(isRequestHeaderProfile('production'), false);
});
test('supports lane3 and lane4 request header profiles', () => {
	assert.equal(applyRequestHeaderProfile('lane3', {}).swim, 'lane3');
	assert.equal(applyRequestHeaderProfile('lane4', {}).swim, 'lane4');
	assert.equal(isRequestHeaderProfile('lane3'), true);
	assert.equal(isRequestHeaderProfile('lane4'), true);
});
