import react from '@vitejs/plugin-react'
import { defineConfig } from 'vite'

const gatewayProxy = process.env.E2E_GATEWAY_PROXY || 'http://localhost:8080'

// https://vite.dev/config/
export default defineConfig({
  plugins: [react()],
  server: {
    proxy: {
      '/v1': gatewayProxy,
      '/healthz': gatewayProxy,
    },
  },
})
