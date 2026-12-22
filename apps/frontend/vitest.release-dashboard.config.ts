import path from 'node:path';
import { defineConfig } from 'vitest/config';

export default defineConfig({
    resolve: {
        alias: {
            '@': path.resolve(__dirname, 'src'),
        },
    },
    test: {
        name: 'release-dashboard',
        environment: 'jsdom',
        include: ['src/views/release-dashboard/**/*.{test,spec}.{ts,tsx}'],
        css: false,
    },
});
