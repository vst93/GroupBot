import { defineConfig } from "vitest/config";
import react from "@vitejs/plugin-react";

const backend = "http://127.0.0.1:8080";
// The API rejects requests whose Origin host differs from the served host. The
// dev server has its own origin, so the proxy must present the backend origin
// instead of forwarding the page origin.
const apiProxy = {
  target: backend,
  changeOrigin: true,
  configure(proxy: {
    on: (
      event: "proxyReq",
      handler: (request: {
        setHeader: (name: string, value: string) => void;
      }) => void,
    ) => void;
  }) {
    proxy.on("proxyReq", (request) => request.setHeader("Origin", backend));
  },
};

export default defineConfig({
  root: "web",
  plugins: [react()],
  build: {
    outDir: "../internal/webui/dist",
    emptyOutDir: true,
    sourcemap: false,
    target: "es2022",
  },
  server: {
    port: 5173,
    proxy: {
      "/api": apiProxy,
      "/healthz": apiProxy,
    },
  },
  test: {
    // The chat suites render the whole shell several times; 5s was already
    // marginal before Markdown rendering and failed intermittently on slower
    // machines. A real hang still fails, just later.
    testTimeout: 20000,
    environment: "jsdom",
    environmentOptions: { jsdom: { url: "http://localhost/" } },
    include: ["src/**/*.test.{ts,tsx}"],
    setupFiles: ["./src/test/setup.ts"],
    restoreMocks: true,
  },
});
