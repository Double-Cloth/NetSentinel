import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'

// 固定已有纪元和边界夹具的时区，跨时区用例单独切换。
if (process.env.VITEST) process.env.TZ = 'UTC'

export default defineConfig({
  plugins: [
    react(),
    {
      // 滚动条测量及弹窗锁屏未读取 ConfigProvider.csp。只为这两个调用补传入口的样式随机数。
      name: 'netsentinel-scroll-style-nonce',
      apply: 'build',
      transform(code, id) {
        const file = id.replaceAll('\\', '/')
        const key = file.endsWith('/@rc-component/util/es/getScrollBarSize.js') ? 'randomId'
          : file.endsWith('/@rc-component/portal/es/useScrollLocker.js') ? 'id' : null
        if (!key) return
        const call = '`, ' + key + ');'
        if (!code.includes(call)) this.error('请重新核对滚动样式的 CSP 兼容处理')
        return code.replace(call, '`, ' + key + ", { csp: { nonce: document.querySelector('meta[name=style-nonce]')?.content } });")
      },
    },
  ],
  build: {
    // Nginx 只允许同源字体，小于 4 KiB 的中文分片也须保留为独立文件。
    assetsInlineLimit: 0,
    rolldownOptions: {
      output: {
        codeSplitting: {
          includeDependenciesRecursively: false,
          groups: [
            { name: 'react', test: /node_modules[\\/](react|react-dom|scheduler)[\\/]/ },
          ],
        },
      },
    },
  },
  server: {
    port: 5173,
    strictPort: true,
    proxy: {
      '/api': { target: 'http://127.0.0.1:8080', changeOrigin: false },
    },
  },
})
