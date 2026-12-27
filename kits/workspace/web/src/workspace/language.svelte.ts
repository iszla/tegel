import { setupI18n, type Messages } from "@lingui/core";
import { compileMessage } from "@lingui/message-utils/compileMessage";
import { generateMessageId } from "@lingui/message-utils/generateMessageId";

// The texts of the workspace and its areas. The code has them in English,
// and locales/*.po in other languages. In a component:
//
//	{t("Hello, {name}", { name })}
//	{t("{n, plural, one {# day} other {# days}}", { n })}
//
// They are shown anew when the language changes. `npm run texts` finds them,
// so a text has to be written out in the call.

/** A text to translate where it is shown, such as the label of a menu item. */
export type Text = { message: string; context?: string };
/** Texts of a language, as a .po file has them. */
export type Texts = { messages: Messages };
type Values = Record<string, string | number>;

/** Languages there are texts in. Add one here, in lingui.config.ts and on the server (locales/<language>.yaml). */
const languages = ["en", "sv"];

const i18n = setupI18n();
// The .po files are compiled when the app is built. A text that isn't in
// them is compiled when it is shown.
i18n.setMessagesCompiler(compileMessage);
i18n.loadAndActivate({ locale: "en", messages: {} });

let shown = $state.raw({ locale: "en" });
/** The language of the page: "sv". */
export const locale = () => shown.locale;

const ids = new Map<string, string>();
function translate({ message, context }: Text, values?: Values): string {
  void shown; // so that what shows it is updated with the language
  const key = `${context ?? ""}\n${message}`;
  const id = ids.get(key) ?? generateMessageId(message, context);
  ids.set(key, id);
  return i18n._(id, values, { message });
}

/** The text in the reader's language. */
export const t = (text: string | Text, values?: Values) => translate(typeof text === "string" ? { message: text } : text, values);
/** A text for t to translate later. context is for a word that means different things: msg("Due", "a task"). */
export const msg = (message: string, context?: string): Text => ({ message, context });

/** What to show before anybody has signed in. */
export const browserLanguage = () => navigator.languages.map((l) => l.split("-")[0]).find((l) => languages.includes(l)) ?? "en";

/** Loads the texts of `parts`, then switches. Texts that can't be loaded are shown in English. */
export async function showLanguage(lang: string, parts: ((lang: string) => Promise<Texts>)[]) {
  const known = languages.includes(lang) ? lang : "en";
  const loaded = await Promise.all(parts.map((texts) => texts(known).catch(() => texts("en")).catch((): Texts => ({ messages: {} }))));
  i18n.loadAndActivate({ locale: known, messages: Object.assign({}, ...loaded.map((l) => l.messages)) });
  shown = { locale: known };
  // Also the language of tegel's components.
  document.documentElement.lang = known;
}

/** A language is written in itself, so its readers recognise it. */
export function languageName(lang: string): string {
  const name = new Intl.DisplayNames([lang], { type: "language" }).of(lang) ?? lang;
  return name[0].toUpperCase() + name.slice(1);
}
