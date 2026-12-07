import { defineConfig } from "vite";

// The production build lands in ../web/dist, which the Go binary embeds
// with //go:embed. `npm run dev` proxies /api to a locally running server.
export default defineConfig({
  build: {
    outDir: "../web/dist",
    emptyOutDir: true,
    target: "es2022",
  },
  server: {
    proxy: { "/api": "http://localhost:8080" },
  },
});
