// 用 Electron(Chromium) 离屏渲染 macOS 风格图标 SVG → 1024 透明 PNG。
// 无需 ImageMagick/librsvg；Electron 已是本应用 devDependency。
// 源：icons/icon.svg（圆角矩形主体 + 居中放大的产品 logo）。
// 输出：icons/icon-1024.png（保留四周透明 margin）。随后 scripts/build-icons.sh 切 iconset + 生成 .icns。
import { app, BrowserWindow } from 'electron';
import { readFileSync, writeFileSync } from 'node:fs';
import { resolve, dirname } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const svg = readFileSync(resolve(root, 'icons/icon.svg'), 'utf8');
const out = resolve(root, 'icons/icon-1024.png');
const SIZE = 1024;
const html = `<!doctype html><html><head><meta charset="utf-8"><style>html,body{margin:0;padding:0;background:transparent}svg{display:block;width:${SIZE}px;height:${SIZE}px}</style></head><body>${svg}</body></html>`;

app.disableHardwareAcceleration();
app.whenReady().then(async () => {
	const win = new BrowserWindow({ width: SIZE, height: SIZE, show: false, frame: false, transparent: true, backgroundColor: '#00000000', useContentSize: true, webPreferences: { offscreen: false } });
	await win.loadURL('data:text/html;base64,' + Buffer.from(html, 'utf8').toString('base64'));
	await new Promise((r) => setTimeout(r, 400));
	// Retina 下 capturePage 会按设备像素返回（如 2048）；强制归一到 1024×1024 方图，保留 alpha。
	const shot = await win.webContents.capturePage();
	const img = shot.resize({ width: SIZE, height: SIZE, quality: 'best' });
	const png = img.toPNG();
	writeFileSync(out, png);
	const s = img.getSize();
	console.log(`wrote ${out} (${png.length} bytes, ${s.width}x${s.height})`);
	app.quit();
});
