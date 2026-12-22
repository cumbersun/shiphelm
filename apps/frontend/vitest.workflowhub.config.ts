import path from 'node:path';
import { defineConfig } from 'vitest/config';

export default defineConfig({
    resolve: { alias: { '@': path.resolve(__dirname, 'src') } },
    test: {
        name: 'workflowhub',
        environment: 'jsdom',
        setupFiles: ['./src/ui/test/setup.ts'],
        include: ['src/views/workflow/**/*.test.{ts,tsx}'],
        css: false,
    },
});
