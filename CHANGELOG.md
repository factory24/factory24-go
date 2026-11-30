# Changelog

## Unreleased

- New `permissions` package: `Checker.Holds(ctx, token, name)` reads UserService `/permissions/list` once per token
  (singleflight, cached up to 60 s and never past the token's expiry), and `OnEvent` drops the lists of the user or business
  an invalidating event names (role, plan, add-on, open-as, account changes).

## v1.0.3 — 2026-11-28

- `client.ServiceIdentity` signs in with its own confidential client `service.<name>` (client-credentials grant, secret
  derived like the password). Until the realm has that client it falls back to the password login, retrying the client
  every 10 minutes. A password session renews with its refresh token instead of a new login (flow-system v0.18.15).
- `idempotency.Once` holds at most half the connection pool, so handlers that query outside `tx` cannot starve it.

## v1.0.0 — 2026-11-28

- One module for the shared Go packages: `flow-system` (v0.18.12) at the root and the third-party module (v0.12.4) under
  `integrations/`. Import paths change; behaviour does not.
