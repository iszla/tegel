# automations

Rules that people make in a form (ADR-0025): **when** something happens, **if** conditions match, **after** a while, **then** do things. Your code registers what can happen and what can be done. The module checks the rules, runs them from the durable `jobs` queue and logs every run.

```go
j := jobs.New(app, jobs.WithStore(jobs.NewSQLStore(db)), jobs.WithTenant(tenant.Lookup, tenant.With))
rules := automations.New(app, db, j, az)

rules.Register(automations.Kit{
    Subjects: []automations.Subject{{
        ID: "deal", Label: "Deal",
        Fields: []automations.Field{
            {ID: "name", Label: "Name", Kind: automations.Text},
            {ID: "value", Label: "Value", Kind: automations.Money},
            {ID: "owner", Label: "Responsible", Kind: automations.Person},
        },
        Load: loadDeal, // the values now; nil when the deal is gone
    }},
    Events: []automations.EventType{{ID: "deal.won", Label: "Deal won", Subject: "deal", Perm: "crm.view"}},
    Actions: []automations.ActionType{{
        ID: "followup.add", Label: "Add a follow-up", Subjects: []string{"deal"},
        Params: []automations.Field{
            {ID: "what", Label: "What", Kind: automations.Text, Required: true},
            {ID: "person", Label: "Who", Kind: automations.Person},
        },
        Run: addFollowUp,
    }},
})

// Inside the transaction that makes the change:
err = rules.Raise(ctx, tx, automations.Event{Type: "deal.won", Record: id, Scope: authz.All, Values: values})

// What somebody made in the form. Who may do this is your API's question:
rule, err := rules.Save(ctx, automations.Rule{
    Name: "Thank them", Event: "deal.won", Enabled: true, Wait: 24 * time.Hour,
    Conditions: []automations.Condition{{Field: "value", Op: automations.Over, Value: "1000000"}},
    Actions:    []automations.Action{{Type: "followup.add", Params: map[string]string{"what": "Thank them for {name}", "person": "{owner}"}}},
}, userID)
```

There is no HTTP API and no text for users here: `Catalog` has what a form needs, and labels are passed on as they are. The `workspace` kit has the screens.

## How it works

- **Raise** finds the tenant's enabled rules for the event in the caller's transaction, checks their conditions against `Values`, and writes a run and a queue item. A rolled-back change starts nothing. It reads through `tx` only, so hand it the values, or `Fill`, which reads them through `tx` only when a rule waits for the event; never query the pool while `tx` is open.
- **Conditions** must all match: `is`, `is_not`, `over`, `under`, `contains`, `empty` and `not_empty`, as far as they suit the kind of field (`Kind.Ops`). Texts are compared without regard to capitals. Over and under on a date mean after and before. For a field with several values, such as tags, `is` means "one of them is".
- **After a wait** the conditions are checked again against the record as it is then. "Moved to Quote sent, 7 days, remind me" does nothing if the deal has moved on. The same event on the same record starts the wait over.
- **Waiting runs follow the rule as it is.** Changed actions apply to them; pausing or deleting the rule, or giving it another event, ends them. `Switch` turns a rule on and off; off works even if the rule is no longer valid.
- **Rights:** a rule runs as the user who saved it last. They need the event type's permission on the event's scope, when it happens and when the run starts, and `Run` has them as the principal in ctx. **An action must check what the person may do, just as your API does.** Scopes such as `project:<id>` keep a rule to what its owner can see.
- **Texts** can hold `{field}`, and a parameter of another kind can be a field of the same kind (`{owner}`). `Load` can return `Shown{500000, "5 000 kr"}` for a value that reads differently in a text. Values are put in as they are: an action that makes HTML must escape them.
- **Records about others:** with `About: []string{"customer"}` on the subject "deal", and `customer_id` among its values, actions for customers work for deals. They find the customer with `c.ID("customer")`.
- **Loops:** pass `ctx` on from `Run` to whatever raises events. A rule that has led to an event doesn't run for it again, and at most 5 rules set each other off in a row. `FromContext` gives the rule at work, for your own log.
- **Failures:** an action that returns `Refuse(err)` fails the run at once, and the log shows `err`'s text, so write it for the user. Anything else is tried 8 times over about an hour; the log then only says that it failed, and the service's log says why. Finished actions aren't repeated, but one that was interrupted is: `Call.Key` is the same then. `OnProblem` is told, in a transaction, about failed runs and rules paused by the limit.
- **Limits:** 100 rules per tenant, 20 conditions, 10 actions, 366 days' wait. A rule that runs more than `max_per_hour` is paused. Saving it as enabled starts the count over.
- **Log:** `Runs` lists runs, each with its status, reason and the types of actions it did; `Latest` has each rule's last one. The log has record ids, but no names. `Call(ctx, key)` gives an action's filled-in parameters again, as the record is now and as the reader may see it: a notification needs no copy of its text.

Tables `tegel_automation_rules` and `tegel_automation_runs` come from `automations.Migrations`, which `tegel` copies into the service's `migrations/`; the module checks them at start. SQL runs on SQLite and Postgres.

## Configuration (`automations` section)

| Key | Default | |
|---|---|---|
| `max_per_hour` | `500` | how often one rule may run before it is paused |
| `retention` | `2160h` (90 days) | how long runs are kept in the log |
| `concurrency` | `2` | runs at once per instance |

`automations.WithQueueOptions(...)` adds `jobs` queue options, such as `jobs.Backoff` or `jobs.PollInterval`.

Errors: `*InvalidError` (which part of a rule is wrong, for a form), `ErrChanged` (somebody else saved it meanwhile), `ErrNotFound`.
