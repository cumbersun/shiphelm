import { CanActivate, HttpException, Injectable, ServiceUnavailableException, UnauthorizedException } from '@nestjs/common';
import { createHash } from 'node:crypto';
import { AgentApiClient } from '../backend/agent-api-client.service';
import { AgentApiError } from '../backend/agent-api-error';
import { AppConfigService } from '../config/config.service';
import { getBackendCredentialToken, getUserContext } from './user-context';
import { McpAuthProbeConcurrencyService } from './mcp-auth-probe-concurrency.service';

/**
 * 强制校验请求携带有效的当前用户凭证。
 * 用户认证由 backend 私有会话探针完成，具体对象权限仍由业务 API 的 auth+perm 中间件判定。
 */
@Injectable()
export class UserTokenGuard implements CanActivate {
  private readonly validSessions = new Map<string, {
    expiresAt: number;
    userId: string;
    authMode: 'platform_session' | 'api_credential';
    credentialId?: string;
    scopes: string[];
    caseCapabilitiesEnabled: boolean;
  }>();

  constructor(
    private readonly api: AgentApiClient,
    private readonly config: AppConfigService,
    private readonly probes: McpAuthProbeConcurrencyService,
  ) {}

  async canActivate(): Promise<boolean> {
    const ctx = getUserContext();
    const token = getBackendCredentialToken(ctx);
    if (!ctx || !token) {
      throw new UnauthorizedException('缺少平台用户身份');
    }
    const key = createHash('sha256').update(token).digest('hex');
    const now = Date.now();
    const cached = this.validSessions.get(key);
    if (cached && cached.expiresAt > now) {
      ctx.userId = cached.userId;
      ctx.authMode = cached.authMode;
      ctx.credentialId = cached.credentialId;
      ctx.scopes = [...cached.scopes];
      ctx.caseCapabilitiesEnabled = cached.caseCapabilitiesEnabled;
      if (ctx.backendCredential) {
        ctx.backendCredential.type = cached.authMode;
      }
      return true;
    }
    this.validSessions.delete(key);
    if (!this.probes.tryAcquire()) {
      throw new ServiceUnavailableException({ code: 'MCP_SERVER_BUSY', message: 'MCP server is busy' });
    }
    try {
      const session = await this.api.validateCurrentSession();
      ctx.userId = session.userId;
      ctx.personalCredential = session.personalCredential;
      ctx.authMode = session.authMode;
      ctx.credentialId = session.credentialId;
      ctx.scopes = [...session.scopes];
      ctx.caseCapabilitiesEnabled = session.caseCapabilitiesEnabled;
      if (ctx.backendCredential) {
        ctx.backendCredential.type = session.authMode;
      }
      if (this.config.mcpAuthCacheTtlMs > 0 && session.authMode === 'platform_session') {
        if (this.validSessions.size >= 10_000) {
          this.validSessions.delete(this.validSessions.keys().next().value as string);
        }
        this.validSessions.set(key, {
          expiresAt: now + this.config.mcpAuthCacheTtlMs,
          userId: session.userId,
          authMode: session.authMode,
          credentialId: session.credentialId,
          scopes: [...session.scopes],
          caseCapabilitiesEnabled: session.caseCapabilitiesEnabled,
        });
      }
      return true;
    } catch (error) {
      if (error instanceof AgentApiError) {
        if (error.code === 'AUTH_REQUIRED' || error.code === 'USER_NOT_FOUND') {
          throw new UnauthorizedException({
            code: error.code,
            message: error.message,
            data: error.details,
          });
        }
        // The session probe also verifies the private MCP channel and backend
        // health. Configuration, transport, and platform failures must not be
        // presented as an expired end-user login.
        throw new HttpException({
          code: error.code,
          message: error.message,
          data: error.details,
        }, error.code === 'RATE_LIMITED' ? 429 : 503);
      }
      const message = error instanceof Error && error.message.trim()
        ? error.message.trim()
        : 'platform session validation failed';
      throw new ServiceUnavailableException({
        code: 'BACKEND_UNAVAILABLE',
        message,
        data: error instanceof Error ? { name: error.name } : null,
      });
    } finally {
      this.probes.release();
    }
  }
}
