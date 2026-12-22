import { access, cp, copyFile, mkdir, readFile, rm } from 'node:fs/promises';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const scriptDirectory = path.dirname(fileURLToPath(import.meta.url));
const frontendRoot = path.resolve(scriptDirectory, '..');
const repositoryRoot = path.resolve(frontendRoot, '../..');
const sourceRoot = path.join(repositoryRoot, 'docs/product-knowledge');
const sourceHtml = path.join(sourceRoot, 'product-knowledge-demo.html');
const sourceAssets = path.join(sourceRoot, 'assets');
const publicRoot = path.join(frontendRoot, 'public');
const outputRoot = path.join(publicRoot, 'inner/docs/product-knowledge');
const outputHtml = path.join(outputRoot, 'index.html');
const outputAssets = path.join(outputRoot, 'assets');

if (!outputRoot.startsWith(`${publicRoot}${path.sep}`)) {
    throw new Error(`Refusing to write outside the frontend public directory: ${outputRoot}`);
}

await Promise.all([access(sourceHtml), access(sourceAssets)]);

const html = await readFile(sourceHtml, 'utf8');
const assetReferences = [
    ...new Set(html.match(/assets\/[\w./-]+\.(?:avif|gif|jpe?g|png|svg|webp)/gi) ?? []),
];

await Promise.all(
    assetReferences.map(async (reference) => {
        const sourceFile = path.resolve(sourceRoot, reference);
        if (!sourceFile.startsWith(`${sourceAssets}${path.sep}`)) {
            throw new Error(`Invalid asset reference in product knowledge HTML: ${reference}`);
        }
        await access(sourceFile);
    }),
);

await rm(outputRoot, { recursive: true, force: true });
await mkdir(outputRoot, { recursive: true });
await Promise.all([
    copyFile(sourceHtml, outputHtml),
    cp(sourceAssets, outputAssets, { recursive: true }),
]);

await Promise.all([
    access(outputHtml),
    ...assetReferences.map((reference) => access(path.join(outputRoot, reference))),
]);

console.log(
    `Product knowledge synced to /inner/docs/product-knowledge/ (${assetReferences.length} referenced assets verified).`,
);
