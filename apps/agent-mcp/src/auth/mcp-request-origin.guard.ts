import { CanActivate, ExecutionContext, Injectable } from '@nestjs/common';
import type { FastifyRequest } from 'fastify';
import { AppConfigService } from '../config/config.service';
import { McpJSONRPCRequestException } from './mcp-request-policy';

/** Reject invalid Origin values before rate limiting or backend session validation. */
@Injectable()
export class McpRequestOriginGuard implements CanActivate {
  constructor(private readonly config: AppConfigService) {}

  canActivate(executionContext: ExecutionContext): boolean {
    const request = executionContext.switchToHttp().getRequest<FastifyRequest>();
    const origin = typeof request.headers.origin === 'string'
      ? request.headers.origin
      : undefined;
    if (origin !== undefined && !this.config.isMcpOriginAllowed(origin)) {
      throw new McpJSONRPCRequestException(-32000, 'Forbidden request origin', 403);
    }
    return true;
  }
}
