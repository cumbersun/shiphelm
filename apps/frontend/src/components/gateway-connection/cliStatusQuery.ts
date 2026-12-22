import { fetchNativeCLIStatus } from '@/views/local-conversation/api';

export const cliProviders = ['codex', 'cursor', 'claude'] as const;

export function cliStatusQuery(provider: typeof cliProviders[number], gatewayUrl: string, userID?: string | number | null) {
    return {
        queryKey: ['gateway-cli-status', gatewayUrl, userID, provider],
        queryFn: async () => {
            const result = await fetchNativeCLIStatus(provider, gatewayUrl);
            if (result.provider !== provider || typeof result.installed !== 'boolean') throw new Error('invalid CLI status');
            return result;
        },
        retry: false as const,
    };
}
