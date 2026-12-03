import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

// Dev: run the Go app with TEGEL_SPA_DEV_PROXY=http://localhost:5173 and open
// http://localhost:8080. The app serves /api itself and proxies everything
// else (including HMR) to Vite, so dev and prod use the same origin.
export default defineConfig({
  plugins: [react()],
  build: { outDir: "dist", emptyOutDir: true },
});
