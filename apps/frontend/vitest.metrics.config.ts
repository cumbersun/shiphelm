import path from 'node:path';
import { defineConfig } from 'vitest/config';

export default defineConfig({
    resolve: {
        alias: {
            '@': path.resolve(__dirname, 'src'),
        },
    },
    test: {
        name: 'metrics',
        environment: 'jsdom',
        setupFiles: ['./src/ui/test/setup.ts'],
        include: ['src/api/metricsApi.test.ts', 'src/views/metrics/MetricsOutlierFilter.test.tsx', 'src/views/metrics/StageWaitingTable.test.tsx', 'src/views/metrics/PlatformUsageSection.test.tsx', 'src/views/metrics/DeliveryBreakdownTables.test.tsx', 'src/views/metrics/useMetricsDrilldownPagination.test.tsx', 'src/views/metrics/taskDeliveryFormat.test.ts', 'src/views/metrics/taskDeliveryBusinessFilter.test.ts', 'src/views/metrics/TaskDeliveryPage.test.tsx'],
        css: false,
    },
});
