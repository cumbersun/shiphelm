import { RequestMethod } from '@nestjs/common';
import { describe, expect, it, vi } from 'vitest';
import { UserContextMiddleware } from '../auth/user-context.middleware';
import { McpModule } from './mcp.module';

describe('McpModule', () => {
    it('applies user context middleware to all MCP endpoints', () => {
        const forRoutes = vi.fn();
        const apply = vi.fn(() => ({ forRoutes }));

        new McpModule().configure({ apply } as never);

        expect(apply).toHaveBeenCalledWith(UserContextMiddleware);
        expect(forRoutes).toHaveBeenCalledWith(
            { path: 'mcp', method: RequestMethod.ALL },
            { path: 'cursor/mcp', method: RequestMethod.ALL },
            { path: 'context/mcp', method: RequestMethod.ALL },
            { path: 'external/mcp', method: RequestMethod.ALL },
            { path: 'external/cursor/mcp', method: RequestMethod.ALL },
        );
    });
});
