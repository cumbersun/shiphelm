import assert from 'node:assert/strict';
import test from 'node:test';
import { resolveDevEnvironment } from './dev-env.mjs';

test('dev:test resolves the remote test web and api urls', () => {
	const env = resolveDevEnvironment({ argv: ['--', 'env=test'], baseEnv: {} });

	assert.equal(env.AICP_BUILD_ENV, 'test');
	assert.equal(env.AICP_DEV_URL, 'https://gate-codriver-test.gatexsecurity.com');
	assert.equal(env.AICP_API_BASE, 'https://gate-codriver-test.gatexsecurity.com');
});

test('default dev keeps local frontend and backend urls', () => {
	const env = resolveDevEnvironment({ argv: [], baseEnv: {} });

	assert.equal(env.AICP_BUILD_ENV, 'local');
	assert.equal(env.AICP_DEV_URL, 'http://127.0.0.1:5173');
	assert.equal(env.AICP_API_BASE, 'http://127.0.0.1:3460');
});
