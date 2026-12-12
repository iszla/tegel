# 0025 — Automations: when, if, after, then

**Status:** accepted · 2026-12-12

Owners of small businesses want the program to do routine things: remind about a quote that nobody answered, tell somebody when a large deal is won. Written into each kit, that becomes a pile of switches. The tracker needs the same.

## Decision

A new module, `modules/automations`: rules made in a form, on the durable `jobs` queue.

- **A rule** belongs to a tenant: one event, conditions that must all match, an optional wait, and up to ten actions in order. No formula language.
- **Kits register** what there is: subjects with fields ("deal": value, stage), events on a subject, and actions. A rule can use the event of one kit and the action of another. The module checks rules against this and has no screens or texts of its own.
- **`Raise(ctx, tx, event)`** runs in the transaction of the change, like `webhooks.Emit`. What is rolled back starts nothing.
- **Conditions are checked when it happens, and again after a wait,** against the values at that time. "Moved to Quote sent, wait 7 days" does nothing when the quote was answered meanwhile.
- **The same event on the same record restarts the wait** of that rule. A deal that is moved back and forth gets one reminder.
- **A waiting run follows the rule as it is when its time comes.** A rule that is paused, deleted or given another event ends its waiting runs.
- **Rights:** a rule runs as the person who saved it last, with the rights they have at that moment. Somebody who leaves takes their rules' rights along; the run log says so.
- **Loops:** what an action causes carries the rules that led to it. A rule never runs again in its own chain, and a chain is at most five rules long.
- **A limit per hour** pauses a rule that runs away, for example on an import of ten thousand customers.
- **Every run is logged:** done, waiting, skipped, failed or stopped, and why. Each action is done at least once: after a crash in the middle of an action, that action is repeated.

## Considered

- **A workflow library or n8n:** they solve long processes with code, and n8n's licence doesn't allow building it in. Clients can connect their own through webhooks.
- **Rules on top of webhooks:** a rule needs current values, an actor and an order of steps; a delivery has none of them.
- **CEL or another expression language:** the people who make the rules don't write expressions. It can be added as one more condition.
- **A user of its own for automations:** it needs rights in every kit, and then anybody who can make a rule can do anything.
- **Actions in one transaction with the log:** kits' own functions open their own, and an email can't be taken back.
