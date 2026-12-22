import { BrowserWindow, screen } from 'electron';
import { createLogger } from './logger';
import { BUILD } from './build-info';

const log = createLogger('splash');
const RETRY_PROTOCOL = 'codriver-splash';

export type ServiceState = 'pending' | 'starting' | 'ready' | 'failed' | 'skipped';
export type SplashRetryService = 'gateway' | 'nexus';

let splashWin: BrowserWindow | null = null;
let ready = false;
let retryHandler: ((service: SplashRetryService) => void) | null = null;
const pendingUpdates = new Map<string, { state: ServiceState; detail?: string }>();
const ICON_SVG_DATA_URL =
	'data:image/svg+xml;base64,PHN2ZyB3aWR0aD0iMTAyNCIgaGVpZ2h0PSIxMDI0IiB2aWV3Qm94PSIwIDAgMTAyNCAxMDI0IiBmaWxsPSJub25lIiB4bWxucz0iaHR0cDovL3d3dy53My5vcmcvMjAwMC9zdmciPgogIDxkZWZzPgogICAgPGxpbmVhckdyYWRpZW50IGlkPSJpY29uLWJvZHkiIHgxPSI1MTIiIHkxPSIxMDAiIHgyPSI1MTIiIHkyPSI5MjQiIGdyYWRpZW50VW5pdHM9InVzZXJTcGFjZU9uVXNlIj4KICAgICAgPHN0b3Agb2Zmc2V0PSIwIiBzdG9wLWNvbG9yPSIjRkZGRkZGIi8+CiAgICAgIDxzdG9wIG9mZnNldD0iMSIgc3RvcC1jb2xvcj0iI0Y1RjdGQiIvPgogICAgPC9saW5lYXJHcmFkaWVudD4KICAgIDxmaWx0ZXIgaWQ9Imljb24tc2hhZG93IiB4PSIzNSIgeT0iNDkiIHdpZHRoPSI5NTQiIGhlaWdodD0iOTU0IiBmaWx0ZXJVbml0cz0idXNlclNwYWNlT25Vc2UiIGNvbG9yLWludGVycG9sYXRpb24tZmlsdGVycz0ic1JHQiI+CiAgICAgIDxmZUZsb29kIGZsb29kLW9wYWNpdHk9IjAiIHJlc3VsdD0iQmFja2dyb3VuZEltYWdlRml4Ii8+CiAgICAgIDxmZUNvbG9yTWF0cml4IGluPSJTb3VyY2VBbHBoYSIgdHlwZT0ibWF0cml4IiB2YWx1ZXM9IjAgMCAwIDAgMCAwIDAgMCAwIDAgMCAwIDAgMCAwIDAgMCAwIDEyNyAwIiByZXN1bHQ9ImhhcmRBbHBoYSIvPgogICAgICA8ZmVPZmZzZXQgZHk9IjE0Ii8+CiAgICAgIDxmZUdhdXNzaWFuQmx1ciBzdGREZXZpYXRpb249IjIyIi8+CiAgICAgIDxmZUNvbG9yTWF0cml4IHR5cGU9Im1hdHJpeCIgdmFsdWVzPSIwIDAgMCAwIDAuMDQzMTM3MyAwIDAgMCAwIDAuMTIxNTY5IDAgMCAwIDAgMC4yMjc0NTEgMCAwIDAgMC4xOCAwIi8+CiAgICAgIDxmZUJsZW5kIG1vZGU9Im5vcm1hbCIgaW4yPSJCYWNrZ3JvdW5kSW1hZ2VGaXgiIHJlc3VsdD0iZWZmZWN0MV9kcm9wU2hhZG93XzFfMSIvPgogICAgICA8ZmVCbGVuZCBtb2RlPSJub3JtYWwiIGluPSJTb3VyY2VHcmFwaGljIiBpbjI9ImVmZmVjdDFfZHJvcFNoYWRvd18xXzEiIHJlc3VsdD0ic2hhcGUiLz4KICAgIDwvZmlsdGVyPgogICAgPGxpbmVhckdyYWRpZW50IGlkPSJwYWludDBfbGluZWFyIiB4MT0iNi41MTU0NiIgeTE9IjEzLjUwNzciIHgyPSIyOC40MzgzIiB5Mj0iMjYuNTA5NCIgZ3JhZGllbnRVbml0cz0idXNlclNwYWNlT25Vc2UiPgogICAgICA8c3RvcCBzdG9wLWNvbG9yPSIjMDRDRkFGIi8+CiAgICAgIDxzdG9wIG9mZnNldD0iMSIgc3RvcC1jb2xvcj0iIzBDOERGRCIvPgogICAgPC9saW5lYXJHcmFkaWVudD4KICAgIDxsaW5lYXJHcmFkaWVudCBpZD0icGFpbnQxX2xpbmVhciIgeDE9IjYuNTE1NDYiIHkxPSIxMy41MDc3IiB4Mj0iMjguNDM4MyIgeTI9IjI2LjUwOTQiIGdyYWRpZW50VW5pdHM9InVzZXJTcGFjZU9uVXNlIj4KICAgICAgPHN0b3Agc3RvcC1jb2xvcj0iIzA0Q0ZBRiIvPgogICAgICA8c3RvcCBvZmZzZXQ9IjEiIHN0b3AtY29sb3I9IiMwQzhERkQiLz4KICAgIDwvbGluZWFyR3JhZGllbnQ+CiAgPC9kZWZzPgoKICA8cmVjdCB4PSIxMDAiIHk9IjEwMCIgd2lkdGg9IjgyNCIgaGVpZ2h0PSI4MjQiIHJ4PSIxODUiIHJ5PSIxODUiIGZpbGw9InVybCgjaWNvbi1ib2R5KSIgZmlsdGVyPSJ1cmwoI2ljb24tc2hhZG93KSIvPgoKICA8ZyB0cmFuc2Zvcm09InRyYW5zbGF0ZSgxOTMuNzUyIDE5OS4yMDMpIHNjYWxlKDE5Ljg5MykiPgogICAgPHBhdGggZD0iTTE0LjYzOTkgMy45Mjk2M0MxNi4wNTYxIDMuMDc4MDIgMTcuODk3NyAzLjUzMTggMTguNzUyNCA0Ljk0MjgzTDI5LjA2ODkgMjEuOTczOUMyOS45MjM0IDIzLjM4NDkgMjkuNDY4MSAyNS4yMTg5IDI4LjA1MiAyNi4wNzA0QzI2LjYzNTggMjYuOTIxOSAyNC43OTUyIDI2LjQ2ODIgMjMuOTQwNCAyNS4wNTcyTDEzLjYyMzkgOC4wMjcxMkMxMi43NjkxIDYuNjE2MDcgMTMuMjIzNiA0Ljc4MTI5IDE0LjYzOTkgMy45Mjk2M1oiIGZpbGw9InVybCgjcGFpbnQwX2xpbmVhcikiLz4KICAgIDxwYXRoIGQ9Ik04LjI4Njc3IDEyLjgzNDdDOS40NDQyOCAxMC44Njk5IDEyLjI5NTggMTAuODY5OSAxMy40NTMzIDEyLjgzNDdMMTguODEgMjEuOTI5MkMyMC4zNTIyIDI0LjU0NzUgMTcuNDQyMyAyNy41MjAzIDE0Ljc3NjQgMjYuMDVMMTQuMjU0OCAyNS43NjI1QzEyLjE0ODkgMjQuNjAxMiA5LjU5MTE1IDI0LjYwMTIgNy40ODUzMiAyNS43NjI1TDYuOTYyNzIgMjYuMDVDNC4yOTY4MiAyNy41MjAzIDEuMzg3MDYgMjQuNTQ3NSAyLjkyOTE0IDIxLjkyOTJMOC4yODY3NyAxMi44MzQ3WiIgZmlsbD0idXJsKCNwYWludDFfbGluZWFyKSIvPgogIDwvZz4KPC9zdmc+Cg==';

function escapeHtml(s: string): string {
	return s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');
}

function buildHtml(): string {
	const productName = BUILD.productName || 'Codriver';
	return `<!DOCTYPE html>
<html>
<head>
<meta charset="utf-8">
<style>
*{margin:0;padding:0;box-sizing:border-box}
body{
	font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,Helvetica,Arial,sans-serif;
	background:#f5f5f7;color:#1d1d1f;
	display:flex;flex-direction:column;align-items:center;justify-content:center;
	height:100vh;-webkit-app-region:drag;user-select:none;overflow:hidden;
}
@media(prefers-color-scheme:dark){
	body{background:#1a1a1e;color:#f5f5f7}
	.sub{color:#6e6e73}
	.row{background:rgba(255,255,255,.04)}
}
.icon{width:56px;height:56px;border-radius:14px;margin-bottom:10px}
.title{font-size:17px;font-weight:600;letter-spacing:-.2px}
.sub{font-size:11px;color:#86868b;margin:4px 0 20px}
.list{width:260px}
.row{display:flex;align-items:center;gap:10px;padding:7px 12px;border-radius:8px;margin-bottom:2px}
.lbl{flex:1;font-size:13px;font-weight:500}
.actions{display:flex;align-items:center;gap:8px;margin-left:auto;-webkit-app-region:no-drag}
.det{font-size:11px;color:#86868b;max-width:112px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;text-align:right}
.dot{width:14px;height:14px;flex-shrink:0;display:flex;align-items:center;justify-content:center}
.sp{width:14px;height:14px;border:2px solid #d2d2d7;border-top-color:#0071e3;border-radius:50%;animation:r .7s linear infinite}
.ck{width:14px;height:14px;background:#34c759;border-radius:50%;display:flex;align-items:center;justify-content:center}
.ck::after{content:'';width:4px;height:7px;border:solid #fff;border-width:0 1.5px 1.5px 0;transform:rotate(45deg);margin-top:-1px}
.er{width:14px;height:14px;background:#ff3b30;border-radius:50%;display:flex;align-items:center;justify-content:center}
.er::after{content:'!';color:#fff;font-size:9px;font-weight:700}
.pd{width:6px;height:6px;background:#d2d2d7;border-radius:50%}
.retry{display:none;border:0;border-radius:999px;padding:3px 8px;background:#0071e3;color:#fff;font-size:11px;line-height:1;cursor:pointer}
.retry:hover{background:#0062c7}
@keyframes r{to{transform:rotate(360deg)}}
</style>
<script>
window.updateService=function(id,state,detail){
var r=document.getElementById(id);if(!r)return;
var d=r.querySelector('.dot'),det=r.querySelector('.det'),btn=r.querySelector('.retry'),h='';
if(state==='starting')h='<div class="sp"></div>';
else if(state==='ready')h='<div class="ck"></div>';
else if(state==='failed')h='<div class="er"></div>';
else h='<div class="pd"></div>';
d.innerHTML=h;
det.textContent=detail!=null?detail:'';
btn.style.display=state==='failed'&&btn.dataset.retryable==='true'?'inline-flex':'none';
};
window.retryService=function(service){
window.location.href='${RETRY_PROTOCOL}://retry/'+encodeURIComponent(service);
};
</script>
</head>
<body>
<img class="icon" src="ICON_SRC" alt="">
<div class="title">${escapeHtml(productName)}</div>
<div class="sub">正在准备环境</div>
<div class="list">
<div class="row" id="svc-gateway"><div class="dot"><div class="sp"></div></div><span class="lbl">\u7f51\u5173\u670d\u52a1</span><div class="actions"><span class="det"></span><button class="retry" data-retryable="true" onclick="retryService('gateway')">\u91cd\u8bd5</button></div></div>
<div class="row" id="svc-nexus"><div class="dot"><div class="sp"></div></div><span class="lbl">Nexus</span><div class="actions"><span class="det"></span><button class="retry" data-retryable="true" onclick="retryService('nexus')">\u91cd\u8bd5</button></div></div>
</html>`;
}

export function createSplashWindow(): BrowserWindow {
	const html = buildHtml().replace('ICON_SRC', ICON_SVG_DATA_URL);
	const { width: sw, height: sh } = screen.getPrimaryDisplay().workAreaSize;
	splashWin = new BrowserWindow({
		width: 360,
		height: 260,
		x: Math.round((sw - 360) / 2),
		y: Math.round((sh - 260) / 2),
		frame: false,
		transparent: false,
		resizable: false,
		movable: false,
		alwaysOnTop: true,
		skipTaskbar: true,
		show: false,
		hasShadow: true,
		roundedCorners: true,
		backgroundColor: '#f5f5f7',
		webPreferences: { contextIsolation: true, sandbox: true, nodeIntegration: false },
	});

	splashWin.once('ready-to-show', () => {
		ready = true;
		splashWin?.show();
		for (const [service, payload] of pendingUpdates.entries()) {
			updateSplashService(service, payload.state, payload.detail);
		}
	});
	splashWin.webContents.on('will-navigate', (event, url) => {
		if (!url.startsWith(`${RETRY_PROTOCOL}://retry/`)) return;
		event.preventDefault();
		const service = decodeURIComponent(url.slice(`${RETRY_PROTOCOL}://retry/`.length)) as SplashRetryService;
		retryHandler?.(service);
	});
	splashWin.loadURL(`data:text/html;charset=utf-8,${encodeURIComponent(html)}`);

	log.info('splash created');
	return splashWin;
}

export function updateSplashService(service: string, state: ServiceState, detail?: string): void {
	pendingUpdates.set(service, { state, detail });
	if (!splashWin || splashWin.isDestroyed() || !ready) return;
	const arg = detail !== undefined ? `, ${JSON.stringify(detail)}` : '';
	splashWin.webContents
		.executeJavaScript(`updateService(${JSON.stringify(`svc-${service}`)}, ${JSON.stringify(state)}${arg})`)
		.catch(() => { /* window may be closing */ });
}

export function setSplashRetryHandler(handler: ((service: SplashRetryService) => void) | null): void {
	retryHandler = handler;
}

export function closeSplashWindow(): void {
	if (!splashWin || splashWin.isDestroyed()) return;
	log.info('closing splash');
	const w = splashWin;
	splashWin = null;
	ready = false;
	retryHandler = null;
	pendingUpdates.clear();
	w.close();
}
