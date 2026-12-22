import assert from 'node:assert/strict';
import { readFileSync, existsSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import test from 'node:test';

const root = fileURLToPath(new URL('../../../', import.meta.url));

test('Docker copies every local Go replacement before downloading modules', () => {
    const dockerfile = readFileSync(path.join(root, 'apps/backend/Dockerfile'), 'utf8');
    const goMod = readFileSync(path.join(root, 'apps/backend/go.mod'), 'utf8');
    const download = dockerfile.indexOf('RUN GOTOOLCHAIN=auto go mod download');
    assert.ok(download >= 0, 'module download step exists');
    const setup = dockerfile.slice(0, download);
    const workdir = [...setup.matchAll(/^WORKDIR\s+(\S+)/gm)].at(-1)?.[1];
    assert.ok(workdir, 'build working directory exists');
    const copies = [...setup.matchAll(/^COPY\s+(\S+)\s+(\S+)\s*$/gm)];
    const replacements = [...goMod.matchAll(/=>\s+(\.\.\/\S+)/g)];
    assert.ok(replacements.length > 0, 'local module replacements exist');
    for (const [, replacement] of replacements) {
        const expectedSource = path.resolve(root, 'apps/backend', replacement);
        const expectedDestination = path.posix.resolve(workdir, replacement);
        assert.ok(existsSync(path.join(expectedSource, 'go.mod')), `${replacement} exists in repository`);
        assert.ok(copies.some(([, source, destination]) =>
            path.resolve(root, source) === expectedSource &&
            path.posix.resolve(workdir, destination) === expectedDestination
        ), `missing COPY for ${replacement} to ${expectedDestination} before go mod download`);
    }
});
