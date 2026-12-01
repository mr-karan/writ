# Set up webhooks

Add a GitHub or GitLab webhook so `writ serve` reads a pushed or merged default-branch head within seconds instead of waiting for `poll_every` (60 seconds by default). Polling continues every `poll_every_with_hook` (5 minutes by default) as a backstop.

A webhook only queues an early read of the default branch through the Git host's API with the forge's read token. It never starts a plan or apply, and never trusts the webhook body: the repository comes from the URL path and the commit from the Git host's API. For GitHub, `writ serve` parses `ref` and `after` only to distinguish a push from another event; it never parses a GitLab body.

## Before you begin

- The repository is pinned with a `repo` block in `/etc/writ/serve`. Repositories added with `writ repo add` can't use webhooks and only poll.
- Your Git host can reach `writ serve`'s `url` over HTTPS.
- You have admin access on the GitHub repository, or Maintainer or Owner access on the GitLab project.

## Set up a GitHub webhook

### 1. Create the secret

Generate a random secret readable only by the `writ serve` user:

```sh
openssl rand -hex 32 > /run/secrets/writ/infra_hook
chmod 0400 /run/secrets/writ/infra_hook
```

On NixOS, deliver it with `sops-nix` or `agenix`, like the forge read token.

### 2. Point the repository at it

Add `webhook_secret_file` to the `repo` block and restart `writ serve`:

```hcl
repo {
  name                = "infra"
  forge               = "github"
  project             = "acme/infra"
  path                = "infra"
  webhook_secret_file = "/run/secrets/writ/infra_hook"
}
```

`writ serve` reads the file on each delivery and trims surrounding whitespace, so you can rotate the secret without restarting. Update the Git host and the file together; any delivery in the gap is refused and the backstop poll catches up.

### 3. Add the webhook in GitHub

In the repository, open **Settings > Webhooks > Add webhook**:

| Field | Value |
| --- | --- |
| Payload URL | `https://writ.example.com/v1/hooks/github/infra` (`url` + `/v1/hooks/{forge}/{repo}`, where `{forge}` is the `forge` block's name) |
| Content type | `application/json` |
| Secret | Contents of `webhook_secret_file` |
| SSL verification | Enabled |
| Events | **Just the push event** |

`writ serve` verifies `X-Hub-Signature-256` (`sha256=` plus the hex HMAC-SHA256 of the raw body) in constant time and ignores SHA-1 `X-Hub-Signature`. Missing signatures log check `hook-no-signature`; mismatches log `hook-signature`. A delivery queues a read only when `X-GitHub-Event` is `push` and its signed JSON object has `ref` and `after`, so a replayed `ping` reads nothing. GitHub's `ping` and pushes missing `ref` or `after` return `200` and read nothing.

Because `X-GitHub-Delivery` isn't signed, `writ serve` deduplicates deliveries by the SHA-256 of the signed body across the newest 4,096 deliveries, returning `200` with `duplicate: true`. GitHub signs no timestamp, so after a restart or eviction a captured delivery passes verification again; it can only trigger an earlier head read within the per-repository rate limit.

### 4. Test it

On the webhook's **Recent Deliveries** tab in GitHub, the ping shows `200` and a push shows `202`. In the control UI, `/ui/repos` displays a `webhook` chip with the last delivery time, and `GET /v1/repos` returns `hook: true` and `hook_at`.

## Set up a GitLab webhook

Set `forge = "gitlab"` in the `repo` block with `webhook_secret_file`, then open **Settings > Webhooks > Add new webhook** in the GitLab project:

| Field | Value |
| --- | --- |
| URL | `https://writ.example.com/v1/hooks/gitlab/infra` (`url` + `/v1/hooks/{forge}/{repo}`) |
| Secret token | Contents of `webhook_secret_file` |
| Trigger | **Push events**, **Wildcard pattern** set to the default branch (for example `main`) |
| SSL verification | Enabled |

Leave other triggers off. A merge to the default branch fires a push event, so **Merge request events** isn't needed, and pushes to other branches only cause extra reads. Click **Test > Push events**; under **Recent events**, GitLab should show `202`. GitLab temporarily disables a webhook after 4 consecutive failures and permanently disables it after 40, so the backstop poll still runs.

### Use a GitLab signing token

GitLab 19.1+ supports HMAC signing tokens starting with `whsec_`. Put that token in `webhook_secret_file` instead of a plain secret token. When the file starts with `whsec_`, `writ serve` verifies `webhook-signature` (HMAC-SHA256 of `webhook-id`, `webhook-timestamp`, and the raw body), rejects timestamps more than 5 minutes from its clock, and ignores `X-Gitlab-Token`.

Don't start a self-chosen plain secret token with `whsec_`, or every delivery fails verification. Because `writ serve` ignores the payload body, the main benefit of a signing token is the 5-minute replay window.

## Polling interval with a webhook

Repositories with a webhook poll every `poll_every_with_hook` (default `5m`); repositories without one use `poll_every` (default `60s`). Any read, from a webhook or a poll, resets the timer:

```hcl
poll_every           = "60s"
poll_every_with_hook = "10m"
```

`poll_every_with_hook` can't be shorter than `poll_every`. When unset, it defaults to `5m` (or `poll_every` if longer). See [Server config: forge and repo](../server/config.md#forge-and-repo).

## Responses and audit rows

A verified push returns `202`; a duplicate or non-push event returns `200`; every verification failure returns `401` (`auth`: `the delivery failed verification`), including a body over 1 MiB. Exceeding 10 deliveries/s from one IP or 5/s for one repository returns `429`. Every delivery passing the per-IP limit writes an `op = hook` audit row whose `check` identifies any failure; inspect them with `writ audit --remote --op hook`. See [API: Webhook route](../server/api.md#webhook-route) for the full response and check-code reference.

## Limits

- Repositories added with `writ repo add` can't use webhooks.

## Troubleshooting

| Problem | Fix |
| --- | --- |
| GitHub or GitLab shows 401 | Run `writ audit --remote --op hook`. The `check` column identifies the cause: wrong secret, wrong URL, missing `webhook_secret_file`, or an unreadable file. |
| The head updates only every few minutes | Check **Recent Deliveries** in GitHub (or **Recent events** in GitLab). If nothing fired, check the push trigger. Polling still updates the head every `poll_every_with_hook`. |
| GitLab disabled the webhook | Fix the error, then click **Test > Push events**. A 2xx response re-enables it. |

## Next steps

- [Add a repository](../server/repositories.md): forge tokens, stack rules, and repository config.
- [API: Webhook route](../server/api.md#webhook-route): full status, check codes, and security rules.
- [Read the audit log](../use/audit-log.md): query webhook and other audit rows.
