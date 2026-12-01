import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'

// https://vite.dev/config/
export default defineConfig({
  plugins: [vue()],
  build: {
    // 构建产物直接输出到后端 embed 目录（go:embed all:web/dist）
    outDir: '../cmd/cfst-web/web/dist',
    emptyOutDir: true,
  },
  server: {
    port: 5173,
    proxy: {
      // 开发时把 API 和 WebSocket 代理到后端
      '/api': {
        target: 'http://localhost:8080',
        changeOrigin: true,
      },
      '/ws': {
        target: 'ws://localhost:8080',
        ws: true,
      },
    },
  },
})
