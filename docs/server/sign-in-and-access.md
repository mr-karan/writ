# Sign in and access

Configure OIDC sign-in for people, manage sessions, and control who can read, plan, approve, apply, or administer stacks with teams and grants. `writ serve` is the OAuth client for both `writ login` and the control UI (`/ui/`), so laptops hold only a Writ session token and browsers hold only a session cookie, never client secrets, refresh tokens, access tokens, or ID tokens.

CI jobs authenticate with OIDC tokens instead ([Set up GitHub Actions](../ci/github-actions.md), [Set up GitLab CI](../ci/gitlab-ci.md)), and `writ serve --dev` requires no sign-in.

## Before you begin

- A team's `writ serve` with `/etc/writ/serve` ([Deploy and operate writ serve](deploy.md)).
- A confidential OAuth application at your identity provider with scopes `openid profile email`.

## Configure a people issuer

1. Register the redirect URIs on your OAuth application:
   - `https://URL/ui/callback` for the control UI;
   - `http://127.0.0.1/callback` for browser `writ login`. The IdP must allow any loopback port per RFC 8252 §7.3. Doorkeeper 5.1+ does, though live GitLab hasn't been tested end to end.
2. To use the device flow, make sure the issuer publishes `device_authorization_endpoint` in `/.well-known/openid-configuration` and enable device auth on the OAuth application.
3. Add a `kind = "people"` `issuer` block to `/etc/writ/serve` and restart `writ serve`:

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

   With multiple `people` issuers, users choose one with `writ login --issuer NAME`. See [Server config: issuer](config.md#issuer) for all keys.

### Who a person is

Writ identifies each person as `IDENTITY/user/ID`, built from the issuer's `identity` and the token's user ID claim: `actor_id` (GitHub Actions), `user_id` (GitLab CI), or `sub` (`people` ID token).

Give issuers belonging to the same Git host or IdP the same `identity` so a user's CI jobs and CLI or UI sessions map to one person ID, preventing cross-channel self-approval. Separate Git hosts must use separate identities (`writ serve --check` warns if different identities point to the same normalized host).

Renaming an `identity` renames every person in it. Sessions and plan authors under the old identity are refused until they sign in or plan again, and approvals kept under the old identity stop counting until the rename is rolled back.

## Sign-in flows

### CLI sign-in with writ login

`writ login URL` uses the device flow (RFC 8628) when the issuer publishes `device_authorization_endpoint`, and otherwise uses a browser PKCE flow on an ephemeral loopback port (RFC 8252, RFC 7636), as on GitLab.com (checked 2026-11-16). Pass `--device` or `--browser` to force a flow.

Both flows issue a `cli` session saved in `$XDG_CONFIG_HOME/writ/sessions.json` (`~/.config/writ/sessions.json`, mode `0600` in a `0700` directory; symlinks and looser permissions are refused). Signing in again revokes your previous session on that server. See [Using the CLI](../cli/using-the-cli.md) for how commands pick a server and token.

#### Device flow

What a device sign-in prints is in [Use the CLI](../cli/using-the-cli.md#sign-in-and-check-your-identity).

1. `writ login` checks `GET /v1/server`, then calls `POST /v1/auth/device`. `writ serve` starts device auth with the IdP and returns `writ.device/v0` (user code, verification URL, poll interval, expiry, and a 32-byte random handle). The device code stays on the server.
2. `writ login` polls `POST /v1/auth/device/token`. One background goroutine per pending login polls the IdP, honoring `slow_down`.
3. `writ serve` verifies the ID token (issuer, signature, expiry, audience), fetches `groups` from userinfo if `groups = "userinfo"`, resolves teams, stores the `cli` session (SHA-256 of a 32-byte token), and returns `writ.session/v0` once.

#### Browser flow

```
$ writ login http://127.0.0.1:35309
To sign in, open https://127.0.0.1:36093/oauth/authorize?client_id=writ-e2e&... in a browser on this computer.
The sign-in expires in 10 minutes.
Signed in to http://127.0.0.1:35309 as bob (gitlab/user/2002).
```

Excerpt of a real run against a local test issuer, 2026-11-16. Over SSH, forward the loopback port or pass `--device` if your IdP supports device auth.

1. `writ login` binds `127.0.0.1:0`, generates `state` and a PKCE verifier, and posts `http://127.0.0.1:PORT/callback` and the 43-character S256 challenge to `POST /v1/auth/browser`.
2. `writ serve` validates the loopback callback format and challenge, creates a nonce, stores a 10-minute in-memory handle, and returns the IdP authorization URL (`writ.browser/v0`).
3. The CLI prints the URL and, on a TTY, opens it with `xdg-open`, `open`, or `rundll32`. Non-`https://` URLs are refused.
4. The loopback listener accepts one request (or times out after 10 minutes), rejecting non-loopback peers, mismatched `Host` headers (against DNS rebinding), wrong paths, and mismatched `state`.
5. `writ login` sends the handle, code, state, and verifier to `POST /v1/auth/browser/token`. `writ serve` consumes the handle, verifies state and PKCE, exchanges the code with its client secret, validates the ID token and nonce, and issues a `cli` session.

### Control UI sign-in

Open `https://URL/ui/` to sign in through your IdP. Every page calls the same `/v1` handlers in-process and enforces the same grants (`via = browser session`). See [Control UI](../use/control-ui.md) for what each page shows.

1. An unauthenticated `/ui/*` request redirects (`303`) to `/ui/login?next=PATH` (`next` must stay under `/ui/`).
2. `/ui/login/start` stores `state`, `nonce`, and a PKCE verifier in a 10-minute `HttpOnly` cookie and redirects to the IdP with an S256 challenge (sent even if discovery omits S256, with a startup warning).
3. `/ui/callback` checks `state` in constant time, clears the cookie, exchanges the code with the verifier and client secret, validates the ID token and nonce, resolves teams, and creates a `browser` session.
4. `POST /ui/logout` ends the server session without signing you out of the IdP.

Browser session cookies are `HttpOnly` and `SameSite=Lax`, plus `Secure` and the `__Host-` prefix on `https://` URLs. The headers every page sends, its cross-origin checks, and what happens when a page can't write its audit row are in [Control UI: Security headers and browser behavior](../use/control-ui.md#security-headers-and-browser-behavior).

**Limits.** Browser sign-in has been tested against a local test issuer, not a live GitLab instance.

### Pending sign-in limits

Pending, unauthenticated login handles live in server memory (lost on restart) and are bounded:

- At most 1,000 pending device logins and 1,000 pending browser logins in total.
- At most 10 pending logins of both kinds per client address (IPv6 `/64`). Beyond that, `writ serve` returns `429`.
- If the audit write fails, the request returns `503` and frees the slot.
- All login routes count toward `limits.requests_per_second`.

**Limits.** Many addresses together can still fill the 1,000-slot cap until pending logins expire (10 minutes for browser sign-in, or the device code's lifetime). Behind a reverse proxy omitted from `trusted_proxies`, all users share one address and its 10-slot cap.

## Sessions and revoking access

Check or end your own CLI session with `writ whoami --remote` and `writ logout` ([Use the CLI](../cli/using-the-cli.md#sign-in-and-check-your-identity)). After `writ logout`, the old token is refused with `auth`.

- **Lifetime and teams:** A session lasts `session_ttl` (default `12h`) with no refresh, and its teams are fixed at sign-in. Removing a person from an IdP group doesn't cut their access until the session ends or is revoked.
- **Channel isolation:** A `cli` session works as a bearer token on `/v1/*` (`via = cli session`) and can't open `/ui/`. A `browser` session can't be used as a `/v1/*` bearer token.
- **Offline logout:** `writ logout` calls `DELETE /v1/auth/session` and deletes the local entry. If the server is unreachable, it still deletes the local entry and fails, leaving the session active on the server until expiry.
- **Token hygiene:** Session tokens never appear in logs, audit rows, UI pages, or later API responses. The CLI never follows HTTP redirects from `writ serve`, preventing `Authorization` leaks across schemes or ports.

### Revoke a user's sessions

Any principal with `admin` on any grant can list active sessions and revoke them immediately:

```sh
curl -sS "https://writ.example.com/v1/sessions?person=sso/user/2002" \
  -H "Authorization: Bearer $TOKEN"

curl -sS -X DELETE "https://writ.example.com/v1/sessions/SESSION_ID" \
  -H "Authorization: Bearer $TOKEN"
```

## Teams

A `team "NAME"` block maps verified claims from one `issuer` to a team name:

```hcl
team "platform" {
  issuer = "sso"
  match  = { groups = ["acme/platform"] }
}
```

Claim matching rules:

- **All keys must match:** Every claim key in `match` must hold for a token to belong to the team.
- **Any listed value matches:** Each key maps to a non-empty list of allowed strings. A claim matches if its value (or any element of a list claim) matches any string in the list.
- **Types:** Numbers and booleans compare as JSON text (for example `["true"]` or `["4242"]`).
- **Path wildcards:** A listed value ending in `/*` matches one extra `/`-separated segment (`acme/*` matches `acme/web`, not `acme` or `acme/web/api`). A value ending in `/**` matches the base itself or any path beneath it (`acme/**` matches `acme`, `acme/web`, and `acme/web/api`).
- **Missing claims:** A missing claim never matches. A team with no `match` rule has no members.
- **Where claims come from:** For `people` issuers, claims come from the ID token; when `groups = "userinfo"`, Writ fetches `groups` from the userinfo endpoint and places it into `groups`.
- **CI teams:** Match immutable numeric IDs (`repository_id`, `project_id`) rather than mutable paths, and match the pipeline source to scope a team to merge requests. Give apply grants to teams on a `people` issuer.

### Invite only: match named people by user ID

Anyone who can authenticate at your IdP can create a Writ session, but a session whose claims match no `team` receives no grants and can't read, plan, approve, or apply any stack.

To limit Writ to specific people without setting up IdP groups, match on the ID token's `sub` claim (each user's stable IdP user ID):

```hcl
issuer "sso" {
  kind               = "people"
  identity           = "sso"
  url                = "https://idp.example.com"
  client_id          = "8f1c0b7e4d2a"
  client_secret_file = "/run/secrets/writ/oidc_client_secret"
}

team "invited" {
  issuer = "sso"
  match  = { sub = ["1001", "2002"] } # alice and bob's IdP user IDs
}

grant {
  teams  = ["invited"]
  stacks = ["**"]
  envs   = ["staging", "prod"]
  can    = ["read", "plan", "approve", "apply"]
  risks  = ["create", "update", "replace", "delete"]
}
```

To find a person's `sub`, read it in your IdP or have them run `writ login URL` and `writ whoami --remote` (it prints `IDENTITY/user/SUB`, where `SUB` is their `sub` claim).

## Grants and admin

`grant` blocks give `teams` operations (`can`) on matching `stacks` ([stack patterns](config.md#stack-patterns)) and `envs` (configured environment names or `["*"]`). Grants are additive only; there are no deny rules and rule order doesn't matter.

| `can` operation | Allows |
| --- | --- |
| `read` | View plans, runs, drift checks, state index, repositories, config, policies, and scoped audit rows. |
| `plan` | Create remote plans (`POST /v1/plans`). |
| `approve` | Approve or withdraw approvals on plans. CI teams need a user claim match (`user_access_level`, `user_id`, or `user_login`). |
| `apply` | Sign in to start a default-branch apply (`POST /v1/runs`) when `risks` covers every risk class in the plan (across one or more matching grants). |
| `override` | For people only. Covers overridable policy denies with a recorded reason of 10 to 500 characters. Requires the `apply` grant. Both grants must cover the stack, environment, and every risk class in the plan. |
| `adopt` | Seal a secret set for externally written state with `writ state adopt` (people only; rejected for CI teams). |
| `admin` | Administrative routes (scope rules below). |

`risks` ([values](config.md#team-grant-and-approval)) is checked only for `apply`: every risk class in the plan must be covered by at least one grant giving `apply` on that `stack@env`.

### What admin grants allow

`admin` has two scopes depending on the grant's `stacks` and `envs`:

- **Any `admin` grant** (any `stacks` and `envs`): list and revoke sessions (`GET /v1/sessions`, `DELETE /v1/sessions/{id}`), view `limits` and `retention` in `GET /v1/config`, read `GET /v1/policy`, and read `started` apply outcomes for other principals (`POST /v1/apply-requests/{key}/outcome`).
- **Global `admin`** (`envs = ["*"]` and `stacks` covering every depth up to 64 parts, such as `stacks = ["**"]`): add repositories via `POST /v1/repos` (`writ repo add`) and read server-wide or unmatched audit rows in `GET /v1/audit`.

## Troubleshooting

| Problem | Fix |
| --- | --- |
| Redirect URI mismatch in GitLab | Register `https://writ.example.com/ui/callback` and `http://127.0.0.1/callback` on separate lines. |
| `writ login` fails over SSH | Forward the loopback port, or use `--device` if your IdP supports device auth. |
| `writ login --browser` says the server has no browser sign-in | That `writ serve` is too old for browser login. Use `--device`. |
| `429` when starting sign-in behind a reverse proxy | Add the proxy's CIDR to `trusted_proxies` so users don't share one 10-slot pending login limit. |
| `sessions.json` refused | It must be a regular file you own, mode `0600` in a `0700` directory. Delete it and run `writ login` again. |
| `writ: no control plane` or `no token for URL` | Sign in with `writ login URL`; in GitHub Actions add `permissions: id-token: write`; in GitLab CI set `id_tokens: { WRIT_ID_TOKEN: { aud: URL } }`. |
| An offboarded user still has access | Revoke their sessions: `GET /v1/sessions?person=PERSON_ID`, then `DELETE /v1/sessions/{id}`. |

## Next steps

- [Control UI](../use/control-ui.md): browse stacks, plans, runs, drift, and audit rows in `/ui/`.
- [Configure approval rules](approval-rules.md): require teammate approvals before apply.
- [Set up GitHub Actions](../ci/github-actions.md) and [Set up GitLab CI](../ci/gitlab-ci.md): OIDC auth for CI jobs.
- [API: Token checks](api.md#token-checks): bearer and OIDC token validation rules.
- [Server config](config.md): full key reference for `issuer`, `team`, and `grant`.
