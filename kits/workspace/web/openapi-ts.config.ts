import { defineConfig } from "@hey-api/openapi-ts";

// `npm run api`: openapi.json (exported by `go run . openapi`) → src/client/.
// The API is served from the same origin as the app, so no base URL.
export default defineConfig({
  input: "openapi.json",
  output: { path: "src/client", clean: true },
  plugins: [{ name: "@hey-api/client-fetch", baseUrl: false }, "@hey-api/sdk", "@hey-api/typescript"],
});
