import { Module } from '@nestjs/common';
import { AppConfigModule } from './config/config.module';
import { McpModule } from './mcp/mcp.module';

@Module({
  imports: [AppConfigModule, McpModule],
})
export class AppModule {}
