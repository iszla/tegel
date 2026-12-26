# crm (kit)

Deals, follow-ups and a timeline for the customers of a small business, in the workspace at `/app`. It adds to the `customers` kit's pages and brings that kit and `workspace` with it. It was copied into this service by `tegel new --kit crm`, and is this service's own code now. Change anything; there are no updates to merge.

> [!WARNING]
> This kit is a starting point and not production ready. It is tested only by its own tests and has not been reviewed against any business's rules or laws. Read the code and test it for what you use it for before anyone relies on it.

## Where things are

| | |
|---|---|
| `internal/crm/` | Go: config and wiring (`crm.go`), stages and email templates (`stages.go`), deals and the board (`deals.go`), timeline and files (`timeline.go`), follow-ups and reminders (`followups.go`), email (`email.go`), made-up sample data (`sample.go`), reports (`reports.go`), webhooks (`webhooks.go`), what automations can wait for and do (`automations.go`), the API (`api.go`), texts (`locales/`) |
| `migrations/V<n>__crm_init.sql` | the tables, numbered after this service's migrations |
| `web/src/crm/` | the screens (Svelte): first page, follow-ups, board and list, the deal's panel, reports, settings, and what it adds to a customer's page (`Customer*.svelte`); texts (`locales/*.po`) |

## How it works

- **Deals** belong to a customer and have a value without VAT, an expected closing date and somebody responsible. A deal is open in one of the stages, won, or lost with a reason. An owner sets the stages and how likely each is to lead to a win; a stage with open deals can't be removed.
- **The board** moves deals by drag and drop, and from the deal's panel by keyboard or phone. Other people's changes show at once.
- **Follow-ups** are things to do: what, by whom, on which day. A deal or a customer can have any number. A card on the board shows the next one and how many more there are.
- **Reminders** come once for each due date, in the notifications, and by email to people who have written their address under Settings.
- **The timeline** holds notes, calls, meetings, files and sent email, and what happened to the deals. What somebody wrote can be changed or removed; what happened can't.
- **Email** is sent from a customer's page, with templates in each language. Answers go to the sender's own address: mailboxes aren't read. An email that couldn't be sent says so in the timeline and can be sent again.
- **Reports:** open deals by stage, won and lost by month, expected income (value times the stage's likelihood), and why deals are lost. Each is for one currency; amounts in different currencies are never added up.
- **Automations** (Settings, owners only) can wait for a deal that is added, moved, won, lost or opened again, and a follow-up that is added, due or done. They can add a follow-up, email a template, write a note, move a deal, change who is responsible, tag the customer and notify somebody. A template goes to the customer's own address, else to the first contact person with one, in the customer's language. Amounts are compared as they are, whatever the currency. The timeline names the automation that did something. A won or lost deal is in no stage, so a rule that waits in one stops there.
- **Personal data:** "Download everything about them" and "Erase" on the customer's page include deals, timeline, files and follow-ups.

## Trying it out

Sign in at `/app` as a user with the role `admin`, then run `go run . crm sample`. It fills the empty company with a made-up window maker's customers and a year of deals, with dates relative to today, in the company's language. In a service with several companies, name one: `go run . crm sample <tenant>`.

## Who may do what

| | owner | staff | accountant |
|---|---|---|---|
| `crm.view`: see deals, follow-ups, timeline and reports | yes | yes | |
| `crm.edit`: change them, send email | yes | yes | |
| stages, templates, webhooks (`workspace.admin`) | yes | | |

## Assistants

`tools.go` is what people's AI assistants can do: read deals, timelines, follow-ups and reports, add and move deals, write notes and plan follow-ups. They can't send email to customers.

## Configuration

| Key | Default | |
|---|---|---|
| `crm.currency` | `SEK` | of new deals, and what reports start with |
| `crm.time_zone` | `Europe/Stockholm` | decides when a day begins |
| `crm.remind_at` | `7` | the hour reminders of the day's follow-ups start |
| `crm.url` | | where the service is reached, `https://crm.example.com`, for links in email. In tenant host mode the tenant's host is used |

Email needs `modules/mail` set up (`mail.*`). In development it lands in Mailpit, http://localhost:8025.

## Webhooks

An owner adds addresses under Settings. They are signed (`modules/webhooks`) and sent after the change is saved.

| Events | |
|---|---|
| `deal.created`, `deal.updated`, `deal.moved`, `deal.won`, `deal.lost`, `deal.reopened`, `deal.deleted` | |
| `followup.created`, `followup.updated`, `followup.done`, `followup.reopened`, `followup.deleted` | |
| `activity.created` | a note, call, meeting, file or email |
| `customer.created`, `customer.updated`, `customer.archived`, `customer.restored`, `customer.erased` | |

A subscription takes names or groups (`deal.*`).
