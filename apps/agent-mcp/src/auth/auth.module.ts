import { Module } from '@nestjs/common';
import { UserTokenGuard } from './user-token.guard';
import { McpRateLimitGuard } from './mcp-rate-limit.guard';
import { McpRateLimitService } from './mcp-rate-limit.service';
import { ObservabilityModule } from '../observability/observability.module';
import { PlatformSessionAuth } from './platform-session-auth.service';
import { ApiCredentialAuth } from './api-credential-auth.service';
import { BackendModule } from '../backend/backend.module';
import { McpRequestOriginGuard } from './mcp-request-origin.guard';
import { McpAuthProbeConcurrencyService } from './mcp-auth-probe-concurrency.service';
import { RequestAuthRouter } from './request-auth-router.service';

@Module({
    imports: [ObservabilityModule, BackendModule],
    providers: [
        PlatformSessionAuth,
        ApiCredentialAuth,
        RequestAuthRouter,
        McpRequestOriginGuard,
        UserTokenGuard,
        McpAuthProbeConcurrencyService,
        McpRateLimitService,
        McpRateLimitGuard,
    ],
    exports: [
        PlatformSessionAuth,
        ApiCredentialAuth,
        RequestAuthRouter,
        McpRequestOriginGuard,
        McpRateLimitService,
        UserTokenGuard,
        McpAuthProbeConcurrencyService,
        McpRateLimitGuard,
    ],
})
export class AuthModule {}
