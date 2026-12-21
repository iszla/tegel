# 0029 — Guests: people without an account, inside one thing they were invited to

**Status:** accepted · 2026-12-18

Until now, everyone in a tegel service has an account: a user in `auth/local` or a person from the OIDC provider, a member of the tenant. The retro kit (ADR-0030) needs people who only got a link: a consultant in one retrospective, someone from another team. They must be able to take part fully, live, and reach nothing else.

## Decision

- **A guest is a session principal for one resource.** Opening a link with an unguessable token (at least 128 bits; the resource keeps its hash to find it, and the token sealed by `keyring` so its owner can show the link again) and giving a display name logs the browser in as `guest:<random id>`, with the tenant and the resource in the principal (`Principal.Guest`, for example `{acme, retro:<id>}`). No roles. `auth.NewGuest` makes it and `auth.Login` keeps it in the session, so nothing new is needed there.
- **A guest is nobody outside its resource.** `Require` refuses guests with 403 everywhere, unless the route lets them in with the rule `auth.Guests()`; such a route checks the resource itself (`Principal.GuestOf`). Refusing by default means no existing route of any kit opens to a guest by mistake. `authz` gives guests no grants and has no rule to give them any (`Grant` refuses a `guest:` subject): they never join a tenant, never become its owner and don't get what is granted to everyone. Rights inside the resource are the owning kit's, kept in its own tables.
- **The link belongs to the resource,** not to the guest. Renewing it shuts it for new guests. Guests already inside keep their place until the resource closes them (the retro closing) or their principal expires (24 hours, `Principal.Expires`; the request is then anonymous). The kit can also remove one guest, which ends their access on the next request: the kit checks on every request that the guest is still in its resource and the resource is still open.
- **Live streams for guests.** `live` serves only tenant members today. A topic family can now admit guests: `live.Family{Prefix: "retro:", Guests: true, Check: …}`. For a guest, only families with `Guests` are offered, and `Check` must accept the topic (the kit checks that it is the guest's own resource). A guest's stream gets only events scoped `""` or to its own `user:<id>`; anything scoped wider is for members. Events are notifications, so the kit's API still decides what each guest sees when it refetches. `user:<id>` works for guests too, for their private notes.
- **Limits, because the link is public:** joining goes through `ratelimit` (per address and per link); the kit caps guests per resource; a guest has the same `max_streams_per_user` as anybody.
- **Guests are visible as guests.** Their names carry a "guest" mark wherever they show, so nobody mistakes "Anna" from a link for Anna from the team.

## Considered

- **Guest accounts in the user store** (`auth/local` users with a flag, or temporary users in the OIDC provider): they would need a cleanup, would count as members of the tenant everywhere, and an invited person would have to register. The point is that they don't.
- **Tokens in the URL for every request** instead of a session: the token would end up in logs, history and Referer headers, and every request would need it.
- **Guests as tenant members with a "guest" role in `authz`:** every kit would have to remember to exclude the role, and a mistake would show a guest the whole company. Making them nobody by default turns the mistake around: a route forgets to allow guests and they get a 403.
- **Only signed-in people in retros:** many retros have someone from outside, and asking them to get an account first is the reason teams use other tools.
