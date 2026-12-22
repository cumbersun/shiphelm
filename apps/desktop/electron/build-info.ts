// Constants injected at build time via esbuild `define` (see scripts/build-main.mjs).
declare const __AICP_WEB_URL__: string;
declare const __AICP_API_BASE__: string;
declare const __AICP_API_BASE_UNAUTH__: string;
declare const __AICP_NEXUS_API_BASE__: string;
declare const __AICP_ENV__: string;
declare const __AICP_DESKTOP_VERSION__: string;
declare const __AICP_PRODUCT_NAME__: string;
declare const __AICP_DESKTOP_ASSISTANT_ENABLED__: string;

export const BUILD = {
	// Remote URL the packaged main window loads (renderer origin).
	webUrl: typeof __AICP_WEB_URL__ !== 'undefined' ? __AICP_WEB_URL__ : '',
	apiBase: typeof __AICP_API_BASE__ !== 'undefined' ? __AICP_API_BASE__ : '',
	apiBaseUnauth: typeof __AICP_API_BASE_UNAUTH__ !== 'undefined' ? __AICP_API_BASE_UNAUTH__ : '',
	nexusApiBase: typeof __AICP_NEXUS_API_BASE__ !== 'undefined' ? __AICP_NEXUS_API_BASE__ : '',
	env: typeof __AICP_ENV__ !== 'undefined' ? __AICP_ENV__ : 'dev',
	version: typeof __AICP_DESKTOP_VERSION__ !== 'undefined' ? __AICP_DESKTOP_VERSION__ : '',
	productName: typeof __AICP_PRODUCT_NAME__ !== 'undefined' ? __AICP_PRODUCT_NAME__ : '',
	desktopAssistantEnabled: typeof __AICP_DESKTOP_ASSISTANT_ENABLED__ !== 'undefined' ? __AICP_DESKTOP_ASSISTANT_ENABLED__ : '',
};
