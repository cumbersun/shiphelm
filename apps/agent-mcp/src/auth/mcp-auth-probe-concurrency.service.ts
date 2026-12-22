import { Injectable } from '@nestjs/common';
import { AppConfigService } from '../config/config.service';
import { McpMetricsService } from '../observability/mcp-metrics.service';

@Injectable()
export class McpAuthProbeConcurrencyService {
    private active = 0;

    constructor(
        private readonly config: AppConfigService,
        private readonly metrics: McpMetricsService,
    ) {}

    tryAcquire(): boolean {
        if (this.active >= this.config.mcpMaxInFlightRequests) {
            this.metrics.recordConcurrencyRejection();
            return false;
        }
        this.active += 1;
        return true;
    }

    release(): void {
        this.active = Math.max(0, this.active - 1);
    }
}
