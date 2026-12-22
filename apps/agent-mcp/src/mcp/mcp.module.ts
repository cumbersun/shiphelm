import { BugReadCredentialsController } from './bug-read-credentials.controller';
import {
  MiddlewareConsumer,
  Module,
  NestModule,
  RequestMethod,
} from '@nestjs/common';
import { APP_FILTER } from '@nestjs/core';
import {
  ContextMcpController,
  CursorMcpController,
  McpController,
  McpTransportControllerSupport,
} from './mcp.controller';
import { HealthController } from './health.controller';
import { McpServerFactory } from './mcp-server.factory';
import { ToolsModule } from '../tools/tools.module';
import { AuthModule } from '../auth/auth.module';
import { UserContextMiddleware } from '../auth/user-context.middleware';
import { McpHttpExceptionFilter } from './mcp-http-exception.filter';
import { MetricsController } from '../observability/metrics.controller';
import { BackendModule } from '../backend/backend.module';
import { ObservabilityModule } from '../observability/observability.module';
import { McpConcurrencyService } from './mcp-concurrency.service';
import { MCP_STREAMABLE_HTTP_ROUTES } from './mcp-routes';
import { ToolCatalogController } from './tool-catalog.controller';

@Module({
  imports: [ToolsModule, AuthModule, BackendModule, ObservabilityModule],
  controllers: [
    BugReadCredentialsController,
    McpController,
    CursorMcpController,
    ContextMcpController,
    HealthController,
    MetricsController,
    ToolCatalogController,
  ],
  providers: [
    McpServerFactory,
    McpConcurrencyService,
    McpTransportControllerSupport,
    { provide: APP_FILTER, useClass: McpHttpExceptionFilter },
  ],
})
export class McpModule implements NestModule {
  configure(consumer: MiddlewareConsumer): void {
    // 所有 MCP 协议端点都必须建立用户身份的 AsyncLocalStorage 作用域。
    consumer
      .apply(UserContextMiddleware)
      .forRoutes(
        ...MCP_STREAMABLE_HTTP_ROUTES.map((path) => ({
          path,
          method: RequestMethod.ALL,
        })),
      );
  }
}
