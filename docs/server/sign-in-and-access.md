# Sign in and access

Configure OIDC sign-in for people, sessions, teams, and grants. `writ serve` is the OAuth client for `writ login` and `/ui/`, so laptops store only a Writ session token and browsers only a session cookie, never OAuth secrets or tokens.

CI jobs use OIDC tokens ([GitHub Actions](../ci/github-actions.md), [GitLab CI](../ci/gitlab-ci.md)). `writ serve --dev` needs no sign-in.

## Configure a people issuer

Create a confidential OAuth app at your IdP with scopes `openid profile email`, add a `people` issuer to `/etc/writ/serve`, and restart:

```hcl
issuer "sso" {
  kind               = "people"
  identity           = "sso"
  url                = "https://idp.example.com"
  client_id          = "8f1c0b7e4d2a"
  client_secret_file = "/run/secrets/writ/oidc_client_secret"
  groups             = "userinfo" # optional; default "id_token"
}
```

- **Redirect URIs:** `https://URL/ui/callback` for `/ui/` and `http://127.0.0.1/callback` for browser `writ login` (IdP must allow any loopback port per RFC 8252 §7.3; Doorkeeper 5.1+ does, untested on live GitLab).
- **Device flow:** enable device auth on the app and confirm `device_authorization_endpoint` is in `/.well-known/openid-configuration`.
- **Multiple issuers:** select with `writ login --issuer NAME` ([Server config: issuer](config.md#issuer)).
- **Person IDs:** built as `IDENTITY/user/ID` from `identity` + `actor_id` (GitHub), `user_id` (GitLab), or `sub` (`people`). Reuse `identity` for issuers on the same Git host or IdP so audit logs match; renaming it changes person IDs (sign in again).

## Sign-in flows

### CLI sign-in with writ login

`writ login URL` picks device flow (RFC 8628) if `device_authorization_endpoint` is published, else browser PKCE on an ephemeral loopback port (RFC 8252, RFC 7636; e.g. GitLab.com, checked 2026-11-16). Override with `--device` or `--browser`.

Sessions save to `$XDG_CONFIG_HOME/writ/sessions.json` (`0600` in a `0700` dir; symlinks and looser modes refused) and revoke your prior session on that server ([Using the CLI](../cli/using-the-cli.md)).

#### Device flow

1. `writ login` calls `GET /v1/server` and `POST /v1/auth/device`; `writ serve` starts IdP device auth, keeps the device code server-side, and returns `writ.device/v0` with a 32-byte handle.
2. CLI prints the code and URL (`verification_uri_complete` preferred), opening `https://` URLs on a TTY, and polls `POST /v1/auth/device/token` while one server goroutine polls the IdP (honoring `slow_down`).
3. `writ serve` verifies the ID token, fetches `groups` from userinfo if set, resolves teams, stores the SHA-256 of a 32-byte session token, and returns `writ.session/v0` once ([example output](../cli/using-the-cli.md#sign-in-and-check-your-identity)).

#### Browser flow

```
$ writ login http://127.0.0.1:35309
To sign in, open https://127.0.0.1:36093/oauth/authorize?client_id=writ-e2e&... in a browser on this computer.
The sign-in expires in 10 minutes.
Signed in to http://127.0.0.1:35309 as bob (gitlab/user/2002).
```

Real run against a local test issuer, 2026-11-16. Over SSH, forward the loopback port or use `--device`.

1. `writ login` binds `127.0.0.1:0`, posts `http://127.0.0.1:PORT/callback` and a 43-char S256 PKCE challenge to `POST /v1/auth/browser`; `writ serve` stores a 10m in-memory handle and nonce and returns the `https://` auth URL (`writ.browser/v0`).
2. The loopback listener accepts one request within 10m, rejecting non-loopback peers, mismatched `Host` (DNS rebinding), wrong paths, and wrong `state`.
3. `writ login` posts handle, code, `state`, and verifier to `POST /v1/auth/browser/token`; `writ serve` exchanges the code with its client secret, verifies ID token and nonce, and issues a `cli` session.

### Control UI sign-in

Open `https://URL/ui/` to sign in via your IdP. Pages call `/v1` handlers in-process with the same grants (`via = browser session`).

- Unauthenticated `/ui/*` requests redirect (`303`) to `/ui/login?next=PATH` (`next` restricted to `/ui/`).
- `/ui/login/start` stores `state`, `nonce`, and PKCE verifier in a 10m `HttpOnly` cookie and redirects with S256.
- `/ui/callback` checks `state` in constant time, exchanges the code, validates ID token and nonce, and issues a `browser` session. `POST /ui/logout` ends only the Writ session.
- Cookies set `HttpOnly`, `SameSite=Lax`, plus `Secure` and `__Host-` on `https://` ([security headers](../use/control-ui.md#security-headers-and-browser-behavior)). Tested against a local issuer, not live GitLab.

### Pending sign-in limits

Pending handles live in memory (cleared on restart): max 1,000 device + 1,000 browser total, max 10 combined per client IP (IPv6 `/64`, `429` beyond), audit failures return `503` and free the slot, and all login routes count toward `limits.requests_per_second`. Add reverse proxies to `trusted_proxies` so users don't share one 10-slot cap.

## Sessions and revoking access

Check or end your CLI session with `writ whoami --remote` and `writ logout`. Any principal with `admin` on any grant can list and revoke sessions:

```sh
curl -sS "https://writ.example.com/v1/sessions?person=sso/user/2002" \
  -H "Authorization: Bearer $TOKEN"

curl -sS -X DELETE "https://writ.example.com/v1/sessions/SESSION_ID" \
  -H "Authorization: Bearer $TOKEN"
```

- **Lifetime:** `session_ttl` (default `12h`), no refresh, teams fixed at sign-in; revoke on offboarding.
- **Channel isolation:** `cli` sessions work only on `/v1/*`; `browser` sessions only on `/ui/`.
- **Offline logout:** if the server is unreachable, `writ logout` removes the local entry and fails, leaving the server session active until expiry.
- **Token hygiene:** session tokens never appear in logs, audit rows, UI, or later responses; the CLI never follows redirects from `writ serve`.

## Teams

Map verified claims from one `issuer` to a team name:

```hcl
team "platform" {
  issuer = "sso"
  match  = { groups = ["acme/platform"] }
}
```

- Every key in `match` must match; each key takes a non-empty list of strings (matches a scalar or any list element). Missing claims never match; empty `match` has no members.
- Numbers and booleans compare as JSON text (`["true"]`, `["4242"]`).
- `/*` matches one `/`-segment (`acme/*` matches `acme/web`, not `acme` or `acme/web/api`); `/**` matches the base or any descendant.
- `people` reads ID token claims (plus userinfo `groups` when `groups = "userinfo"`). For CI teams, match immutable IDs (`repository_id`, `project_id`) and pipeline source; keep `apply` grants on `people` issuers.

### Invite only: match named people by user ID

Users matching no `team` have zero grants. Without IdP groups, match `sub` (find it in your IdP or via `writ whoami --remote`, which prints `IDENTITY/user/SUB`):

```hcl
team "invited" {
  issuer = "sso"
  match  = { sub = ["1001", "2002"] } # alice and bob's IdP user IDs
}

grant {
  teams  = ["invited"]
  stacks = ["**"]
  envs   = ["staging", "prod"]
  can    = ["read", "plan", "apply"]
  risks  = ["create", "update", "replace", "delete"]
}
```

## Grants and admin

`grant` blocks assign `can` operations to `teams` on matching `stacks` ([stack patterns](config.md#stack-patterns)) and `envs` (names or `["*"]`). Grants are additive; order doesn't matter. `apply` and `override` require `risks` ([values](config.md#team-and-grant)) to cover every risk class in the plan across matching grants.

| `can` | Allows |
| --- | --- |
| `read` | View plans, runs, drift, state index, repos, config, policies, scoped audit rows. |
| `plan` | Create remote plans (`POST /v1/plans`). |
| `apply` | Start default-branch applies (`POST /v1/runs`) when `risks` covers the plan. |
| `override` | People only. Override overridable denies (10-500 char reason); also needs `apply` covering stack, env, risks. |
| `adopt` | People only. Seal a secret set for external state (`writ state adopt`). |
| `admin` | Any `admin` grant: `/v1/sessions`, `limits`/`retention` in `/v1/config`, `/v1/policy`. Global `admin` (`envs = ["*"]`, `stacks` covering 64 depths e.g. `["**"]`): `POST /v1/repos` and server-wide `/v1/audit`. |

## Troubleshooting

| Problem | Fix |
| --- | --- |
| Redirect URI mismatch in GitLab | Register `https://writ.example.com/ui/callback` and `http://127.0.0.1/callback` on separate lines. |
| `writ login` fails over SSH | Forward loopback port or pass `--device`. |
| Server lacks browser sign-in | Older `writ serve`; pass `--device`. |
| `429` behind reverse proxy | Add proxy CIDR to `trusted_proxies`. |
| `sessions.json` refused | Must be owned regular file, `0600` in `0700` dir. Delete and re-login. |
| `no control plane` / `no token` | Run `writ login URL`; GitHub Actions needs `id-token: write`; GitLab CI needs `id_tokens: { WRIT_ID_TOKEN: { aud: URL } }`. |
| Offboarded user still has access | Revoke via `GET /v1/sessions?person=PERSON_ID` and `DELETE /v1/sessions/{id}`. |

## Next steps

[Control UI](../use/control-ui.md) · [GitHub Actions](../ci/github-actions.md) · [GitLab CI](../ci/gitlab-ci.md) · [API token checks](api.md#token-checks) · [Server config](config.md)
