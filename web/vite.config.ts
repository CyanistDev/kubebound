import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

// During `npm run dev`, API calls go to a locally running KubeBound server.
export default defineConfig({
  plugins: [react()],
  server: { proxy: { "/api": "http://localhost:8080" } },
  // assetsInlineLimit 0: fonts stay files (the CSP blocks data: URLs).
  build: { outDir: "dist", emptyOutDir: true, assetsInlineLimit: 0 },
});
