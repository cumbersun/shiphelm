import { readdirSync, readFileSync, statSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

export const frontendRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');

/** Route node:test suites to Node, including suites reached by Vitest globs. */
export function nodeTestFiles(entries = ['src']) {
    const files = new Set();
    function visit(entry) {
        const absolute = path.resolve(frontendRoot, entry);
        if (statSync(absolute).isDirectory()) {
            for (const child of readdirSync(absolute)) visit(path.join(entry, child));
        } else if (/\.(test|spec)\.[cm]?[jt]sx?$/.test(entry)
            && /(?:from\s*|import\s*|require\s*\()\s*['"]node:test['"]/.test(readFileSync(absolute, 'utf8'))) {
            files.add(path.relative(frontendRoot, absolute).split(path.sep).join('/'));
        }
    }
    entries.forEach(visit);
    return [...files].sort();
}
