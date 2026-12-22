import path from 'node:path';
import { defineConfig } from 'vitest/config';
export default defineConfig({
    resolve: { alias: { '@': path.resolve(__dirname, 'src') } },
    define: { __APP_BUILD_ENV__: JSON.stringify('test') },
    test: {
        environment: 'jsdom',
        setupFiles: ['./src/ui/test/setup.ts'],
        include: ['src/lib/analytics/*.test.{ts,tsx}', 'src/lib/webpro/*.test.ts'],
        css: false,
    },
});
