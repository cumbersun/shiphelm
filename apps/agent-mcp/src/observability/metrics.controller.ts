import { Controller, Get, Header } from '@nestjs/common';
import { McpMetricsService } from './mcp-metrics.service';

@Controller()
export class MetricsController {
  constructor(private readonly metrics: McpMetricsService) {}

  @Get('metrics')
  @Header('Content-Type', 'text/plain; version=0.0.4; charset=utf-8')
  metricsText(): string {
    return this.metrics.renderPrometheus();
  }
}
