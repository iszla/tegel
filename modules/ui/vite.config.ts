import { svelte } from '@sveltejs/vite-plugin-svelte'
import { defineConfig } from 'vitest/config'

export default defineConfig(({ mode }) => ({
  root: mode === 'test' ? undefined : 'demo',
  plugins: [svelte({ configFile: false })],
  // Vitest runs in Node, where svelte would be its server version.
  resolve: mode === 'test' ? { conditions: ['browser'] } : undefined,
  build: { outDir: '../dist', emptyOutDir: true, cssTarget: ['chrome123', 'firefox121', 'safari17.5'], // or light-dark() is rewritten in tegel.css but not in the themes, which are loaded as text
    rolldownOptions: { input: ['demo/index.html', 'demo/shell.html'] } },
  test: { environment: 'jsdom', globals: true, setupFiles: ['tests/setup.ts'], include: ['tests/**/*.test.ts'], css: false },
}))
