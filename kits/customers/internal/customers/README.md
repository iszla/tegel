# customers (kit)

The companies and people a business deals with, in the workspace at `/app/customers`. Other kits, such as the CRM, build on it. It was copied into this service by `tegel new --kit customers`, or because another kit needs it, and is this service's own code now. Change anything; there are no updates to merge.

> [!WARNING]
> This kit is a starting point and not production ready. It is tested only by its own tests and has not been reviewed against any business's rules or laws. Read the code and test it for what you use it for before anyone relies on it.

## Where things are

| | |
|---|---|
| `internal/customers/` | Go: types, permissions and what other kits use (`customers.go`), storage and search (`store.go`), checks (`check.go`), own fields (`fields.go`), CSV (`csv.go`), taking out and erasing a person's data (`privacy.go`), automations (`automations.go`), the API (`api.go`), texts (`locales/`) |
| `migrations/V<n>__customers_init.sql` | the tables, numbered after this service's migrations |
| `web/src/customers/` | the screens (Svelte): list, customer page, form, import, own fields, texts (`locales/*.po`) |

## How it works

- **A customer is a company or a person.** A company has contact people. Swedish company numbers and EU VAT numbers are checked (`modules/se`); a sole trader's personal number is accepted as a company number. Numbers from other countries are kept as written.
- **Own fields** are set by an owner under Settings: text, number, date or choice, at most 50. A field keeps its type. Removing one deletes what was written in it.
- **Duplicates** are warned about, never refused: same number, email or name.
- **Two people changing the same customer:** the second is told to reload, so nobody's change is lost.
- **Archiving** hides a customer from lists and searches. Nothing is deleted.
- **Automations** can wait for a customer that is added or imported, and tag one. An import has an event of its own, so that a rule that welcomes new customers doesn't write to everybody in the file.
- **Import** reads CSV with commas, semicolons or tabs, in UTF-8 or Excel's older encoding, up to 10,000 rows. Rows with problems and duplicates are listed and left out; the rest are added together or not at all.
- **Export** opens in a spreadsheet and can be imported again. Cells a spreadsheet would run as a formula start with `'`. It holds the first contact person of each customer.

## Who may do what

| | owner | staff | accountant |
|---|---|---|---|
| `customers.view`: see and export | yes | yes | yes |
| `customers.edit`: add, change, archive, import, remove contact people | yes | yes | |
| `customers.erase`: download or erase everything about a customer | yes | | |
| own fields (`workspace.admin`) | yes | | |

## Assistants

`tools.go` is what people's AI assistants can do: find, read, add, change and archive customers, and their contacts. They can't erase. A tool in another kit that takes a customer finds it with `Named`.

## Personal data

"Download everything about them" gives a person what the service holds about them, and "Erase" deletes it, in every kit that has registered its records. A kit that must keep its records, such as invoices, can refuse, and then nothing is deleted. Text somebody wrote elsewhere that mentions the person isn't found.

## Using it from another kit

```go
x, err := cust.Get(ctx, id) // workspace.ErrNotFound, ErrForbidden

cust.Hold(customers.Records{
	Name:   "deals",
	Export: deals.about, // what you hold, for JSON
	Keep:   deals.keep,  // refuse an erasure with workspace.Refuse
	Erase:  deals.erase, // in the same transaction
})
```

Every kit that stores something about a customer must call `Hold`.

`cust.OnChange(fn)` runs `fn` in the transaction of every change to a customer, and `cust.Names(ctx, ids)` gives many names at once. `cust.In(ctx, tx, id)` reads a customer through your transaction.

Automations: records about a customer say so with `About: []string{customers.Subject}` and have `customer_id` among their values. What can be done to customers then works for them too.

In the frontend, `CustomerPick` is a field for choosing a customer. Kits add to the customers' screens with slots: `customer.actions` (buttons), `customer.main` (sections of the page), `customer.end` (what goes on and on, such as a timeline) and `customers.column` (columns of the list).
