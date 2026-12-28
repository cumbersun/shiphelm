import path from 'node:path';
import { defineConfig } from 'vitest/config';
export default defineConfig({
    resolve: { alias: { '@': path.resolve(__dirname, 'src') } },
    esbuild: { jsx: 'automatic' },
    test: { environment: 'jsdom', setupFiles: ['./src/test/resizeObserver.ts'], include: ['src/views/local-conversation/*.test.tsx', 'src/components/GatewayInstallCommand.test.tsx', 'src/components/gateway-connection/*.test.tsx'] },
});
