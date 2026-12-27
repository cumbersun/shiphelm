import { request } from '@/utils/request';
import type { AicpDesktopReleaseMetadata } from '@/types/desktop';

const DEFAULT_PLATFORM = 'darwin-arm64';
function resolveDesktopReleaseEnv(): 'test' | 'production' {
    const configured = (import.meta.env.VITE_DESKTOP_RELEASE_ENV as string | undefined)?.trim().toLowerCase();
    if (configured === 'production' || configured === 'prod') return 'production';
    if (configured === 'test') return 'test';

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
