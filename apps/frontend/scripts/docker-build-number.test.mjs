import assert from 'node:assert/strict';
import { existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, symlinkSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { spawnSync } from 'node:child_process';
import test from 'node:test';

const dockerfile = readFileSync(new URL('../Dockerfile', import.meta.url), 'utf8');
const assignment = dockerfile.match(/^\s*&& (BUILD_NUMBER=.*) \\$/m)?.[1];
assert.ok(assignment, 'Dockerfile must contain its BUILD_NUMBER assignment');

// Execute the production shell assignment; replace only the external Git dependency.
function evaluateBuildNumber(t, { git = 'missing', buildNumber } = {}) {
    const directory = mkdtempSync(join(tmpdir(), 'codrive-docker-build-number-'));
    t.after(() => rmSync(directory, { recursive: true, force: true }));
    const bin = join(directory, 'bin');
    const gitCalls = join(directory, 'git-calls');
    mkdirSync(bin);
    symlinkSync(process.execPath, join(bin, 'node'));
    if (git !== 'missing') {
        const outcome = git === 'available'
            ? "printf '%s\\n' a1b2c3d4\n"
            : "printf '%s\\n' 'fatal: not a git repository' >&2\nexit 128\n";
        writeFileSync(join(bin, 'git'), '#!/bin/sh\nprintf \'%s\\n\' "$*" > "$GIT_CALLS"\n' + outcome, { mode: 0o755 });
    }
    const result = spawnSync('/bin/sh', ['-ec', `${assignment}\nprintf '%s' "$BUILD_NUMBER"`], {
        cwd: directory,
        encoding: 'utf8',
        timeout: 5000,
        env: { PATH: bin, GIT_CALLS: gitCalls, ...(buildNumber === undefined ? {} : { buildNumber }) },
    });
    assert.ifError(result.error);
    return { result, gitCalls };
}

test('Docker build uses the explicit pipeline buildNumber without consulting Git', (t) => {
    const { result, gitCalls } = evaluateBuildNumber(t, { git: 'no-metadata', buildNumber: '82017' });
    assert.equal(result.status, 0, result.stderr);
    assert.equal(result.stdout, '82017');
    assert.equal(existsSync(gitCalls), false);
});

test('Docker build preserves the eight-character Git revision when available', (t) => {
    const { result, gitCalls } = evaluateBuildNumber(t, { git: 'available' });
    assert.equal(result.status, 0, result.stderr);
    assert.equal(result.stdout, 'a1b2c3d4');
    assert.equal(readFileSync(gitCalls, 'utf8').trim(), '-C /src rev-parse --short=8 HEAD');
});

test('Docker build succeeds with a safe nonempty version when .git is excluded', (t) => {
    const { result } = evaluateBuildNumber(t, { git: 'no-metadata', buildNumber: '' });
    assert.equal(result.status, 0, result.stderr);
    assert.match(result.stdout, /^[a-f0-9]{16}$/);
    assert.equal(result.stderr, '');
});

test('Docker build also succeeds when Git itself is unavailable', (t) => {
    const { result } = evaluateBuildNumber(t);
    assert.equal(result.status, 0, result.stderr);
    assert.match(result.stdout, /^[a-f0-9]{16}$/);
    assert.equal(result.stderr, '');
});
