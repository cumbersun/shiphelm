import { test } from 'node:test';
import assert from 'node:assert/strict';
import { mkdtempSync, mkdirSync, copyFileSync, writeFileSync, readFileSync, existsSync, rmSync } from 'node:fs';
import { join } from 'node:path';
import { spawnSync } from 'node:child_process';

function run(options = {}) {
    const dir = mkdtempSync('/tmp/gateway-harness-');
    const unpack = mkdtempSync('/tmp/shiphelm-gateway-install.');
    const pkg = options.ordinary ? join(dir, 'manual') : join(unpack, 'gateway');
    const home = join(dir, 'home'), bin = join(dir, 'bin');
    for (const path of [pkg, bin, join(home, '.shiphelm-gateway'), join(home, '.local/bin'), join(home, 'Library/LaunchAgents')]) mkdirSync(path, { recursive: true });
    const log = join(dir, 'calls');
    writeFileSync(join(unpack, 'gateway.zip'), 'fixture');
    const config = join(home, '.shiphelm-gateway/config.json');
    writeFileSync(config, '{"WorkingDir":"/keep","binding":"keep"}');
    writeFileSync(join(home, 'Library/LaunchAgents/com.shiphelm.gateway.plist'), 'old');
    copyFileSync(new URL('./install.sh', import.meta.url), join(pkg, 'install.sh'));
    const mock = (name, body) => writeFileSync(join(bin, name), '#!/bin/bash\n' + body + '\n', { mode: 0o755 });
    mock('uname', 'echo Darwin');
    mock('launchctl', 'echo "launchctl $*" >> "$CALLS"; if [[ "$1" = print ]]; then [[ "$LAUNCH_ACTIVE" = yes && ! -f "$STOPPED.launch" ]]; elif [[ "$1" = bootout ]]; then touch "$STOPPED.launch"; fi');
    mock('ps', 'case "$*" in *uid*) id -u;; *comm*) echo "${PROCESS_NAME:-/tmp/shiphelm-gateway-local}";; esac');
    mock('lsof', 'if [[ "$*" == *"-p "* ]]; then exit 0; fi; if [[ "$OLD" = yes && ! -f "$STOPPED" ]]; then echo 999999; else exit 1; fi');
    mock('sleep', 'exit 0');
    mock('curl', 'if [[ "$*" == *--unix-socket* ]]; then [[ "$LIVE_SOCKET" = yes ]]; exit; fi; echo health >> "$CALLS"; [[ "$HEALTH" = yes ]]');
    mock('nohup', 'echo $$ > "$(dirname "$CALLS")/child"; echo "start $*" >> "$CALLS"; exec /bin/sleep 60');
    writeFileSync(join(dir, 'env'), 'kill() { if [[ "${*: -1}" = 999999 ]]; then if [[ "$1" = -TERM ]]; then echo stop >> "$CALLS"; [[ "$STUCK" = yes ]] || touch "$STOPPED"; return 0; fi; [[ ! -f "$STOPPED" ]]; else builtin kill "$@"; fi; }\n');
    writeFileSync(join(pkg, 'shiphelm-gateway'), '#!/bin/bash\nif [[ "$2" = autostart ]]; then echo autostart >> "$CALLS"; exit 0; fi\nif [[ "$1" = stop ]]; then [[ "$GUARD_BUSY" != yes ]]; exit; fi\nif [[ "$1" = version ]]; then exit 0; fi\nif [[ "$1" = start ]]; then echo "start $*" >> "$CALLS"; [[ "$HEALTH" = yes ]]; exit; fi\nif [[ "$*" = *--check* ]]; then [[ "$CHECK_FAIL" != yes ]] || exit 1; echo "18082 18082"; exit 0; fi\necho "install $* token=${SHIPHELM_BIND_TOKEN:-}" >> "$CALLS"\n[[ "$MUTATE_CONFIG" != yes ]] || echo overwritten > "$HOME/.shiphelm-gateway/config.json"\n[[ "$INSTALL_FAIL" != yes ]] || exit 1\ncp "$0" "$HOME/.local/bin/shiphelm-gateway"\n', { mode: 0o755 });
    if (options.socket || options.liveSocket) spawnSync('python3', ['-c', 'import socket,sys; s=socket.socket(socket.AF_UNIX); s.bind(sys.argv[1])', join(home, '.shiphelm-gateway/control.sock')]);
    if (options.legacy) writeFileSync(join(home, '.local/bin/shiphelm-gateway'), '#!/bin/bash\necho legacy-called >> "$CALLS"\nexit 1\n', {mode: 0o755});
    const env = { ...process.env, HOME: home, PATH: `${bin}:${process.env.PATH}`, BASH_ENV: join(dir, 'env'), CALLS: log, STOPPED: join(dir, 'stopped'), OLD: options.old ? 'yes' : 'no', STUCK: options.stuck ? 'yes' : 'no', HEALTH: options.health === false ? 'no' : 'yes', INSTALL_FAIL: options.installFail ? 'yes' : 'no', PROCESS_NAME: options.foreign ? '/usr/bin/other-app' : '/tmp/shiphelm-gateway-local', SHIPHELM_BIND_TOKEN: 'never-consume' };
    try {
        env.LIVE_SOCKET = options.liveSocket ? 'yes' : 'no';
        env.GUARD_BUSY = options.guardBusy ? 'yes' : 'no';
        env.MUTATE_CONFIG = options.mutateConfig ? 'yes' : 'no';
        env.LAUNCH_ACTIVE = options.launchActive ? 'yes' : 'no';
        env.CHECK_FAIL = options.checkFail ? 'yes' : 'no';
        const args = options.args ?? ['--allow-legacy-stop', '--backend-url', 'https://backend.test', '--allowed-origins', 'https://frontend.test', '--conversation-allowed-origins', 'https://frontend.test'];
        const result = spawnSync('/bin/bash', [join(pkg, 'install.sh'), ...args], { env, encoding: 'utf8', timeout: 15000 });
        const calls = existsSync(log) ? readFileSync(log, 'utf8') : '';
        return { ...result, calls, cleaned: !existsSync(unpack), manualExists: existsSync(pkg), config: readFileSync(config, 'utf8') };
    } finally {
        // Only terminate mocked children belonging to this unique fixture.
        // Mock nohup records its PID before exec so sleep can be reaped too.
        if (existsSync(join(dir, 'child'))) { try { process.kill(Number(readFileSync(join(dir, 'child'), 'utf8'))); } catch {} }
        rmSync(dir, { recursive: true, force: true }); rmSync(unpack, { recursive: true, force: true });
    }
}

test('install stops old instance, preserves existing autostart, starts and cleans only after health', () => {
    const r = run({ old: true, launchActive: true });
    assert.equal(r.status, 0, r.stderr);
    for (const message of ['ShipHelm Local Gateway 本机服务', '[进行中] (1/6)', '[进行中] (6/6)', '[完成] 安装 / 更新完成', '程序路径：', '配置文件：', '服务日志：', '下一步：']) {
        assert.ok(r.stdout.includes(message), `missing installer message: ${message}`);
    }
    assert.ok(!r.stdout.includes('✅') && !r.stdout.includes('========================================'));
    assert.match(r.calls, /launchctl disable/);
    assert.match(r.calls, /launchctl bootout/);
    assert.ok(r.calls.indexOf('stop\n') < r.calls.indexOf('install service'));
    assert.match(r.calls, /install service install .*--no-service/);
    assert.match(r.calls, /--conversation-allowed-origins=https:\/\/frontend.test/);
    assert.ok(r.calls.indexOf('install service') < r.calls.indexOf('start '));
    assert.match(r.calls, /health/); assert.equal(r.cleaned, true);
    assert.equal(r.config, '{"WorkingDir":"/keep","binding":"keep"}');
    assert.ok(!r.calls.includes('never-consume'));
});
for (const options of [{ checkFail: true }, { foreign: true, old: true }, { stuck: true, old: true }, { installFail: true }, { health: false }]) {
    test(`failure preserves extraction and config ${JSON.stringify(options)}`, () => {
        const r = run(options); assert.notEqual(r.status, 0); assert.equal(r.cleaned, false);
        assert.equal(r.config, '{"WorkingDir":"/keep","binding":"keep"}');
        if (options.foreign) assert.ok(!r.calls.includes('stop\n'));
        if (options.checkFail) assert.equal(r.calls, '');
        if (options.foreign || options.stuck) assert.ok(!r.calls.includes('install service'));
        if (options.installFail) assert.ok(!r.calls.includes('start '));
    });
}
test('manual extraction is never removed', () => { const r = run({ ordinary: true }); assert.equal(r.status, 0, r.stderr); assert.equal(r.manualExists, true); });
test('equals options and legacy no-service remain accepted', () => {
    const r = run({ args: ['--backend-url=https://backend.test', '--port=18083', '--allowed-origins=https://frontend.test', '--conversation-allowed-origins=https://frontend.test', '--no-service'] });
    assert.equal(r.status, 0, r.stderr); assert.match(r.calls, /--port=18083/);
});
test('binding token is rejected before stopping anything', () => { const r = run({ args: ['--bind-token=secret'] }); assert.notEqual(r.status, 0); assert.equal(r.calls, ''); });

test('legacy binary and stale socket do not invoke unsupported stop', () => {
 const r = run({legacy: true, socket: true});
 assert.equal(r.status, 0, r.stderr); assert.ok(!r.calls.includes('legacy-called'));
});

test('unmanaged legacy process needs explicit idle confirmation before stopping', () => {
 const r=run({old:true, args: []}); assert.notEqual(r.status,0); assert.ok(!r.calls.includes('stop\n')); assert.match(r.stderr,/--allow-legacy-stop/);
});


test('live busy Gateway refuses upgrade before touching autostart or binaries', () => {
 const r=run({liveSocket:true,guardBusy:true,launchActive:true});
 assert.notEqual(r.status,0);assert.ok(!r.calls.includes('launchctl'));assert.ok(!r.calls.includes('install service'));
});
test('failed configuration write restores old configuration and keeps extraction', () => {
 const r=run({legacy:true,old:true,installFail:true,mutateConfig:true});
 assert.notEqual(r.status,0);assert.equal(r.config,'{"WorkingDir":"/keep","binding":"keep"}');assert.equal(r.cleaned,false);
});
test('fresh install does not silently enable login startup', () => {
 const r=run();assert.equal(r.status,0,r.stderr);assert.ok(!r.calls.includes('autostart'));
});
test('foreign listener is rejected before changing existing startup registration', () => {
 const r=run({old:true,foreign:true,launchActive:true});assert.notEqual(r.status,0);assert.ok(!r.calls.includes('launchctl'),r.calls);
});
test('failed legacy migration restores prior login registration without spawning a duplicate server', () => {
 const r=run({old:true,legacy:true,launchActive:true,installFail:true,mutateConfig:true});
 assert.notEqual(r.status,0);assert.match(r.calls,/launchctl enable/);assert.match(r.calls,/launchctl bootstrap/);assert.ok(!r.calls.includes('legacy-called'));assert.equal(r.config,'{"WorkingDir":"/keep","binding":"keep"}');
});

test('installer failures have one readable error block and no success footer', () => {
    const r = run({ checkFail: true });
    assert.notEqual(r.status, 0);
    assert.equal((r.stderr.match(/\[失败\]/g) || []).length, 1);
    assert.match(r.stderr, /原因：/);
    assert.match(r.stderr, /排查目录：/);
    assert.ok(!r.stdout.includes('[完成] 安装 / 更新完成'));
});
