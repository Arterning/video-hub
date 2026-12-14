import { resolve } from "node:path"
import tailwindcss from "@tailwindcss/vite"
import react from "@vitejs/plugin-react"
import { defineConfig, loadEnv } from "vite"

export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, process.cwd(), "")

  return {
    base: "/",
    plugins: [react(), tailwindcss()],
    server: {
      proxy: {
        "/api": {
          target: env.GO_QUICK_API_URL || "http://127.0.0.1:34115",
          changeOrigin: false,
        },
      },
    },
    resolve: {
      alias: {
        "@": resolve(import.meta.dirname, "./src"),
      },
    },
  }
})
