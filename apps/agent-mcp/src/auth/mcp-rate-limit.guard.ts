import {
  CanActivate,
  ExecutionContext,
  Injectable,
} from '@nestjs/common';
import type { FastifyReply, FastifyRequest } from 'fastify';
import { createHash } from 'node:crypto';
import { AppConfigService } from '../config/config.service';
import { McpMetricsService } from '../observability/mcp-metrics.service';
import { McpJSONRPCRequestException, mcpRequestCost } from './mcp-request-policy';
import { McpRateLimitService } from './mcp-rate-limit.service';
import { getBackendCredentialToken, getUserContext } from './user-context';

@Injectable()
export class McpRateLimitGuard implements CanActivate {
  constructor(
    private readonly limiter: McpRateLimitService,
    private readonly metrics: McpMetricsService,
    private readonly config: AppConfigService,
  ) {}

  canActivate(executionContext: ExecutionContext): boolean {
    const context = getUserContext();
    const token = getBackendCredentialToken(context);
    const request = executionContext.switchToHttp().getRequest<FastifyRequest>();
    const networkKey = request.ip || request.socket?.remoteAddress || 'unknown';
    // Anonymous requests still consume a source-scoped bucket before the auth
    // guard rejects them. This prevents missing/invalid credential floods from
    // bypassing the process-level network protection.
    const keyMaterial = token ? `credential\0${token}` : `anonymous\0${networkKey}`;
    const key = createHash('sha256').update(keyMaterial).digest('hex');
    let cost: number;
    try {
      cost = mcpRequestCost(request.body, this.config.mcpMaxBatchSize);
    } catch (error) {
      const charged = this.limiter.consume(key, 1, Date.now(), networkKey);
      if (!charged.allowed) this.reject(executionContext, charged.retryAfterSeconds);
      throw error;
    }
    const result = this.limiter.consume(key, cost, Date.now(), networkKey);
    if (result.allowed) return true;

    this.reject(executionContext, result.retryAfterSeconds);
  }

  private reject(executionContext: ExecutionContext, retryAfterSeconds: number): never {
    this.metrics.recordRateLimitRejection();
    executionContext.switchToHttp().getResponse<FastifyReply>()
      .header('Retry-After', String(retryAfterSeconds));
    throw new McpJSONRPCRequestException(-32002, 'MCP request rate limit exceeded', 429);
  }
}
