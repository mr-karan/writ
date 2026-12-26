# Configure notifications

Send Slack or Mattermost messages, or signed JSON webhooks, on drift, plan or apply failures, applies, outside state writes, and ready default-branch plans. Add one `notify` block per destination to `/etc/writ/serve`, and set `url` with the control UI enabled to include links.

## Before you begin

- `writ serve` with `/etc/writ/serve`.
- A Slack or Mattermost incoming webhook URL, or an HTTPS webhook endpoint.

## Send to Slack

1. Create a Slack or Mattermost [incoming webhook](https://api.slack.com/messaging/webhooks) and save its URL readable only by `writ serve`:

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
     events   = ["drift", "apply-failed", "ready-to-apply"]
     envs     = ["prod"]
   }
   ```

### Mention the person who merged

Map [person IDs](../concepts/glossary.md) to Slack user IDs or Mattermost `@username` values in `mentions` for `ready-to-apply`, `plan-failed`, and `apply-failed` alerts (unmatched users show by name):

```hcl
notify "ready" {
  kind     = "slack"
  url_file = "/etc/writ/ready.url"
  events   = ["ready-to-apply", "plan-failed", "apply-failed"]
  mentions = { "gitlab/user/42" = "U012EXAMPLE" }
}
```

### Message format

- **Grouping:** `ready-to-apply` alerts group by repo and MR/PR (or commit) after a 60s quiet window, with one line per stack and environment.
- **Details:** Single-plan alerts list up to 5 [masked plan](../concepts/glossary.md) addresses and show `import` for import-only plans (apply grants still use `create`).
- **Drift:** "Drift found" lists up to 5 changes made outside OpenTofu, then up to 5 changes of merged code not applied yet, each with what happened, the address, and up to 4 changed attributes.
- **Failures:** Include up to 300 characters of the masked diagnostic plus a recovery command when known; open the linked plan, run, or title for full output.

```text
Plan failed
no secret set for state version 24 of app@prod
`writ state adopt app --env prod --serial 24 --reason "record existing state"`
```

Title and body received by `TestFailureAlertSamples/adoption`, 2026-12-08.

```text
Drift found
1 change was made outside OpenTofu:
• changed `aws_ebs_volume.data["vol-0a1b2c3d"]`: `iops`, `type`
Merged code not applied yet: apply the default branch's plan, which makes 2 changes:
• update `aws_security_group.web`: `tags`, `tags_all`
• create `aws_s3_bucket.logs`
```

Text of the payload `TestFormatSlack/drift` holds, 2026-12-15.

## Send to a custom webhook

`webhook` sends individual JSON `POST` requests to `url_file`. Add `secret_file` (`>= 32` random bytes, e.g. `openssl rand -hex 32`) to sign deliveries with HMAC-SHA256:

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

```
POST /hooks/WEBHOOK_SECRET_PATH
X-Writ-Event: applied
X-Writ-Delivery: 7I6SLPEAKTWGIFMADEROJEITY4
X-Writ-Timestamp: 1795160293
X-Writ-Signature-256: sha256=ae0888cb67b721f4e0ae95b08347ff29938245b3e87c5f485a13d2b4ad4fd00b

{"format":"writ.notification/v0","id":"7I6SLPEAKTWGIFMADEROJEITY4","event":"applied","stack":"app","env":"prod","status":"applied","summary":"applied: 3 added, 0 changed, 0 destroyed", ...}
```

Excerpt of a real run, 2026-11-20. Schema: [JSON output](../cli/json-output.md).

### Verify the signature

`X-Writ-Signature-256` is `sha256=` plus lowercase hex HMAC-SHA256 of `<X-Writ-Timestamp>.<raw body>` (recomputed on retries). Verify raw bytes in constant time and reject timestamps over 5 minutes off:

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
| `drift` | Drift starts, clears (after a prior alert), or a check fails. `drift_mode` defaults to `on-change` (or `every-check`). A check that finds only merged code not applied yet isn't drift: it sends nothing, or a clear after drift outside OpenTofu. |
| `plan-failed` | Default-branch plan ends `failed` or `refused` (check CI for branch failures). |
| `apply-failed` | Apply ends `failed`. |
| `applied` | Apply adds, changes, destroys, imports, or forgets at least one resource. |
| `outside-write` | Reads an S3 state serial Writ didn't write (once per serial, up to [30 minutes](../concepts/how-writ-works.md#the-state-index) after the write; ignores untracked MR stacks). |
| `ready-to-apply` | Saves a default-branch plan with changes (once per stack, env, commit, and source digest). |

Filter with `envs` (names or `"*"`) and `stacks` ([stack patterns](../server/config.md#stack-patterns)); omit either to match all. Subscribing to `drift` without a `drift` block warns on `--check`.

## Delivery and retries

- **Queue:** Async 128-event in-memory queue per notifier (overflow drops events as failed; unsent events don't persist across restarts).
- **Retries:** Network errors, temporary DNS errors, `429`, and `5xx` retry at 1s, 4s, 16s, 1m, and 3m (`Retry-After` extends up to 5m). Other `4xx`, `3xx` redirects, `tls:`, and `dns: no such host` fail immediately.
- **Limits:** 10s timeout, 16 KiB body, 4 KiB discarded response; `https://` only (or loopback `http://` for tests), no embedded credentials.
- **Files and network:** `url_file` and `secret_file` load once at startup and must stay unreadable by `provider_uids`. Deliveries come from `writ serve` directly, so `HTTPS_PROXY` applies and environment `egress` lists don't.

## Check the setup

`writ serve --check` validates `url_file` and `secret_file` and prints delivery counts (non-fatal if the database is unreachable). Add `--notify-test` to send a `test` event and fail on error:

```
notify: ops (webhook) hears applied drift in prod for payments/**, drift on-change; 0 delivered, 0 failed
notify: ops: test message sent
```

Real run, 2026-11-20. **Settings > Notifications** and `GET /v1/config` (`notifiers`) show counts and last errors without exposing URLs, secrets, or paths.

## Troubleshooting

| Problem | Fix |
| --- | --- |
| `tls:` or `dns:` failure | Check certificate, HTTPS listener, or hostname. TLS and `no such host` don't retry. |
| Fails on redirect | Redirects (`3xx`) fail. Put the final URL in `url_file`. |
| File edits ignored | `url_file` and `secret_file` load at startup. Restart `writ serve`. |
| Missing events under load | 128-event queue overflowed. Check **Settings > Notifications**. |
| Ignores env `egress` | Sent by `writ serve`, so `HTTPS_PROXY` applies instead of `env.egress`. |

## Next steps

- [Server config: notify](../server/config.md#notify): complete `notify` key reference.
- [Drift checks](../use/drift.md): schedule drift checks.
- [JSON output](../cli/json-output.md): `writ.notification/v0` schema.
