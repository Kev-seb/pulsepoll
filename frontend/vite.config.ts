import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'

// In development the Go API runs on :8080 and Vite proxies /api to it, so the
// browser sees a single origin, exactly like production (where Go serves the
// built files itself).
export default defineConfig({
  plugins: [react()],
  server: {
    port: 5173,
    proxy: {
      '/api': { target: 'http://localhost:8080', changeOrigin: false },
    },
  },
})
