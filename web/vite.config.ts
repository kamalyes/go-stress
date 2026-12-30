import { resolve } from 'node:path'
import react from '@vitejs/plugin-react'
import tailwindcss from '@tailwindcss/vite'
import { defineConfig } from 'vite'

// 控制台由 Go 二进制在 /distributed/ 下托管，产物里的资源路径必须带该前缀
export default defineConfig({
  base: '/distributed/',
  plugins: [react(), tailwindcss()],
  resolve: {
    alias: {
      '@': resolve(__dirname, 'src'),
    },
  },
  server: {
    host: '0.0.0.0',
    port: 3100,
    // Master 提供全部业务接口和报告资源，独立 control 只代理部分 RPC。
    proxy: Object.fromEntries(
      ['/api', '/healthz', '/realtime', '/runs', '/report.css', '/report.js', '/report_actions.js']
        .map(path => [path, process.env.VITE_PROXY_TARGET || 'http://127.0.0.1:8080']),
    ),
  },
  build: {
    outDir: 'dist',
    emptyOutDir: true,
    target: 'es2022',
    sourcemap: false,
    chunkSizeWarningLimit: 900,
    // 产物文件名使用内容哈希（十六进制），固定命名规则，保证同内容同文件名
    rollupOptions: {
      input: { index: resolve(__dirname, 'index.html'), 'report-chat': resolve(__dirname, 'report-chat.html') },
      output: {
        // 简体中文也是缺词回退字典，独立缓存，其他语言按需加载。
        manualChunks: { 'zh-CN': [resolve(__dirname, 'src/lib/i18n/zh-CN.ts')] },
        hashCharacters: 'hex',
        entryFileNames: 'assets/[name]-[hash].js',
        chunkFileNames: 'assets/[name]-[hash].js',
        assetFileNames: 'assets/[name]-[hash][extname]',
      },
    },
  },
})
