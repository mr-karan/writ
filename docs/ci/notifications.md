# Configure notifications

Send Slack or Mattermost messages, or signed JSON webhooks, when a stack drifts, a plan or apply fails, an apply succeeds, a state is written outside Writ, or a plan needs approval. Add one `notify` block per destination to `/etc/writ/serve`.

Notifications never include secrets, plan diffs, diagnostic text, or credentials. They carry only Writ's fixed wording, stack and environment names, counts, error classes (such as `provider` or `usage`), and a link to the control UI page.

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

### What a Slack or Mattermost message shows

Each message is one attachment, which both Slack and Mattermost render:

- A colored bar: red for a failed plan or apply and a state written outside Writ, amber for drift and a plan waiting for approval, green for an apply that succeeded and drift that cleared, grey for a rejected plan and a test message.
- A title such as "Apply failed" or "Plan waiting for approval", linked to the event's page in the control UI. Without the control UI, the title has no link.
- A sentence or two of context:

  | Event | Context |
  | --- | --- |
  | `outside-write` | The serial, that plans for this stack can't be approved until someone [adopts the state](../use/adopt-state.md), and the `writ state adopt` command to run. |
  | `drift` | How many changes were made outside OpenTofu and how many the code would make, or that the state matches the code again. |
  | `approval-needed` | Who made the plan and how many approvals it needs. |
  | `plan-failed`, `apply-failed` | The first error's class, such as `provider`, and that the details are on the plan or run page. |
  | `rejected` | Who rejected the plan. The reason stays on the plan page. |

- Short fields for the facts the event has: stack, environment, who started it, the plan and run as 8-character IDs, the changes (`+2 ~1 -0` for an apply), and a plan's risks.
- A footer of "Writ" and the host of the server's `url`, with the event's time.

The attachment's `fallback`, such as `Apply failed: app@prod`, is the text of push and desktop notifications. The message has no top-level `text`, so Mattermost doesn't print the same line twice.

Writ escapes `<`, `>`, and `&`, collapses newlines to spaces, and puts stack, environment, and display names in inline code, so an untrusted name can't add a link, a mention, or formatting. An `outside-write` message:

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
| `drift` | Stack transitions from clean/unchecked to drifted, or from drifted back to clean. Set `drift_mode = "every-check"` to alert on every drifted check (failed checks don't flip state, and applies between two drifted checks don't reset the default `on-change` mode). |
| `plan-failed` | Plan ends `failed` or `refused` (summary includes the first error class). |
| `apply-failed` | Apply ends `failed` (summary includes the first error class). |
| `applied` | Apply succeeds (includes add, change, destroy, and import counts). |
| `outside-write` | Plan, adoption, or state-index refresh reads an S3 serial Writ didn't write (reported once per serial). |
| `approval-needed` | Plan ends `pending` and requires at least one approval. |
| `rejected` | A person [rejects a plan](../use/plan-and-apply.md#reject-a-plan). The summary says `plan rejected: N changes`; `started_by` is the person who rejected it. The reason is left out, since it's free text: the plan's page shows it. |

Filter notifiers with `envs` (environment names or `"*"`) and `stacks` ([stack patterns](../server/config.md#stack-patterns)); omit either to match all. Subscribing to `drift` without a `drift` block emits a warning on `--check`.

## Delivery and retries

Each notifier has its own 128-event in-memory queue and background sender, so slow receivers never block plans or applies:

- **Retries:** Timeouts, connection errors, temporary DNS failures, `429`, and `5xx` retry at 1s, 4s, 16s, 1m, and 3m. A `Retry-After` header on `429` extends the delay up to 5 minutes (and paces the next queued event if retries exhaust). Other 4xx statuses fail immediately.
- **Immediate operator errors:** Untrusted, expired, or mismatched TLS certificates, plaintext HTTP on an HTTPS URL, and nonexistent hostnames fail immediately with explicit `tls:` or `dns:` errors.
- **Bounds:** 10-second per-attempt timeout, 16 KiB max request body, 4 KiB max response read (discarded).
- **Target rules:** URLs must be `https://` (or loopback `http://` for tests) with no embedded credentials. Redirects (`3xx`) fail.
- **Queue overflow:** When all 128 slots are full, new events drop with a log warning and count as failed on the next flush.
- **Restarts:** `url_file` and `secret_file` are read once at startup; restart `writ serve` after changing them. Unsent queued events don't persist across restarts.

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
