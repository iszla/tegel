// From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:b6cbdedfee660e56250bda45931efbf54a1548ee2df5b86ed1decf0e9e3ee40f
const en = {
  close: 'Close', cancel: 'Cancel', save: 'Save', saving: 'Saving…', undo: 'Undo changes', ok: 'OK',
  copy: 'Copy', copied: 'Copied', copyFailed: 'Couldn’t copy. Select the text and copy it yourself.',
  clear: 'Clear', dismiss: 'Dismiss', notifications: 'Notifications', loading: 'Loading…', retry: 'Try again',
  optional: 'optional', notANumber: 'Write a number.', remove: (name: string) => `Remove ${name}`,
  previous: 'Previous', next: 'Next', range: (from: string, to: string, total: string) => `${from} to ${to} of ${total}`,
  noMatches: 'No matches', results: 'Results', searchFailed: 'The search didn’t work. Try again.',
  sortBy: 'Sort by', columns: 'Columns', reset: 'Reset', select: (name: string) => `Select ${name}`, selectAll: 'Select all', loadToSelect: 'Load all rows to select them all', sideways: 'Scroll the table sideways', details: (name: string) => `Details of ${name}`, nothing: 'Nothing here yet',
  selected: (n: string) => `${n} selected`, clearSelection: 'Clear selection', actions: 'Actions for the selected',
  menu: 'Menu', dock: 'Pages', navigation: 'Main', skip: 'Skip to content', version: (version: string) => `Version ${version}`, signOut: 'Sign out', theme: 'Theme', light: 'Light', dark: 'Dark', system: 'System',
  search: 'Search', showTable: 'Show as table', showChart: 'Show as chart', legend: 'Legend',
  week: (n: number, year: number) => `Week ${n}, ${year}`, today: 'Today', thisWeek: 'This week', thisMonth: 'This month', thisYear: 'This year',
  move: (name: string) => `Move ${name}`,
  moveHelp: 'Press Space or Enter to pick it up, the arrow keys to move it, Space or Enter to put it down, and Escape to put it back.',
  pickedUp: (name: string, at: number, of: number) => `Picked up ${name}, place ${at} of ${of}.`,
  movedTo: (name: string, at: number, of: number) => `${name} is at place ${at} of ${of}.`,
  putDown: (name: string, at: number, of: number) => `Put ${name} at place ${at} of ${of}.`,
  putBack: (name: string, at: number, of: number) => `${name} is back at place ${at} of ${of}.`,
  dropFile: 'Drop a file here', dropFiles: 'Drop files here', chooseFile: 'Choose a file', chooseFiles: 'Choose files',
  wrongType: (name: string) => `${name} is not a type of file that can be used here.`,
  tooLarge: (name: string, max: string) => `${name} is larger than ${max}.`, oneFile: 'Only one file at a time.',
  unsaved: 'You have changes that aren’t saved.',
  folder: 'Folder', filterFolders: 'Filter these folders', noFolders: 'There are no folders in here.', noFolderLike: (text: string) => `No folder here matches “${text}”.`,
  choose: (name: string) => `Choose ${name}`, openToChoose: 'Open a folder to choose it',
  signIn: 'Sign in', signInWith: (name: string) => `Sign in with ${name}`, or: 'or', username: 'Username', password: 'Password', createAccount: 'Create account',
  passwordLength: (least: number) => `At least ${least} characters.`,
  wrongSignIn: 'Wrong username or password.', tooManyTries: 'Too many tries. Wait a moment and try again.',
  signInFailed: (status: number) => `Signing in didn’t work (${status}). Try again.`, unreachable: 'The server can’t be reached. Try again.',
  inbox: 'Notifications', unread: (n: string) => `Notifications, ${n} unread`, readAll: 'Mark all as read', noNotes: 'Nothing yet.', new: 'new',
  noPage: 'There is no page at this address', toStart: 'Go to the start page', pageFailed: 'This page could not be loaded.',
}
export type Words = typeof en

const sv: Words = {
  close: 'Stäng', cancel: 'Avbryt', save: 'Spara', saving: 'Sparar…', undo: 'Ångra ändringarna', ok: 'OK',
  copy: 'Kopiera', copied: 'Kopierat', copyFailed: 'Det gick inte att kopiera. Markera texten och kopiera den själv.',
  clear: 'Rensa', dismiss: 'Ta bort meddelandet', notifications: 'Meddelanden', loading: 'Hämtar…', retry: 'Försök igen',
  optional: 'valfritt', notANumber: 'Skriv ett tal.', remove: (name) => `Ta bort ${name}`,
  previous: 'Föregående', next: 'Nästa', range: (from, to, total) => `${from} till ${to} av ${total}`,
  noMatches: 'Inga träffar', results: 'Träffar', searchFailed: 'Sökningen fungerade inte. Försök igen.',
  sortBy: 'Sortera efter', columns: 'Kolumner', reset: 'Återställ', select: (name) => `Markera ${name}`, selectAll: 'Markera alla', loadToSelect: 'Hämta alla rader för att markera alla', sideways: 'Rulla tabellen i sidled', details: (name) => `Detaljer om ${name}`, nothing: 'Inget här än',
  selected: (n) => `${n} markerade`, clearSelection: 'Avmarkera', actions: 'Åtgärder för de markerade',
  menu: 'Meny', dock: 'Sidor', navigation: 'Huvudmeny', skip: 'Hoppa till innehållet', version: (version) => `Version ${version}`, signOut: 'Logga ut', theme: 'Tema', light: 'Ljust', dark: 'Mörkt', system: 'Systemets',
  search: 'Sök', showTable: 'Visa som tabell', showChart: 'Visa som diagram', legend: 'Förklaring',
  week: (n, year) => `Vecka ${n}, ${year}`, today: 'I dag', thisWeek: 'Den här veckan', thisMonth: 'Den här månaden', thisYear: 'Det här året',
  move: (name) => `Flytta ${name}`,
  moveHelp: 'Tryck på mellanslag eller Enter för att ta upp raden, piltangenterna för att flytta den, mellanslag eller Enter för att lägga ner den och Escape för att lägga tillbaka den.',
  pickedUp: (name, at, of) => `Tog upp ${name}, plats ${at} av ${of}.`,
  movedTo: (name, at, of) => `${name} är på plats ${at} av ${of}.`,
  putDown: (name, at, of) => `La ${name} på plats ${at} av ${of}.`,
  putBack: (name, at, of) => `${name} är tillbaka på plats ${at} av ${of}.`,
  dropFile: 'Släpp en fil här', dropFiles: 'Släpp filer här', chooseFile: 'Välj en fil', chooseFiles: 'Välj filer',
  wrongType: (name) => `${name} är inte en filtyp som går att använda här.`,
  tooLarge: (name, max) => `${name} är större än ${max}.`, oneFile: 'Bara en fil åt gången.',
  unsaved: 'Du har ändringar som inte är sparade.',
  folder: 'Mapp', filterFolders: 'Filtrera mapparna', noFolders: 'Det finns inga mappar här.', noFolderLike: (text) => `Ingen mapp här matchar ”${text}”.`,
  choose: (name) => `Välj ${name}`, openToChoose: 'Öppna en mapp för att välja den',
  signIn: 'Logga in', signInWith: (name) => `Logga in med ${name}`, or: 'eller', username: 'Användarnamn', password: 'Lösenord', createAccount: 'Skapa konto',
  passwordLength: (least) => `Minst ${least} tecken.`,
  wrongSignIn: 'Fel användarnamn eller lösenord.', tooManyTries: 'För många försök. Vänta en stund och försök igen.',
  signInFailed: (status) => `Det gick inte att logga in (${status}). Försök igen.`, unreachable: 'Servern går inte att nå. Försök igen.',
  inbox: 'Notiser', unread: (n) => `Notiser, ${n} olästa`, readAll: 'Markera alla som lästa', noNotes: 'Inga notiser än.', new: 'ny',
  noPage: 'Det finns ingen sida på den här adressen', toStart: 'Gå till startsidan', pageFailed: 'Sidan gick inte att hämta.',
}

/**
 * The components' own words, in the language of the page: <html lang>.
 * English for a language they don't have.
 */
class Language {
  /** The page's language, for Intl. */
  locale = $state(document.documentElement.lang || 'en')
  #own = $state.raw<Partial<Words>>({})
  t: Words = $derived({ ...(this.locale.split('-')[0] === 'sv' ? sv : en), ...this.#own })

  constructor() {
    new MutationObserver(() => { this.locale = document.documentElement.lang || 'en' })
      .observe(document.documentElement, { attributes: true, attributeFilter: ['lang'] })
  }

  /** Puts a service's words in place of the components' own. */
  replace(words: Partial<Words>) { this.#own = words }

  number = (value: number, options?: Intl.NumberFormatOptions) => new Intl.NumberFormat(this.locale, options).format(value)
}

export const language = new Language()
