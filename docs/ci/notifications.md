# Configure notifications

Send Slack or Mattermost messages, or signed JSON webhooks, when a stack drifts, a plan or apply fails, an apply succeeds, a state is written outside Writ, a plan needs approval, or a default branch plan is ready to apply. Add one `notify` block per destination to `/etc/writ/serve`.

Notifications use Writ's wording, stack and environment names, counts, error classes, and links. They can list resource addresses from the [masked plan](../concepts/glossary.md) and identify the commit and merge request. OpenTofu failures can include a recognized diagnostic heading. Full diagnostics stay on the plan or run page.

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

Map the merger's [person ID](../concepts/glossary.md) in the notifier's `mentions` object. Writ uses it when a default branch plan is ready to apply, fails to plan, or fails to apply. Use a Slack user ID or a Mattermost `@username`. Writ shows the person's name when there is no matching entry.

```hcl
notify "ready" {
  kind     = "slack"
  url_file = "/etc/writ/ready.url"
  events   = ["ready-to-apply", "plan-failed", "apply-failed"]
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

Slack and Mattermost use the same message format. Writ groups `approval-needed` and `ready-to-apply` messages for the same repository and merge request. For direct commits, it groups by repository and commit. Writ waits 60 seconds after the latest update in the group before sending the message. Each destination applies its event, stack, and environment filters before grouping.

A group has one line per stack and environment, with change counts and any approvals it still needs. If a stack has several updates in the group, the latest one appears. A plan that only imports existing objects shows the import count. A group with one plan keeps the single-plan message.

```text
!42 Update network: 2 stacks planned in prod
• `cache`: imports 7 existing objects · needs 2 approvals
• `network`: adds 2 · ready to apply
```

Message title and body received in `TestChatGroupsPlansByMergeRequestOrCommit`.

The grouped title links to the merge request or pull request when Writ knows its URL. Each row links to its plan when the control UI is available. For single events, the title links to the plan, run, or stack page. The attachment's fallback text supplies the push and desktop notification.

An OpenTofu plan failure says "OpenTofu could not plan this commit." Writ shows the first diagnostic heading when it matches fixed OpenTofu wording. Other failures describe the error class. The plan or run page has the full masked diagnostic.

A single-plan message can list up to five resource addresses and their actions. An import adds the `create` [risk class](../concepts/how-writ-works.md). The chat message shows `import` when the plan imports without creating or replacing objects. Approval rules still match `create`.

An `outside-write` message:

```json
{"attachments":[{"fallback":"State written outside Writ: payments/api@prod","color":"#d1242f","title":"State written outside Writ","title_link":"https://writ.example.com/ui/stack?env=prod&stack=payments%2Fapi&view=drift","text":"Serial 577 was written outside Writ. Plans for this stack can't be approved until someone adopts the state:\n`writ state adopt payments/api --env prod --serial 577 --reason \"...\"`","fields":[{"title":"Stack","value":"`payments/api`","short":true},{"title":"Env","value":"`prod`","short":true}],"footer":"Writ · writ.example.com","ts":1796117907,"mrkdwn_in":["text","fields"]}]}
```

Payload that `FormatSlack` sent to a local receiver, 2026-12-01.

## Send to a custom webhook

A `webhook` notifier sends a JSON `POST` to the URL in `url_file`. Webhooks receive individual events. Signing is optional: set `secret_file` (at least 32 random bytes, such as `openssl rand -hex 32`) to sign deliveries with HMAC-SHA256:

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

Example `applied` event recorded before CI applies were removed (excerpt of a real run, 2026-11-20):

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
| `drift` | A stack becomes drifted, drift clears, or a drift check fails. A series of consecutive failures sends one alert under either `drift_mode`. Set `drift_mode = "every-check"` to alert on every drifted check. With `on-change`, Writ compares successful checks across applies and failed checks. A notifier gets "Drift cleared" only after it was sent "Drift found" for the same stack and environment. After a restart, Writ treats the last successful check's drift finding as sent to each matching notifier. When a ready-to-apply notification already covers the same commit, code-only drift sends no alert. Changes outside OpenTofu still alert. |
| `plan-failed` | A default branch plan ends `failed` or `refused`. The summary includes the first error class. Check the merge request pipeline for branch plan failures. |
| `apply-failed` | Apply ends `failed` (summary includes the first error class). |
| `applied` | Apply succeeds and adds, changes, destroys, imports, or forgets at least one resource (includes add, change, destroy, and import counts). An apply that only writes outputs or moves sends nothing. |
| `outside-write` | Plan, adoption, or state-index refresh reads an S3 serial Writ didn't write (reported once per serial). |
| `approval-needed` | Plan ends `pending` and requires at least one approval. |
| `ready-to-apply` | A saved default branch plan is ready when it needs no approvals or receives its last approval. Writ queues this event once per stack, environment, commit, and source digest. A plan request for the same sources reuses a current default branch plan. |
| `rejected` | A person [rejects a plan](../use/plan-and-apply.md#reject-a-plan). The summary says `plan rejected: N changes`; `started_by` is the person who rejected it. `reason` is the person's reason on one line, cut to 300 characters. |

Filter notifiers with `envs` (environment names or `"*"`) and `stacks` ([stack patterns](../server/config.md#stack-patterns)); omit either to match all. Subscribing to `drift` without a `drift` block emits a warning on `--check`.

## Delivery and retries

Each notifier has its own 128-event in-memory queue and background sender, so slow receivers never block plans or applies:

- **Retries:** Timeouts, connection errors, temporary DNS failures, `429`, and `5xx` retry at 1s, 4s, 16s, 1m, and 3m. A `Retry-After` header on `429` extends the delay up to 5 minutes (and paces the next queued event if retries exhaust). Other 4xx statuses fail immediately.
- **Immediate operator errors:** Untrusted, expired, or mismatched TLS certificates, plaintext HTTP on an HTTPS URL, and nonexistent hostnames fail immediately with explicit `tls:` or `dns:` errors.
- **Bounds:** 10-second per-attempt timeout, 16 KiB max request body, 4 KiB max response read (discarded). A large chat group shows how many rows did not fit.
- **Target rules:** URLs must be `https://` (or loopback `http://` for tests) with no embedded credentials. Redirects (`3xx`) fail.
- **Queue overflow:** When all 128 slots are full, new events drop with a log warning and count as failed on the next flush.
- **Restarts:** `url_file` and `secret_file` are read once at startup; restart `writ serve` after changing them. Unsent queued events don't persist across restarts. After a restart, Writ seeds "Drift found" from each stack and environment's most recent check that could send a drift notification.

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
