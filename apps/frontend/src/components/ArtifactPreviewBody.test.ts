import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const source = readFileSync(new URL('./ArtifactPreviewBody.tsx', import.meta.url), 'utf8');

test('uses react-photo-view for standalone image artifacts', () => {
    assert.match(source, /import \{ PhotoProvider, PhotoView \} from 'react-photo-view';/);
    assert.match(source, /import 'react-photo-view\/dist\/react-photo-view\.css';/);
    assert.match(source, /previewKind === 'image'[\s\S]*?<PhotoProvider maskOpacity=\{0\.78\} bannerVisible=\{false\}>[\s\S]*?<PhotoView src=\{imageSrc\}>/);
    assert.match(source, /className="h-auto w-auto max-w-\[min\(300px,100%\)\] cursor-zoom-in"/);
});

test('uses react-photo-view for markdown images', () => {
    assert.match(source, /img: \(\{ src, alt \}\) => \{/);
    assert.match(source, /if \(!src\) return null;/);
    assert.match(source, /<PhotoView src=\{src\}>[\s\S]*?className="mb-3 h-auto w-auto max-w-\[min\(300px,100%\)\] cursor-zoom-in rounded last:mb-0"/);
    assert.match(source, /previewKind === 'markdown'[\s\S]*?<PhotoProvider maskOpacity=\{0\.78\} bannerVisible=\{false\}>/);
});
