# Configure notifications

Send Slack or Mattermost messages, or signed JSON webhooks, when a stack drifts, a plan or apply fails, an apply succeeds, a state is written outside Writ, a plan needs approval, or a default branch plan is ready to apply. Add one `notify` block per destination to `/etc/writ/serve`.

Notifications never include secrets, plan diffs, diagnostic text, or credentials. They carry only Writ's fixed wording, stack and environment names, counts, error classes (such as `provider` or `usage`), up to five resource addresses from the [masked plan](../concepts/glossary.md), the repository name, commit, and merge request a plan came from, and a link to the control UI page. A ready-to-apply message includes the merge request title and the merger when the forge provides them.

## Before you begin

- A team's `writ serve` with `/etc/writ/serve`.
- A Slack or Mattermost incoming webhook URL, or an HTTPS webhook endpoint.

## Send to Slack

1. Create a Slack [incoming webhook](https://api.slack.com/messaging/webhooks) and save its URL in a file readable only by `writ serve`:

   ```sh
   umask 077
   printf '%s\n' 'https://hooks.slack.com/services/YOUR/WEBHOOK/PATH' > /etc/writ/slack-ops.url
   chown writ /etc/writ/slack-ops.url
   ```

2. Add a `notify` block to `/etc/writ/serve` and restart `writ serve`:

   ```hcl
   notify "ops-slack" {
     kind     = "slack"
     url_file = "/etc/writ/slack-ops.url"
     events   = ["drift", "apply-failed", "approval-needed"]
     envs     = ["prod"]
   }
   ```

A `slack` notifier works with Slack and Mattermost incoming webhooks. In Mattermost, paste the incoming webhook's URL into the same `url_file`.

### Mention the person who merged

Subscribe to `ready-to-apply` and map the merger's [person ID](../concepts/glossary.md) in the notifier's `mentions` object. Use a Slack user ID for Slack or an `@username` for Mattermost. With no matching entry, Writ shows the person's name in inline code.

```hcl
notify "ready" {
  kind     = "slack"
  url_file = "/etc/writ/ready.url"
  events   = ["ready-to-apply"]
  mentions = { "gitlab/user/42" = "U012EXAMPLE" }
}
```

### Mention reviewers when a plan needs approval

Set `approval_mentions` on a notifier that subscribes to `approval-needed`. Use Slack user IDs or Mattermost `@username` handles. Set `envs` and `stacks` to route alerts to the reviewers for those plans.

```hcl
notify "prod-approvals" {
  kind              = "slack"
  url_file          = "/etc/writ/approvals.url"
  events            = ["approval-needed"]
  envs              = ["prod"]
  approval_mentions = ["@alice", "@bob"]
}
```

### What a Slack or Mattermost message shows

Each message is one attachment, which both Slack and Mattermost render:

- A colored bar: red for a failed plan or apply and a state written outside Writ, amber for drift and a plan waiting for approval, green for a plan ready to apply, an apply that succeeded, and drift that cleared, grey for a rejected plan and a test message.
- A title such as "Apply failed" or "Plan waiting for approval", linked to the event's page in the control UI. Without the control UI, the title has no link.
- A sentence or two of context:

  | Event | Context |
  | --- | --- |
  | `outside-write` | The serial, that plans for this stack can't be approved until someone [adopts the state](../use/adopt-state.md), and the `writ state adopt` command to run. |
  | `drift` | How many changes were made outside OpenTofu, and, for changes the default branch's code would make, "Merged code not applied yet: apply the default branch's plan, which makes N changes." Or that the state matches the code again. |
  | `approval-needed` | A headline of what the plan does, who made the plan, how many approvals it needs, and its first resource changes. |
  | `ready-to-apply` | The default branch plan's resource counts, who merged the change, and a link to the merge request or pull request. |
  | `applied` | A headline of what the apply did and its first resource changes. |
  | `plan-failed`, `apply-failed` | The first error's class, such as `provider`, and that the details are on the plan or run page. |
  | `rejected` | A headline of what the plan does, who rejected it and why, and its first resource changes. |

- For a plan, approval, or apply, a headline counted from the plan, such as "Adds 3, changes 1, replaces 1, destroys 2." An import is named as one: "Imports 22 existing objects; adds, changes and destroys nothing." The message then lists up to five resource addresses with their action (`create`, `update`, `replace`, `delete`, `forget`, or `import`), and "and N more" for the rest.

- Short fields for the facts the event has: stack, environment, who started it, the plan and run as 8-character IDs, a plan's risks, the repository and short commit it was made from, and its merge request or pull request, linked when Writ knows the repository's web address. An import adds the `create` [risk class](../concepts/how-writ-works.md), so a plan that only imports shows `import` in the Risks field; approval rules still match it as `create`.
- A footer of "Writ" and the host of the server's `url`, with the event's time.

The attachment's `fallback`, such as `Apply failed: app@prod`, is the text of push and desktop notifications. Approval mentions, when configured, appear above the attachment.

Writ escapes `<`, `>`, and `&`, collapses newlines to spaces, and puts stack, environment, display, repository names, and resource addresses in inline code, so an untrusted name can't add a link, a mention, or formatting. An `approval-needed` message for a plan that only imports:

```json
{"attachments":[{"fallback":"Plan waiting for approval: infra/buckets@prod","color":"#d4a72c","title":"Plan waiting for approval","title_link":"https://writ.example.com/ui/plans/931d8c00a1b2c3d4","text":"Imports 22 existing objects; adds, changes and destroys nothing.\n`karan` made this plan. It needs 1 approval.\n• import `aws_s3_bucket.logs[\"bucket-0\"]`\n• import `aws_s3_bucket.logs[\"bucket-1\"]`\n• import `aws_s3_bucket.logs[\"bucket-2\"]`\n• import `aws_s3_bucket.logs[\"bucket-3\"]`\n• import `aws_s3_bucket.logs[\"bucket-4\"]`\nand 17 more.","fields":[{"title":"Stack","value":"`infra/buckets`","short":true},{"title":"Env","value":"`prod`","short":true},{"title":"Plan","value":"`931d8c00`","short":true},{"title":"Risks","value":"`import`","short":true},{"title":"Commit","value":"`infra` at `e125a7d9`","short":true},{"title":"Merge request","value":"<https://gitlab.example.com/acme/infra/-/merge_requests/42|!42>","short":true}],"footer":"Writ · writ.example.com","ts":1796117400,"mrkdwn_in":["text","fields"]}]}
```

Output of `TestFormatSlack/approval-needed-import` (`internal/notify/testdata/slack/approval-needed-import.json`), 2026-12-03.

An `outside-write` message:

```json
{"attachments":[{"fallback":"State written outside Writ: payments/api@prod","color":"#d1242f","title":"State written outside Writ","title_link":"https://writ.example.com/ui/stack?env=prod&stack=payments%2Fapi&view=drift","text":"Serial 577 was written outside Writ. Plans for this stack can't be approved until someone adopts the state:\n`writ state adopt payments/api --env prod --serial 577 --reason \"...\"`","fields":[{"title":"Stack","value":"`payments/api`","short":true},{"title":"Env","value":"`prod`","short":true}],"footer":"Writ · writ.example.com","ts":1796117907,"mrkdwn_in":["text","fields"]}]}
```

Payload that `FormatSlack` sent to a local receiver, 2026-12-01.

## Send to a custom webhook

A `webhook` notifier sends a JSON `POST` to the URL in `url_file`. Signing is optional: set `secret_file` (at least 32 random bytes, such as `openssl rand -hex 32`) to sign deliveries with HMAC-SHA256:

```hcl
notify "pager" {
  kind        = "webhook"
  url_file    = "/etc/writ/pager.url"
  secret_file = "/etc/writ/pager.secret"
  events      = ["apply-failed", "outside-write"]
  stacks      = ["payments/**"]
}
```

### Payload

Example `applied` event from a CI job (excerpt of a real run, 2026-11-20):

```
POST /hooks/WEBHOOK_SECRET_PATH
X-Writ-Event: applied
X-Writ-Delivery: 7I6SLPEAKTWGIFMADEROJEITY4
X-Writ-Timestamp: 1795160293
X-Writ-Signature-256: sha256=ae0888cb67b721f4e0ae95b08347ff29938245b3e87c5f485a13d2b4ad4fd00b

{"format":"writ.notification/v0","id":"7I6SLPEAKTWGIFMADEROJEITY4","event":"applied","stack":"app","env":"prod","status":"applied","summary":"applied: 3 added, 0 changed, 0 destroyed", ...}
```

Every field is documented in [JSON output](../cli/json-output.md).

### Verify the signature

- With `secret_file` set, Writ sends `X-Writ-Signature-256`. Without it, deliveries are unsigned.
- The header is `sha256=` plus the lowercase hex HMAC-SHA256 of `<X-Writ-Timestamp>.<raw body>`. Each retry updates `X-Writ-Timestamp` and recomputes the signature.
- Verify over the raw bytes in constant time before parsing JSON, and reject timestamps more than 5 minutes off:

```go
func verify(secret []byte, r *http.Request, body []byte) bool {
	ts := r.Header.Get("X-Writ-Timestamp")
	sec, err := strconv.ParseInt(ts, 10, 64)
	if err != nil || time.Since(time.Unix(sec, 0)).Abs() > 5*time.Minute {
		return false
	}
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(ts + "."))
	mac.Write(body)
	want := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(want), []byte(r.Header.Get("X-Writ-Signature-256")))
}
```

## Events

| Event | Trigger |
| --- | --- |
| `drift` | A stack becomes drifted, drift clears, or a drift check fails. A series of consecutive failures sends one alert under either `drift_mode`. Set `drift_mode = "every-check"` to alert on every drifted check. With `on-change`, Writ compares successful checks across applies and failed checks. A notifier gets "Drift cleared" only after it was sent "Drift found" for the same stack and environment. After a restart, Writ treats the last successful check's drift finding as sent to each matching notifier. |
| `plan-failed` | Plan ends `failed` or `refused` (summary includes the first error class). |
| `apply-failed` | Apply ends `failed` (summary includes the first error class). |
| `applied` | Apply succeeds and adds, changes, destroys, imports, or forgets at least one resource (includes add, change, destroy, and import counts). An apply that only writes outputs or moves sends nothing. |
| `outside-write` | Plan, adoption, or state-index refresh reads an S3 serial Writ didn't write (reported once per serial). |
| `approval-needed` | Plan ends `pending` and requires at least one approval. |
| `ready-to-apply` | A saved default branch plan is ready when it needs no approvals or receives its last approval. Writ queues this event once per current plan. |
| `rejected` | A person [rejects a plan](../use/plan-and-apply.md#reject-a-plan). The summary says `plan rejected: N changes`; `started_by` is the person who rejected it. `reason` is the person's reason on one line, cut to 300 characters. |

Filter notifiers with `envs` (environment names or `"*"`) and `stacks` ([stack patterns](../server/config.md#stack-patterns)); omit either to match all. Subscribing to `drift` without a `drift` block emits a warning on `--check`.

## Delivery and retries

Each notifier has its own 128-event in-memory queue and background sender, so slow receivers never block plans or applies:

- **Retries:** Timeouts, connection errors, temporary DNS failures, `429`, and `5xx` retry at 1s, 4s, 16s, 1m, and 3m. A `Retry-After` header on `429` extends the delay up to 5 minutes (and paces the next queued event if retries exhaust). Other 4xx statuses fail immediately.
- **Immediate operator errors:** Untrusted, expired, or mismatched TLS certificates, plaintext HTTP on an HTTPS URL, and nonexistent hostnames fail immediately with explicit `tls:` or `dns:` errors.
- **Bounds:** 10-second per-attempt timeout, 16 KiB max request body, 4 KiB max response read (discarded).
- **Target rules:** URLs must be `https://` (or loopback `http://` for tests) with no embedded credentials. Redirects (`3xx`) fail.
- **Queue overflow:** When all 128 slots are full, new events drop with a log warning and count as failed on the next flush.
- **Restarts:** `url_file` and `secret_file` are read once at startup; restart `writ serve` after changing them. Unsent queued events don't persist across restarts. Which notifier was sent "Drift found" is kept in memory, so after a restart Writ assumes each notifier that matches a drifted stack@env was sent it.

`writ serve --check` verifies that `provider_uids` can't read `url_file` or `secret_file`. Notifications come from `writ serve` itself (not OpenTofu runs), so environment `egress` lists don't apply and `HTTPS_PROXY` is honored.

## Check the setup

`writ serve --check` validates every `url_file` and `secret_file` and prints stored delivery counts. Add `--notify-test` to send a `test` event to each notifier and fail if any delivery fails:

```
notify: ops (webhook) hears applied drift in prod for payments/**, drift on-change; 0 delivered, 0 failed
notify: ops: test message sent
```

Real run, 2026-11-20. If `--check` can't read delivery counts (unreachable database, missing permissions, or unmigrated schema), it prints a notice and doesn't fail.

In the control UI, **Settings > Notifications** (and `GET /v1/config` under `notifiers`) shows each notifier's kind, events, delivered/failed counts, last delivery, and last error, never URLs, secrets, or file paths.

## Troubleshooting

| Problem | Fix |
| --- | --- |
| Delivery fails with `tls:` or `dns:` | Check the certificate, HTTPS listener, or hostname. TLS errors and `dns: no such host` fail immediately without retries; DNS timeouts and temporary lookup failures are retried. |
| Delivery fails on a redirect | Redirects (`3xx`) fail. Point `url_file` at the final URL. |
| Editing `url_file` or `secret_file` has no effect | Both are read once at startup. Restart `writ serve`. |
| Events go missing under load | A full 128-event queue drops new events, counted as failed. Check **Settings > Notifications**. |
| Deliveries ignore the env `egress` list | Notifications come from `writ serve`, not runs, so `env.egress` doesn't apply and `HTTPS_PROXY` is honored. |

## Next steps

- [Server config: notify](../server/config.md#notify): complete `notify` block key reference.
- [Drift checks](../use/drift.md): schedule drift checks for `drift` notifications.
- [JSON output](../cli/json-output.md): full `writ.notification/v0` schema.
