import { session } from 'electron';
import { BUILD } from './build-info';
import { applyRequestHeaderProfile, shouldInjectRequestHeaders } from './request-header-profiles';
import { settings } from './settings';
import { rendererBase } from './window';

let installed = false;

function originOf(raw: string | undefined): string | null {
	if (!raw) return null;
	try {
		return new URL(raw).origin;
	} catch {
		return null;
	}
}

function allowedOrigins(): Set<string> {
	const origins = new Set<string>();
	const rendererOrigin = originOf(rendererBase());
	const apiOrigin = originOf(BUILD.apiBase);
	if (rendererOrigin) origins.add(rendererOrigin);
	if (apiOrigin) origins.add(apiOrigin);
	return origins;
}

export function installTestRequestHeaders(): void {
	if (installed || BUILD.env !== 'test') return;
	installed = true;

	const origins = allowedOrigins();
	if (origins.size === 0) return;

	session.defaultSession.webRequest.onBeforeSendHeaders(
		{ urls: ['http://*/*', 'https://*/*'] },
		(details, callback) => {
			if (!shouldInjectRequestHeaders(details.url, origins)) {
				callback({ requestHeaders: details.requestHeaders });
				return;
			}
			callback({
				requestHeaders: applyRequestHeaderProfile(settings.getRequestHeaderProfile(), details.requestHeaders),
			});
		},
	);
}
