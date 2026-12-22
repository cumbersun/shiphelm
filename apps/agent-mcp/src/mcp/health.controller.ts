import { Controller, Get, Res } from '@nestjs/common';
import type { FastifyReply } from 'fastify';
import { AgentApiClient } from '../backend/agent-api-client.service';

@Controller()
export class HealthController {
  constructor(private readonly api: AgentApiClient) {}

  @Get('health')
  health() {
    return {
      status: 'ok',
      service: 'agent-mcp',
      time: new Date().toISOString(),
    };
  }

  @Get('health/ready')
  async readiness(@Res({ passthrough: true }) reply: FastifyReply) {
    const readiness = await this.api.checkReadiness();
    if (!readiness.ready) reply.status(503);
    return {
      status: readiness.ready ? 'ready' : 'not_ready',
      service: 'agent-mcp',
      dependencies: {
        backend: readiness.backendReachable ? 'ok' : 'unavailable',
        mcp_service_credential: readiness.serviceCredentialVerified
          ? 'verified'
          : readiness.serviceCredentialConfigured ? 'rejected_or_unavailable' : 'missing',
      },
      time: new Date().toISOString(),
    };
  }
}
