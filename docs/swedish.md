# Swedish texts

How the Swedish texts of the kits are written. They live in
`kits/<kit>/web/src/<kit>/locales/sv.po` (the web app) and
`kits/<kit>/internal/<kit>/locales/sv.yaml` (refusals, emails, PDFs and names
the server makes). Change them in the kit they belong to, then run
`task kits:sync`.

## How to write

- Write what a Swede would write on that button or page, not a translation.
  Look at the screen first; the English text is only a hint of what it says.
- A word is right if people in that line of work say it. Accountants say
  *verifikation*, product teams say *roadmap*.
- The person using the app is *du*. The company is *ni*, *ert*. Letters and
  invoices to customers avoid both where they can, so that they fit a person
  as well as a company.
- Buttons are a verb without an article: *Skapa faktura*, *Lägg till rad*.
- Two parts of a sentence are never glued together from labels. When one
  English text needs two Swedish ones, give it a context
  (`<Trans context="an invoice">Late</Trans>`).
- Refusals say what is wrong and, if it isn't obvious, what to do:
  *Bankgironumret stämmer inte. Kontrollera siffrorna.*
- A service merges the texts of all its kits, so the same English text with the
  same context must have the same Swedish in every kit. `TestKitTextsAgree` in
  `cmd/tegel` checks it.
- *än*, not *ännu*. *mejl* in running text, *E-post* as the name of a field.
- Quotation marks are ”…”. A range has an en dash: *1–30 dagar*.

## Words

### Everywhere

| English | Swedish | Not |
|---|---|---|
| Settings | Inställningar | |
| Edit | Redigera | Ändra |
| Notification | Notis | Avisering |
| User, member of the company | Användare | Medlem |
| Accountant (role) | Ekonom | Revisor |
| Responsible, owner | Ansvarig | Ägare |
| Restore, bring back | Återställ | Ta tillbaka |
| Summary row in a table | Summa | Total |
| How (a letter is sent) | Leveranssätt | Hur |
| Nothing found | Inga … matchar sökningen | |

### Tracker

English stays where teams use it: *Roadmap, Backlog, Board, Epic, Burn-up,
Throughput, Cycle time, Lead time, Scope, Webhook (several: Webhooks), API-token,
Sprint*.

| English | Swedish | Not |
|---|---|---|
| Task, subtask | Uppgift, deluppgift | Ärende |
| Parent | Ligger under | Förälder |
| Estimate | Estimat | Uppskattning |
| Progress | Framdrift | Förlopp |
| Assign | Tilldela | Ge till |
| Title | Titel | Rubrik |
| Not started, under way, held up, finished (kinds of status) | Ej påbörjad, Pågående, Väntar, Avslutad | |
| To do, In progress, Blocked, Done (the statuses) | Att göra, Pågår, Blockerad, Klar | |

### Customers and CRM

| English | Swedish | Not |
|---|---|---|
| Deal | Affär | |
| Board of open deals | Pipeline | Tavla |
| Stage | Säljfas | Steg |
| Follow-up | Uppföljning | |
| Who (a follow-up or deal) | Ansvarig | Vem |
| Expected to close | Beräknat avslut | |
