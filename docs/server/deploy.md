# Deploy and operate writ serve

Run `writ serve --config FILE` for a team server backed by Postgres (or `writ serve --dev` for single-user local work), then back up, upgrade, and recover it cleanly. See [How Writ works](../concepts/how-writ-works.md) for the plan and apply lifecycle.

## Before you begin

- A Linux host with Postgres (for a team deployment).
- A server config file, such as `/etc/writ/serve` ([Server config](config.md)).
- A `provider_uids` range and `tofu` block for OpenTofu runs ([Run isolation and egress](run-isolation.md)).
- A verified `writ` binary, container image, or Nix package ([Install](../get-started/install.md)).

## Run a team server

### 1. Configure Postgres

A team's `writ serve` stores all control plane records and HTTP-backend state (retaining the newest 20 versions per `stack@env`) in Postgres schema `writ_control`. S3-backend stacks store their state in S3.

Set `database = "postgres://..."` using Unix-socket peer authentication, `?passfile=/path/to/pgpass`, or `PGPASSFILE`. Never put a Postgres password in the `database` URL.

| Database | Timeouts |
| --- | --- |
| Postgres | 5s connect, 10s statement, 5s lock, 15s idle in transaction |
| SQLite (`--dev`) | 5s busy |

### 2. Validate the config and start

```sh
writ serve --config /etc/writ/serve --check
writ serve --config /etc/writ/serve
```

`--check` validates the config, prints team grants, verifies `tofu version`, probes `provider_uids` isolation (including EC2 metadata blocking), and reads notifier delivery counts from Postgres (ignoring an unreachable or unmigrated database). It contacts no Git host or OIDC issuer, and sends test notifications only with `--notify-test` ([Configure notifications](../ci/notifications.md#check-the-setup)). When run as an unprivileged user, UID switching prints a warning:

```
config /var/tmp/writ-s17/tmp.eSdEbz0YlP/serve: ok
url: https://writ.example.com
providers run as: uids 61000-61063, one for each running plan
tofu: /nix/store/60vqi4v8n11afd5ks89j1kn7pgwfrww5-opentofu-1.13.9/bin/tofu is OpenTofu 1.13.9: ok
warning[usage]
  isolation not checked: run writ as provider uid 61000: fork/exec /nix/store/a3k9grqxjk9dxgmzrvs2v57yx454ygqw-writ-f5f8f09/bin/.writ-wrapped: operation not permitted; writ serve checks its capabilities at start
```

Excerpt of a real run, 2026-11-16.

At startup, `writ serve` runs schema migrations in a single transaction, fetches every OIDC issuer's discovery document and JWKS (failing if any is unreachable), and logs JSON decisions to stdout. On `SIGTERM`, it stops accepting requests, drains in-flight requests for up to 30 seconds, and marks unfinished plans `failed`.

### Run in a container

The [container image](../get-started/install.md#the-container-image) (`ghcr.io/mr-karan/writ:0.1.12`) has `writ` and OpenTofu 1.13.9, and no shell or `git`. Team servers fetch GitHub and GitLab repositories over HTTPS and need no `git` unless stacks clone `git::https://` modules.

Because it runs as non-root UID 65532, set `listen` above port 1024 (such as `"0.0.0.0:7340"`) and terminate TLS at a reverse proxy:

```sh
podman run -d --name writ \
  -v ./serve:/etc/writ/serve:ro \
  -v writ-data:/var/lib/writ \
  -p 7340:7340 \
  ghcr.io/mr-karan/writ:0.1.12
```

Validate a config with `serve --config /etc/writ/serve --check`.

**Limits.** Running a team server with `provider_uids` inside a container hasn't been tested. Doing so requires `CAP_SETUID`, `CAP_SETGID`, `CAP_KILL`, and the host `nftables` metadata rule ([Run isolation and egress](run-isolation.md)).

### Run on NixOS

Import `nixosModules.writ-serve` from the flake (or [`deploy/nixos/writ-serve.nix`](../../deploy/nixos/writ-serve.nix)) to run `writ serve` as a hardened `writ` system user backed by local peer-authenticated Postgres:

```nix
{
  inputs.writ.url = "github:mr-karan/writ";
  outputs = { nixpkgs, writ, ... }: {
    nixosConfigurations.control = nixpkgs.lib.nixosSystem {
      system = "x86_64-linux";
      modules = [
        writ.nixosModules.writ-serve
        {
          services.writ-serve = {
            enable = true;
            configFile = ./serve;         # database: "postgres://writ@/writ?host=/run/postgresql"
            bindPrivilegedPort = true;    # listen on 443
            providerUids = "61000-61063"; # the config's provider_uids
          };
        }
      ];
    };
  };
}
```

> **Warning:** with `providerUids` set on a host that enables `networking.nftables`, the module adds its rule there, and `networking.nftables` flushes every other table when it loads.

When `providerUids` is set, the module:

- grants `CAP_SETUID`, `CAP_SETGID`, and `CAP_KILL`, and creates `/var/lib/writ-tofu`;
- installs the EC2 metadata firewall rule into `networking.nftables` when enabled, or through the `writ-serve-metadata-firewall` unit;
- sets `Delegate=yes` and leaves `ProtectControlGroups` off for per-run cgroups;
- allows user, mount, PID, and IPC namespaces, plus network namespaces for `egress_mode` `report` and `enforce`, and enables `ProtectKernelTunables` only on Linux 7.2+;
- puts Nix's `git` on `PATH` and runs `writ serve --check` in `ExecStartPre`.

**Limits.** The NixOS module has been validated against a sample config and built packages, not yet booted on a live NixOS host.

## Run locally with writ serve --dev

`writ serve --dev` runs the same API and server code on loopback with SQLite and no external issuer. Start it in one terminal:

```
$ writ serve --dev --config dev.hcl
writ serve --dev: http://127.0.0.1:7340, for alice only
data: /home/alice/.local/share/writ/dev (control.db, state/, keys/)
OpenTofu runs get PATH=/usr/local/bin:/usr/bin:/bin and this shell's TF_VAR_ variables, and no other variable of this shell.
control UI: http://127.0.0.1:7340/ui/login/dev?code=57CK-7N7L (works once, for 10 minutes; writ ui prints another)
ready in 400 ms
```

Check your access in a second terminal:

```
$ writ whoami
http://127.0.0.1:7340 (from the dev control plane), dev token of alice (dev)
teams: dev
*  **  read plan apply approve override adopt admin  create update replace delete data-loss
```

Real run, 2026-11-16, with a `tofu` block setting the binary, plugin cache, and scratch directory.

- Remote CLI commands discover a running `writ serve --dev` automatically ([Using the CLI](../cli/using-the-cli.md)). No command starts one implicitly.
- Dev mode has no approval rules, so plans end `approved` and `writ apply --remote ID` applies them immediately.
- Defaults for storage, listen address, identity, environments, credentials, and isolation are in [Server config: writ serve --dev defaults](config.md#writ-serve---dev-defaults).

> **Warning:** dev mode runs OpenTofu as your user. On Linux, runs can't read your other files but share your network; elsewhere, OpenTofu has your user's filesystem access. Plan only stacks you trust with that access.

## Back up Writ

Back up **both** Postgres and every environment's state key file.

### 1. Back up the control database

```sh
pg_dump --format=custom --file=writ-$(date -u +%Y%m%dT%H%M%SZ).dump "postgres://writ@/writ?host=/run/postgresql"
```

Under `writ serve --dev`, back up the entire data directory (`~/.local/share/writ/dev`, containing `control.db` and `keys/`).

### 2. Back up every environment's state key offline

Each `env.*.key` (32 random bytes) [seals](../concepts/glossary.md) (encrypts with the environment's key) HTTP-backend states, saved plans, and secret sets. Store encrypted offline copies separately from Postgres backups. Losing a key permanently prevents reading that environment's sealed states, secret sets, and saved plans.

### 3. Configure retention (optional)

Every hour, `writ serve` marks plans past `plan_ttl` as `expired`, prunes expired CI token `jti`s, and prunes closed apply idempotency keys older than 25 hours.

By default, completed plans are kept for 90 days and audit rows forever. Add a `retention` block to change either:

```hcl
retention {
  audit = "400d"
  plans = "30d"
}
```

`retention.plans` deletes `no-changes`, `refused`, `failed`, `expired`, `superseded`, and `rejected` plans (and their events) older than the duration unless referenced by an approval or run. `retention.audit` deletes older audit rows. Set either to `"forever"` to keep every row.

## Upgrade writ serve

### 1. Check for running applies and back up

Check `/ui/runs` or `writ runs --remote` to make sure no apply is running, then run `pg_dump`.

### 2. Validate your config with the new binary

```sh
/path/to/new/writ serve --config /etc/writ/serve --check
```

Fix any removed settings or warnings before stopping the running server.

### 3. Stop the old node and start the new binary

Never run two `writ serve` processes against one database. Stop the service, replace the binary, image, or NixOS generation, and start it again:

```sh
systemctl stop writ-serve
# replace binary or update image / NixOS configuration
systemctl start writ-serve
```

On startup, the new binary applies pending migrations in Postgres schema `writ_control` in one transaction and fetches OIDC discovery and JWKS documents.

### 4. Verify health

```sh
curl -sS https://writ.example.com/healthz
```

Expected output:

```json
{"format":"writ.health/v0","ok":true,"database":true,"issuers":[],"diagnostics":[]}
```

Output of a real run, 2026-11-16 (a team server lists each issuer under `issuers`).

## Downgrade

Starting an older `writ` binary against a database migrated by a newer version fails immediately. Restore your pre-upgrade Postgres dump before rolling back.

## Troubleshooting

| Problem | Fix |
| --- | --- |
| A second `writ serve --dev` refuses to start | Pass `--data DIR` and `--listen 127.0.0.1:0` for a separate instance. |
| Startup fails fetching an issuer | Check DNS, HTTPS connectivity, and `ca_file` for every OIDC issuer. |
| `--check` refuses `tofu` without `provider_uids` | Set `provider_uids` ([Run isolation and egress](run-isolation.md)). |
| Two `writ serve` nodes share one database | Stop the extra node at once. Every minute, each node fails in-flight runs owned by other process IDs. |
| Startup fails with a schema version error | Confirm you aren't running an older binary against a newer database, and check Postgres permissions on `writ_control`. |
| In-flight plans or applies marked `failed` after restart | Expected recovery; Writ revokes their state tokens and releases HTTP state locks automatically. Re-plan and apply. |
| Pending `writ login` prompts fail after restart | Pending login handles live in memory; run `writ login` again. Existing sessions in Postgres stay valid until `session_ttl`. |

## Next steps

- [Sign in and access](sign-in-and-access.md): configure OIDC sign-in, teams, grants, and sessions.
- [AWS roles, credentials, and S3 state](aws-credentials.md) and [Run isolation and egress](run-isolation.md).
- [Add a repository](repositories.md): connect GitHub or GitLab repositories.
- [Server config](config.md): full configuration key reference.
- [Supported platforms and limits](../get-started/limits.md): platform coverage and limits.
