export type RequestHeaderProfile = 'default' | 'lane1' | 'lane2' | 'lane3' | 'lane4';

export const REQUEST_HEADER_PROFILE_OPTIONS: Array<{ key: RequestHeaderProfile; label: string }> = [
	{ key: 'default', label: '默认' },
	{ key: 'lane1', label: 'lane1' },
	{ key: 'lane2', label: 'lane2' },
	{ key: 'lane3', label: 'lane3' },
	{ key: 'lane4', label: 'lane4' },
];

const PROFILE_HEADERS: Record<RequestHeaderProfile, Record<string, string>> = {
	default: {},
	lane1: { swim: 'lane1' },
	lane2: { swim: 'lane2' },
	lane3: { swim: 'lane3' },
	lane4: { swim: 'lane4' },
};

const MANAGED_HEADER_NAMES = ['swim'];

export function isRequestHeaderProfile(value: unknown): value is RequestHeaderProfile {
	return value === 'default' || value === 'lane1' || value === 'lane2' || value === 'lane3' || value === 'lane4';
}

export function applyRequestHeaderProfile(
	profile: RequestHeaderProfile,
	requestHeaders: Record<string, string | string[]>,
): Record<string, string | string[]> {
	const next = { ...requestHeaders };
	for (const name of MANAGED_HEADER_NAMES) {
		const current = Object.keys(next).find((key) => key.toLowerCase() === name.toLowerCase());
		if (current) delete next[current];
	}
	return { ...next, ...PROFILE_HEADERS[profile] };
}

export function shouldInjectRequestHeaders(rawUrl: string, allowedOrigins: Set<string>): boolean {
	try {
		return allowedOrigins.has(new URL(rawUrl).origin);
	} catch {
		return false;
	}
}
