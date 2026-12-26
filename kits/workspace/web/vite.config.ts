import { lingui } from "@lingui/vite-plugin";
import { svelte } from "@sveltejs/vite-plugin-svelte";
import { defineConfig } from "vitest/config";

// Dev: run the Go app with TEGEL_SPA_DEV_PROXY=http://localhost:5173 and open
// http://localhost:8080. The app serves /api itself and proxies everything
// else (including HMR) to Vite, so dev and prod use the same origin.
export default defineConfig(({ mode }) => ({
  // lingui compiles the texts in .po files.
  plugins: [svelte({ configFile: false }), lingui()],
  build: { outDir: "dist", emptyOutDir: true },
  // Without "browser", tests would get Svelte's build for servers.
  resolve: mode === "test" ? { conditions: ["browser"] } : {},
  test: { environment: "jsdom", globals: true, setupFiles: ["src/test-setup.ts"] },
}));
