import { existsSync, readdirSync } from "node:fs";
import { defineConfig } from "@lingui/cli";
import { generateMessageId } from "@lingui/message-utils/generateMessageId";
import { parse } from "svelte/compiler";

// Every folder in src/ with a locales/ folder has its own texts there, a
// .po file per language. `npm run texts` updates them from the code and
// shows how many are missing. A missing text is shown in English and never
// fails a build.
const folders = readdirSync("src").filter((dir) => existsSync(`src/${dir}/locales`));

type Node = { type?: string; start?: number; [key: string]: unknown };

/** What a text in the code says, when it is written there and nowhere else. */
function literal(node?: Node): string | undefined {
  if (node?.type === "Literal" && typeof node.value === "string") return node.value;
  if (node?.type === "TemplateLiteral" && (node.expressions as Node[]).length === 0) return (node.quasis as { value: { cooked: string } }[])[0].value.cooked;
}

// The texts are what t("…") and msg("…", "a context") are called with
// (src/workspace/language.svelte.ts).
const extractor = {
  match: (file: string) => /\.(svelte|ts)$/.test(file) && !/\.(test|d)\.ts$/.test(file),
  extract(file: string, code: string, found: (text: { id: string; message: string; context?: string; origin: [string, number] }) => void) {
    // The compiler reads TypeScript in a component, so a .ts file is shown to it as one.
    const before = file.endsWith(".svelte") ? "" : '<script lang="ts">';
    const visit = (node: unknown): void => {
      if (Array.isArray(node)) return node.forEach(visit);
      if (!node || typeof node !== "object") return;
      const { type, callee, arguments: given, start = 0 } = node as Node & { callee?: Node; arguments?: Node[] };
      const name = type === "CallExpression" && callee?.type === "Identifier" ? String(callee.name) : "";
      if (name === "t" || name === "msg") {
        const message = literal(given?.[0]);
        const context = name === "msg" ? literal(given?.[1]) : undefined;
        const line = code.slice(0, start - before.length).split("\n").length;
        if (message !== undefined) found({ id: generateMessageId(message, context), message, context, origin: [file, line] });
      }
      for (const [key, value] of Object.entries(node)) if (key !== "metadata") visit(value);
    };
    const { instance, module, fragment } = parse(before + code + (before && "</script>"), { modern: true });
    visit([module, instance, fragment]);
  },
};

export default defineConfig({
  sourceLocale: "en",
  locales: ["en", "sv"],
  fallbackLocales: { default: "en" },
  catalogs: folders.map((dir) => ({ path: `<rootDir>/src/${dir}/locales/{locale}`, include: [`src/${dir}`] })),
  extractors: [extractor],
});
