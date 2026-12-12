import { i18n } from "@lingui/core";
import { compileMessage } from "@lingui/message-utils/compileMessage";
import type { Area } from "./area";

// The .po files are compiled when the app is built. A text that isn't in
// them is compiled when it is shown.
i18n.setMessagesCompiler(compileMessage);

// Languages the workspace has texts in. Add one here, in lingui.config.ts
// and on the server (locales/<language>.yaml).
const languages = ["en", "sv"];

// browserLanguage is what to show before anybody has signed in.
export function browserLanguage(): string {
  for (const l of navigator.languages) {
    const short = l.split("-")[0];
    if (languages.includes(short)) return short;
  }
  return "en";
}

// showLanguage loads the texts of the workspace and its areas, then
// switches. Texts that can't be loaded are shown in English.
export async function showLanguage(lang: string, areas: Area[]): Promise<void> {
  const known = languages.includes(lang) ? lang : "en";
  const own = { messages: (l: string) => import(`./locales/${l}.po`) } satisfies Partial<Area>;
  const loaded = await Promise.all(
    [own, ...areas].map((a) => a.messages(known).catch(() => a.messages("en")).catch(() => ({ messages: {} }))),
  );
  i18n.load(known, Object.assign({}, ...loaded.map((l) => l.messages)));
  i18n.activate(known);
  document.documentElement.lang = known;
}

// A language is written in itself, so its readers recognise it.
export const languageName = (l: string): string => {
  const name = new Intl.DisplayNames([l], { type: "language" }).of(l) ?? l;
  return name[0].toUpperCase() + name.slice(1);
};
