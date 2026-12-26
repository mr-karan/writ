# Deploy and operate writ serve

Run `writ serve --config FILE` with Postgres for a team server, or `writ serve --dev` for single-user local work ([Quick start](../get-started/quick-start.md)). See [How Writ works](../concepts/how-writ-works.md) for the plan and apply lifecycle.

Requires a Linux host with Postgres, a config file such as `/etc/writ/serve` ([Server config](config.md)), `provider_uids` and a `tofu` block ([Run isolation and egress](run-isolation.md)), and a verified `writ` binary, container image, or Nix package ([Install](../get-started/install.md)).

## Run a team server

### 1. Configure Postgres

Set `database = "postgres://..."` with Unix-socket peer auth, `?passfile=/path/to/pgpass`, or `PGPASSFILE`. Never put a password in the URL.

`writ serve` stores control plane rows and the newest 20 HTTP-backend state versions per `stack@env` in Postgres schema `writ_control` (S3-backend stacks store state in S3). Postgres timeouts are `5s` connect, `10s` statement, `5s` lock, and `15s` idle in transaction; `--dev` SQLite uses a `5s` busy timeout.

### 2. Validate and start

```sh
writ serve --config /etc/writ/serve --check
writ serve --config /etc/writ/serve
```

- `--check` validates config, prints team grants, checks `tofu version`, probes `provider_uids` isolation and metadata blocking, and reads notifier counts (ignoring an unreachable or unmigrated DB). It skips Git hosts and OIDC issuers; pass `--notify-test` to test [notifiers](../ci/notifications.md#check-the-setup). Without `CAP_SETUID`, it warns that isolation wasn't checked.
- Startup runs schema migrations in one transaction, fetches every OIDC issuer's discovery doc and JWKS (failing if unreachable), and logs JSON to stdout.
- `SIGTERM` interrupts running applies and waits for them ([Stop during an apply](#stop-during-an-apply)), drains in-flight requests for up to 30s, and marks unfinished plans `failed`.

### Run in a container

The [container image](../get-started/install.md#the-container-image) (`ghcr.io/mr-karan/writ:0.2.9`) bundles `writ` and OpenTofu 1.13.9, with no shell or `git` (team servers read GitHub and GitLab over HTTPS and need `git` only for `git::https://` modules).

It runs as UID 65532, so set `listen` above port 1024 (such as `"0.0.0.0:7340"`) behind a TLS reverse proxy:

```sh
podman run -d --name writ \
  -v ./serve:/etc/writ/serve:ro \
  -v writ-data:/var/lib/writ \
  -p 7340:7340 \
  ghcr.io/mr-karan/writ:0.2.9
```

Validate with `serve --config /etc/writ/serve --check`.

**Limits.** Running `provider_uids` inside a container is untested and requires `CAP_SETUID`, `CAP_SETGID`, `CAP_KILL`, and the host `nftables` metadata rule ([Run isolation and egress](run-isolation.md)).

### Stop during an apply

When `writ serve` gets `SIGTERM`, it interrupts each running apply. OpenTofu starts no more changes, finishes the ones it started, and writes the state it reached. The run ends `failed`; plan again to apply the rest.

Until the applies end, `writ serve` logs the runs it waits for, serves reads and the HTTP state backend, lets people sign out and admins end sessions, returns `503` for new work, and starts no plans or drift checks of its own. It kills an OpenTofu that still runs after 2 hours. A second signal stops Writ at once. If its listener fails, `writ serve` also waits for the running applies before it exits, but serves nothing.

Do not start another `writ serve` on the same database until the old one has exited: it fails the running applies, releases their locks, and refuses the state they write. If Postgres runs on the same host, set `After=postgresql.service` in Writ's unit, so that systemd stops Writ first and Postgres can still store that state.

Your service manager has a stop timeout of its own. When it passes, Writ and OpenTofu are killed as after a second signal. The state then lacks what was still changing, and plans of the stack can fail with `no secret set` until someone runs [`writ state adopt`](../use/adopt-state.md). Set the timeout longer than your slowest resource takes to change:

| Service manager | Set | Default |
| --- | --- | --- |
| systemd | `TimeoutStopSec` and `KillMode=mixed` | `90s`, `control-group` |
| Podman, Docker | `--stop-timeout` on `run` | `10s` |
| Nomad | `kill_timeout` in the task, `max_kill_timeout` in the client's config, which caps it, and `progress_deadline` in the job's `update` block, which must be longer than `kill_timeout` | `5s`, `30s`, `10m` |

```ini
[Service]
KillMode=mixed
TimeoutStopSec=1h
```

`KillMode=mixed` sends `SIGTERM` to `writ serve` alone. The default sends it to OpenTofu and its providers too. A provider then ends in the middle of a change, and the state lacks what that change created.

With `egress_mode = "off"`, a run reaches its HTTP state at `url`, so keep your reverse proxy routing to Writ until it exits. `/healthz` returns `200` until then.

## Local dev mode

Run `writ serve --dev` for single-user SQLite mode ([Quick start](../get-started/quick-start.md), [dev defaults](config.md#writ-serve---dev-defaults)). Remote CLI commands discover it automatically.

> **Warning:** `--dev` runs OpenTofu as your user (isolated filesystem on Linux, shared network; full user filesystem elsewhere). Plan only trusted stacks.

## Back up Writ

Back up **both** Postgres and the state keys.

### 1. Control database

```sh
pg_dump --format=custom --file=writ-$(date -u +%Y%m%dT%H%M%SZ).dump "postgres://writ@/writ?host=/run/postgresql"
```

Under `--dev`, back up `~/.local/share/writ/dev` (`control.db` and `keys/`).

### 2. State keys offline

`state_key`, environment `key` files, and `previous_state_keys` [seal](../concepts/glossary.md) (encrypt) HTTP state, saved plans, and secret sets. Store encrypted offline copies separately from Postgres dumps; each dump requires the keys that opened its data ([Rotate or merge state keys](rotate-state-keys.md)).

### 3. Configure retention (optional)

Hourly cleanup expires plans past `plan_ttl` and prunes expired CI token `jti`s. Defaults keep completed plans for `90d` and audit rows `"forever"`:

```hcl
retention {
  audit = "400d"
  plans = "30d"
}
```

`retention.plans` removes older terminal plans and their events while keeping plans referenced by runs. `retention.audit` removes older audit rows. Set either to `"forever"` to disable.

## Upgrade and downgrade

Never run two `writ serve` nodes against one database.

1. Confirm no apply is running (`/ui/runs` or `writ runs --remote`) and run `pg_dump`.
2. Validate config with the new binary:

   ```sh
   /path/to/new/writ serve --config /etc/writ/serve --check
   ```

3. Stop the old node, swap the binary or image, and start the new one:

   ```sh
   systemctl stop writ-serve
   # replace binary or update image
   systemctl start writ-serve
   ```

4. Check health:

   ```sh
   curl -sS https://writ.example.com/healthz
   ```

   ```json
   {"format":"writ.health/v0","ok":true,"database":true,"issuers":[],"diagnostics":[]}
   ```

   Real run, 2026-11-16 (a team server lists issuers under `issuers`).

**Downgrade:** older binaries fail on newer schemas. Restore your pre-upgrade dump first.

## Troubleshooting

| Problem | Fix |
| --- | --- |
| Second `writ serve --dev` won't start | Pass `--data DIR` and `--listen 127.0.0.1:0`. |
| Issuer fetch fails on startup | Check DNS, HTTPS access, and `ca_file`. |
| `--check` refuses `tofu` without `provider_uids` | Set `provider_uids` ([Run isolation](run-isolation.md)). |
| Two nodes share one DB | Stop the extra node; nodes fail other PIDs' runs every minute. |
| Schema version error on startup | Confirm binary isn't older than DB; check `writ_control` perms. |
| In-flight runs `failed` after restart | Expected; tokens revoked and HTTP locks released. Re-plan. If the plan creates objects that exist or fails with `no secret set`, the apply was killed: [set a longer stop timeout](#stop-during-an-apply). |
| Pending `writ login` fails after restart | Pending handles live in memory; re-run `writ login`. |

## Next steps

[Sign in and access](sign-in-and-access.md) · [AWS credentials](aws-credentials.md) · [Run isolation](run-isolation.md) · [Repositories](repositories.md) · [Server config](config.md) · [Platforms and limits](../get-started/limits.md)
