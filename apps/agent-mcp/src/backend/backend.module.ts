import { Module } from '@nestjs/common';
import { AgentApiClient } from './agent-api-client.service';
import { ObservabilityModule } from '../observability/observability.module';

@Module({
    imports: [ObservabilityModule],
    providers: [AgentApiClient],
    exports: [AgentApiClient],
})
export class BackendModule {}
