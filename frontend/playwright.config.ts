import { defineConfig } from '@playwright/test'

if (!process.env.NETSENTINEL_E2E_ORIGIN || !process.env.NETSENTINEL_E2E_PASSWORD) {
  throw new Error('请通过 deploy/browser_regression.py 启动隔离浏览器回归')
}

const origin = new URL(process.env.NETSENTINEL_E2E_ORIGIN)
if (origin.protocol !== 'http:' || origin.hostname !== '127.0.0.1' || !origin.port) {
  throw new Error('浏览器回归只允许隔离脚本提供的随机回环地址')
}

export default defineConfig({
  testDir: './e2e', testMatch: '**/*.browser.ts', workers: 1, retries: 0,
  timeout: 45_000, expect: { timeout: 10_000 },
  reporter: [['list'], ['html', { open: 'never' }]],
  use: {
    baseURL: process.env.NETSENTINEL_E2E_ORIGIN,
    viewport: { width: 1440, height: 960 }, locale: 'zh-CN', timezoneId: 'Asia/Shanghai',
    reducedMotion: 'reduce', screenshot: 'only-on-failure', trace: 'off', video: 'off',
  },
})
