import assert from 'node:assert/strict';
import test from 'node:test';
import {
	isBlankMainWindowUrl,
	MainWindowRecoveryBudget,
	shouldRecreateMainWindow,
} from './main-window-recovery.ts';

test('blank main-window URLs are invalid after loading settles', () => {
	assert.equal(isBlankMainWindowUrl(''), true);
	assert.equal(isBlankMainWindowUrl(' about:blank '), true);
	assert.equal(isBlankMainWindowUrl('https://gate-codriver-test.gatexsecurity.com/'), false);
	assert.equal(isBlankMainWindowUrl('https://sso.gatexsecurity.com/user/login/'), false);
});

test('main-window health tolerates the initial load but rejects settled blank and crashed renderers', () => {
	assert.equal(shouldRecreateMainWindow({ destroyed: false, crashed: false, loadingMainFrame: true, url: '' }), false);
	assert.equal(shouldRecreateMainWindow({ destroyed: false, crashed: false, loadingMainFrame: false, url: 'about:blank' }), true);
	assert.equal(shouldRecreateMainWindow({ destroyed: false, crashed: true, loadingMainFrame: false, url: 'https://example.com' }), true);
	assert.equal(shouldRecreateMainWindow({ destroyed: false, crashed: false, loadingMainFrame: false, url: 'https://example.com' }), false);
});

test('main-window recovery budget prevents restart storms and expires old attempts', () => {
	const budget = new MainWindowRecoveryBudget(2, 1_000);
	assert.equal(budget.tryAcquire(1_000), true);
	assert.equal(budget.tryAcquire(1_500), true);
	assert.equal(budget.tryAcquire(1_999), false);
	assert.equal(budget.tryAcquire(2_001), true);
	assert.equal(budget.count(2_001), 2);
	budget.reset();
	assert.equal(budget.count(2_001), 0);
});
