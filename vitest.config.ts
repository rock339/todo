import { defineConfig } from 'vitest/config';

export default defineConfig({
  test: {
    environment: 'node',
    include: ['src/**/*.test.ts', 'src/**/*.test.tsx'],
    // Web UI 用例依赖真实防抖计时（离线补传 400ms/1200ms），给足超时。
    testTimeout: 15000,
    hookTimeout: 15000,
  },
});
