const en = {
  close: 'Close', cancel: 'Cancel', save: 'Save', saving: 'Saving…', undo: 'Undo changes', ok: 'OK',
  copy: 'Copy', copied: 'Copied', copyFailed: 'Couldn’t copy. Select the text and copy it yourself.',
  clear: 'Clear', dismiss: 'Dismiss', notifications: 'Notifications', loading: 'Loading…', retry: 'Try again',
  optional: 'optional', notANumber: 'Write a number.', remove: (name: string) => `Remove ${name}`,
  previous: 'Previous', next: 'Next', range: (from: string, to: string, total: string) => `${from} to ${to} of ${total}`,
  noMatches: 'No matches', results: 'Results', searchFailed: 'The search didn’t work. Try again.',
  sortBy: 'Sort by', columns: 'Columns', select: (name: string) => `Select ${name}`, selectAll: 'Select all', details: (name: string) => `Details of ${name}`, nothing: 'Nothing here yet',
  selected: (n: string) => `${n} selected`, clearSelection: 'Clear selection', actions: 'Actions for the selected',
  menu: 'Menu', navigation: 'Main', skip: 'Skip to content', signOut: 'Sign out', theme: 'Theme', light: 'Light', dark: 'Dark', system: 'System',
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
}
export type Words = typeof en

const sv: Words = {
  close: 'Stäng', cancel: 'Avbryt', save: 'Spara', saving: 'Sparar…', undo: 'Ångra ändringarna', ok: 'OK',
  copy: 'Kopiera', copied: 'Kopierat', copyFailed: 'Det gick inte att kopiera. Markera texten och kopiera den själv.',
  clear: 'Rensa', dismiss: 'Ta bort meddelandet', notifications: 'Meddelanden', loading: 'Hämtar…', retry: 'Försök igen',
  optional: 'valfritt', notANumber: 'Skriv ett tal.', remove: (name) => `Ta bort ${name}`,
  previous: 'Föregående', next: 'Nästa', range: (from, to, total) => `${from} till ${to} av ${total}`,
  noMatches: 'Inga träffar', results: 'Träffar', searchFailed: 'Sökningen fungerade inte. Försök igen.',
  sortBy: 'Sortera efter', columns: 'Kolumner', select: (name) => `Markera ${name}`, selectAll: 'Markera alla', details: (name) => `Detaljer om ${name}`, nothing: 'Inget här än',
  selected: (n) => `${n} markerade`, clearSelection: 'Avmarkera', actions: 'Åtgärder för de markerade',
  menu: 'Meny', navigation: 'Huvudmeny', skip: 'Hoppa till innehållet', signOut: 'Logga ut', theme: 'Tema', light: 'Ljust', dark: 'Mörkt', system: 'Systemets',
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
