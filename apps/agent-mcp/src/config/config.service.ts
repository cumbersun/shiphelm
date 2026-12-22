import { Injectable } from '@nestjs/common';
import { ConfigService } from '@nestjs/config';
import type { AppConfig } from './config.schema';

@Injectable()
export class AppConfigService {
    constructor(private readonly config: ConfigService<AppConfig, true>) {}

    get port(): number {
        return this.config.get('PORT', { infer: true });
    }

    get nodeEnv(): AppConfig['NODE_ENV'] {
        return this.config.get('NODE_ENV', { infer: true });
    }

    get backendApiUrl(): string {
        return this.config.get('BACKEND_API_URL', { infer: true });
    }

    get backendTimeoutMs(): number {
        return this.config.get('BACKEND_TIMEOUT_MS', { infer: true });
    }

    get backendMaxResponseBytes(): number {
        return this.config.get('BACKEND_MAX_RESPONSE_BYTES', { infer: true });
    }

    get backendMcpServiceToken(): string {
        return this.config.get('BACKEND_MCP_SERVICE_TOKEN', { infer: true });
    }

    get mcpLogStartEvents(): boolean {
        return this.config.get('MCP_LOG_START_EVENTS', { infer: true });
    }

    get mcpAllowedOrigins(): string[] {
        const configured = this.config.get('MCP_ALLOWED_ORIGINS', { infer: true });
        return configured.length > 0
            ? configured
            : [`http://127.0.0.1:${this.port}`, `http://localhost:${this.port}`, `http://[::1]:${this.port}`];
    }

    isMcpOriginAllowed(origin: string): boolean {
        if (this.config.get('MCP_ALLOWED_ORIGINS', { infer: true }).length > 0) {
            return this.mcpAllowedOrigins.includes('*')
                || this.mcpAllowedOrigins.includes(origin);
        }
        if (this.nodeEnv === 'production') return false;
        try {
            const parsed = new URL(origin);
            return (parsed.protocol === 'http:' || parsed.protocol === 'https:')
                && isLoopbackHostname(parsed.hostname);
        } catch {
            return false;
        }
    }

    get mcpMaxResponseBytes(): number {
        return this.config.get('MCP_MAX_RESPONSE_BYTES', { infer: true });
    }

    get mcpRateLimitWindowMs(): number {
        return this.config.get('MCP_RATE_LIMIT_WINDOW_MS', { infer: true });
    }

    get mcpRateLimitMaxRequests(): number {
        return this.config.get('MCP_RATE_LIMIT_MAX_REQUESTS', { infer: true });
    }

    get mcpRateLimitGlobalMaxRequests(): number {
        return this.config.get('MCP_RATE_LIMIT_GLOBAL_MAX_REQUESTS', { infer: true });
    }

    get mcpRateLimitMaxKeys(): number {
        return this.config.get('MCP_RATE_LIMIT_MAX_KEYS', { infer: true });
    }

    get mcpMaxBatchSize(): number {
        return this.config.get('MCP_MAX_BATCH_SIZE', { infer: true });
    }

    get mcpAuthCacheTtlMs(): number {
        return this.config.get('MCP_AUTH_CACHE_TTL_MS', { infer: true });
    }

    get mcpMaxInFlightRequests(): number {
        return this.config.get('MCP_MAX_IN_FLIGHT_REQUESTS', { infer: true });
    }

    get mcpTransportCloseTimeoutMs(): number {
        return this.config.get('MCP_TRANSPORT_CLOSE_TIMEOUT_MS', { infer: true });
    }

    get mcpSseStreamEnabled(): boolean {
        return this.config.get('MCP_SSE_STREAM_ENABLED', { infer: true });
    }

    get mcpMaxSseStreams(): number {
        return this.config.get('MCP_MAX_SSE_STREAMS', { infer: true });
    }

    get mcpSseKeepAliveMs(): number {
        return this.config.get('MCP_SSE_KEEPALIVE_MS', { infer: true });
    }

    get mcpInFlightStaleMs(): number {
        return this.config.get('MCP_IN_FLIGHT_STALE_MS', { infer: true });
    }

    get mcpToolTimeoutMs(): number {
        return this.config.get('MCP_TOOL_TIMEOUT_MS', { infer: true });
    }

    get mcpToolSlowMs(): number {
        return this.config.get('MCP_TOOL_SLOW_MS', { infer: true });
    }

    get mcpMetricsSnapshotIntervalMs(): number {
        return this.config.get('MCP_METRICS_SNAPSHOT_INTERVAL_MS', { infer: true });
    }

    get mcpWriteConfirmSecret(): string {
        return this.config.get('MCP_WRITE_CONFIRM_SECRET', { infer: true }).trim();
    }

    get mcpWriteConfirmTtlMs(): number {
        return this.config.get('MCP_WRITE_CONFIRM_TTL_MS', { infer: true });
    }

    get mcpPreauthGrantMaxUses(): number {
        return this.config.get('MCP_PREAUTH_GRANT_MAX_USES', { infer: true });
    }

    /** 门禁是否启用：只看密钥有没有配，不另设开关——少一个能配错的地方。 */
    get writeConfirmationEnabled(): boolean {
        return this.mcpWriteConfirmSecret !== '';
    }

    get trustedMaterialImageHosts(): string[] {
        return this.config.get('TRUSTED_MATERIAL_IMAGE_HOSTS', { infer: true });
    }

    get mcpServer() {
        return {
            name: this.config.get('MCP_SERVER_NAME', { infer: true }),
            version: this.config.get('MCP_SERVER_VERSION', { infer: true }),
        };
    }
}

function isLoopbackHostname(hostname: string): boolean {
    return hostname === 'localhost' || hostname === '127.0.0.1' || hostname === '[::1]';
}
