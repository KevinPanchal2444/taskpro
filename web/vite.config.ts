import react from '@vitejs/plugin-react'
import { defineConfig } from 'vitest/config'

export default defineConfig({
  plugins: [react()],
  // Colours, typeface and symbols lie in design/, because the apps use them too.
  server: { port: 5173, strictPort: true, fs: { allow: ['..'] } },
})
