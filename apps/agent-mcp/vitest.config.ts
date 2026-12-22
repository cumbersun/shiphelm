import swc from 'unplugin-swc';
import { defineConfig } from 'vitest/config';

// Nest 依赖 emitDecoratorMetadata；vitest 默认的 esbuild 会丢弃装饰器元数据，
// 因此用 swc 插件编译，保证 DI 在测试中可用。
export default defineConfig({
  test: {
    globals: true,
    root: './',
    include: ['src/**/*.spec.ts'],
  },
  plugins: [swc.vite()],
});
