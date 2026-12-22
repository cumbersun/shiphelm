import { request } from '@/utils/request';
import type { AicpDesktopReleaseMetadata } from '@/types/desktop';

const DEFAULT_PLATFORM = 'darwin-arm64';
const TEST_RELEASE_HOSTS = new Set([
    'localhost',
    '127.0.0.1',
    'dev.gatexsecurity.com',
    'gate-codriver-test.gatexsecurity.com',
]);
const PRODUCTION_RELEASE_HOSTS = new Set([
    'gate-aicp.dev.halftrust.xyz',
]);

function resolveDesktopReleaseEnv(): 'test' | 'production' {
    const configured = (import.meta.env.VITE_DESKTOP_RELEASE_ENV as string | undefined)?.trim().toLowerCase();
    if (configured === 'production' || configured === 'prod') return 'production';
    if (configured === 'test') return 'test';

    const host = window.location.hostname.toLowerCase();
    if (PRODUCTION_RELEASE_HOSTS.has(host)) return 'production';
    if (TEST_RELEASE_HOSTS.has(host) || host.endsWith('.test.gatexsecurity.com')) return 'test';
    return 'production';
}

export async function fetchLatestDesktopRelease(platform = DEFAULT_PLATFORM): Promise<AicpDesktopReleaseMetadata> {
    const releaseEnv = resolveDesktopReleaseEnv();
    const params = new URLSearchParams({
        env: releaseEnv,
        platform,
    });
    const { data } = await request.get<AicpDesktopReleaseMetadata>(`/api/desktop/releases/latest?${params.toString()}`);
    return data;
}
