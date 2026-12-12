import { existsSync, readdirSync } from "node:fs";
import { defineConfig } from "@lingui/cli";

// Every folder in src/ with a locales/ folder has its own texts there, a
// .po file per language. `npm run texts` updates them from the code and
// shows how many are missing. A missing text is shown in English and never
// fails a build.
const folders = readdirSync("src").filter((dir) => existsSync(`src/${dir}/locales`));

export default defineConfig({
  sourceLocale: "en",
  locales: ["en", "sv"],
  fallbackLocales: { default: "en" },
  catalogs: folders.map((dir) => ({ path: `<rootDir>/src/${dir}/locales/{locale}`, include: [`src/${dir}`] })),
});
