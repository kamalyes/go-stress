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
    // 本地开发直连 control 边缘（默认 8280）：控制台的所有接口都由 control 提供，
    // master 只回 gRPC，不再直接对外提供 JSON 接口
    proxy: {
      '/api': process.env.VITE_PROXY_TARGET || 'http://127.0.0.1:8280',
      '/healthz': process.env.VITE_PROXY_TARGET || 'http://127.0.0.1:8280',
      '/realtime': process.env.VITE_PROXY_TARGET || 'http://127.0.0.1:8280',
      '/runs': process.env.VITE_PROXY_TARGET || 'http://127.0.0.1:8280',
    },
  },
  build: {
    outDir: 'dist',
    emptyOutDir: true,
    target: 'es2022',
    sourcemap: false,
    chunkSizeWarningLimit: 900,
    // 产物文件名使用内容哈希（十六进制），固定命名规则，保证同内容同文件名
    rollupOptions: {
      output: {
        hashCharacters: 'hex',
        entryFileNames: 'assets/[name]-[hash].js',
        chunkFileNames: 'assets/[name]-[hash].js',
        assetFileNames: 'assets/[name]-[hash][extname]',
      },
    },
  },
})
