import { Module } from '@nestjs/common';
import { McpMetricsService } from './mcp-metrics.service';
import { McpMetricsSnapshotService } from './mcp-metrics-snapshot.service';
import { ToolExecutionLogger } from './tool-execution-logger.service';

@Module({
  providers: [McpMetricsService, McpMetricsSnapshotService, ToolExecutionLogger],
  exports: [McpMetricsService, McpMetricsSnapshotService, ToolExecutionLogger],
})
export class ObservabilityModule {}
