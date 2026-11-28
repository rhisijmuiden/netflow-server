import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'
import tailwindcss from '@tailwindcss/vite'

// The build lands in internal/web/dist and is embedded in the Go binary.
export default defineConfig({
  plugins: [react(), tailwindcss()],
  build: { outDir: '../internal/web/dist', emptyOutDir: true, chunkSizeWarningLimit: 1500 },
  server: { proxy: { '/api': 'http://127.0.0.1:8080' } },
})
