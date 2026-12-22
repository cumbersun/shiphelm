// 用 Electron 的 printToPDF（矢量，不依赖窗口合成/截屏）渲染 logo 方形 SVG → PDF；再由 sips 栅格化。
const { app, BrowserWindow } = require('electron');
const { readFileSync, writeFileSync } = require('node:fs');
const { resolve } = require('node:path');
const root = resolve(__dirname, '..');
const svg = readFileSync(resolve(root, 'build/icon-src.svg'), 'utf8');
const htmlPath = resolve(root, 'build/_icon.html');
const out = resolve(root, 'build/icon.pdf');
const L = 1024;
writeFileSync(htmlPath, `<!doctype html><html><head><meta charset="utf-8"><style>@page{size:${L}px ${L}px;margin:0}html,body{margin:0;padding:0;width:${L}px;height:${L}px}svg{display:block;width:${L}px;height:${L}px}</style></head><body>${svg}</body></html>`);
app.whenReady().then(async () => {
    const win = new BrowserWindow({ show: false, width: L, height: L, webPreferences: {} });
    const done = new Promise((r) => win.webContents.once('did-finish-load', r));
    await win.loadFile(htmlPath);
    await done;
    await new Promise((r) => setTimeout(r, 150));
    const pdf = await win.webContents.printToPDF({ printBackground: true, preferCSSPageSize: true, margins: { marginType: 'none' } });
    writeFileSync(out, pdf);
    console.log(`wrote ${out} (${pdf.length} bytes)`);
    app.quit();
});
