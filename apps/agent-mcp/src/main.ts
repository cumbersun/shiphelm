import 'reflect-metadata';
import { Logger } from '@nestjs/common';
import { NestFactory } from '@nestjs/core';
import {
  FastifyAdapter,
  NestFastifyApplication,
} from '@nestjs/platform-fastify';
import { AppModule } from './app.module';
import { AppConfigService } from './config/config.service';
import {
  AGENT_MCP_HTTP_PREFIX,
  CONTEXT_MCP_HTTP_PATH,
  CURSOR_MCP_HTTP_PATH,
  MCP_HTTP_PATH,
} from './mcp/mcp-routes';

async function bootstrap(): Promise<void> {
  const app = await NestFactory.create<NestFastifyApplication>(
    AppModule,
    new FastifyAdapter({ logger: false }),
  );

  app.setGlobalPrefix(AGENT_MCP_HTTP_PREFIX);
  app.enableShutdownHooks();

  const config = app.get(AppConfigService);
  await app.listen({ port: config.port, host: process.env.MCP_BIND_HOST || '0.0.0.0' });

  Logger.log(
    `Agent MCP listening on :${config.port} (${config.nodeEnv}) — POST ${MCP_HTTP_PATH} / POST ${CURSOR_MCP_HTTP_PATH} / POST ${CONTEXT_MCP_HTTP_PATH}`,
    'Bootstrap',
  );
}

void bootstrap();
