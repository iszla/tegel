import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import { lingui } from "@lingui/vite-plugin";

// Dev: run the Go app with TEGEL_SPA_DEV_PROXY=http://localhost:5173 and open
// http://localhost:8080. The app serves /api itself and proxies everything
// else (including HMR) to Vite, so dev and prod use the same origin.
export default defineConfig({
  plugins: [
    react(),
    // Keeps the English text next to each text's id, also in a build, so a
    // text nobody has translated or extracted yet shows in English.
    lingui({ macroTransform: { macro: { descriptorFields: "message" } } }),
  ],
  build: { outDir: "dist", emptyOutDir: true },
});
