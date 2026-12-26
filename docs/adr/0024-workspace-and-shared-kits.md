# 0024 — The workspace, and kits that require kits

**Status:** accepted · 2026-12-12

**Amended 2026-12-27 (ADR-0032):** the screens are Svelte, and areas are listed in `main.ts`.

Each kit has had its own area, navigation and sign-in. A business that uses several (customers, invoices, books) expects one program. Several kits also need the same records: without a shared place, every customer exists twice.

## Decision

- **`workspace` is a small kit** with what every signed-in screen shares: the frame, menu, search, language, company switcher and settings. A kit adds menu items, pages, a search source and settings sections, listed in the service's `App.tsx`. Nothing is discovered at runtime (ADR-0002).
- **`customers` is a small kit** for companies, people and their contact details. It is a kit and not a module, because these records are what clients change most. Other kits use it through a Go interface.
- What has one right answer, such as checking a company number, is a module.
- **Both hold only what two kits need.** Anything else belongs to the kit that needs it.
- **A kit's folder stays a complete service.** Go's `internal/` can't be imported across modules, so `task kits:sync` copies the required kits' files into it, and a test fails when they differ. The kit's own directory is the source; the copy is never edited.
- **The CLI adds a required kit once**, from that kit's own files, also when several kits require it. A service that already has it keeps its own version.

## Considered

- **Shared code as modules:** customer fields and the frame are exactly what clients change.
- **Each kit with its own customers, kept in sync:** two truths, and somebody has to decide which wins.
- **The CRM as the shared place:** invoicing would bring a sales pipeline nobody asked for.
- **Kits importing each other's packages across modules:** they would have to leave `internal/`, and the import rewrite would depend on where a package came from.
