import assert from 'node:assert/strict';
import test from 'node:test';
import { gatewayInstallPrompt } from './gatewayInstallPrompt';

test('installation prompt preserves the environment command verbatim without binding data', () => {
    const command = 'curl "https://example.com/install?a=1&b=2" | bash\nprintf \'$HOME `whoami`\'';
    const prompt = gatewayInstallPrompt({ install_command: command, latest_version: 'v1.2.3', environment: { id: 'test', name: '测试环境', backend_url: 'https://test.example.com', origins: [] } });
    assert.ok(prompt.includes(`<platform-install-command>\n${command}\n</platform-install-command>`));
    assert.ok(!prompt.includes('目标环境'));
    assert.ok(!prompt.includes('测试环境'));
    assert.ok(!prompt.includes('https://test.example.com'));
    assert.ok(!prompt.includes('v1.2.3'));
    assert.ok(!prompt.includes('目标版本'));
    assert.ok(prompt.includes('不要强制停止'));
});

test('update and explicitly confirmed legacy stop retain their respective meaning', () => {
    const prompt = gatewayInstallPrompt({ install_command: 'install-current-environment', latest_version: 'v4.5.6' }, true, true);
    assert.ok(!prompt.includes('v4.5.6'));
    assert.ok(prompt.startsWith('请帮我在当前电脑更新'));
    assert.ok(prompt.includes('export CODRIVER_ALLOW_LEGACY_STOP=true; install-current-environment'));
    assert.ok(!gatewayInstallPrompt({ install_command: 'install' }).includes('CODRIVER_ALLOW_LEGACY_STOP'));
});

test('missing command never produces an executable-looking installation prompt', () => {
    assert.equal(gatewayInstallPrompt({}), '');
    assert.equal(gatewayInstallPrompt({ install_command: '  ' }), '');
});
