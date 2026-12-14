# Security model

Cloud credentials and state keys stay on `writ serve`, never in CI or on laptops. Because planning an unmerged branch executes provider and module code, Writ layers defenses across identity, isolation, masking, policy, and state.

## Thirteen layers Writ enforces

| # | Layer | Protection | Detail |
| --- | --- | --- | --- |
| 1 | No CI cloud keys | Single-use OIDC JWTs (`WRIT_ID_TOKEN`, `RS256`/`ES256`, exact `iss`, single `aud`, `jti` replay); fixed refusal text. | [API](../server/api.md) |
| 2 | Short-lived STS | Loopback `plan_role`/`apply_role` sessions (15m default, auto-renewed) with `SourceIdentity`, `stack_roles`, and `aws.session_tags`. | [AWS credentials](../server/aws-credentials.md) |
| 3 | UIDs & firewall | Dedicated `provider_uids` (`no_new_privs`, non-dumpable server) plus `nftables` blocking `169.254.169.254` and `fd00:ec2::254`. | [Run isolation](../server/run-isolation.md) |
| 4 | Linux namespaces | User/mount/PID/IPC namespaces, read-only `pivot_root` `tmpfs`, blob-verified commits, no shells, keys, symlinks, or `.terraform`. | [Run isolation](../server/run-isolation.md) |
| 5 | Single mask | Filters every plan, log, diagnostic, and state index row via sensitive marks, value sweeps, secret names, and key allow-list. | [Secrets](../server/secrets.md) |
| 6 | Sealed saved plans | AES-256-GCM [sealed](glossary.md) (encrypted with the environment's key) plans and HTTP states; stale or expired plans refused. | [Plan ID](how-writ-works.md#what-the-plan-id-covers) |
| 7 | Server policy | Server config owns teams, grants, and Rego policies, run in a bounded subprocess with allow-listed built-ins. | [Policy reference](../policies/reference.md) |
| 8 | Human apply gate | Applies require a personal grant (stack, env, risk classes) and a saved plan matching the default-branch head. | [Plan and apply](../use/plan-and-apply.md) |
| 9 | Synchronous audit log | Commits before answering API, UI, and state requests (5s timeout, else `503`), skipping `/healthz`, `/v1/server`, and per-IP `429`s; reads hide IPs, hashes, and refusal reasons. | [Audit log](../use/audit-log.md) |
| 10 | Drift & adoption | Scheduled drift checks catch cloud edits and outside S3 writes, blocking applies until `writ state adopt`. | [Drift checks](../use/drift.md) |
| 11 | Rate limits | Per-IP and per-principal limits, concurrency caps, and plan/apply timeouts. | [API](../server/api.md) |
| 12 | Egress proxy | Blocks metadata, loopback, and link-local IPs; defaults to `egress_mode = "report"`, restricts to `env.egress` under `"enforce"`. | [Run isolation](../server/run-isolation.md) |
| 13 | Cgroups & seccomp | Enforces `run_memory` (no swap), `run_pids`, `run_cpus`, `run_scratch`, and seccomp (Linux 4.14+ amd64/arm64; `--check` reports status). | [Run isolation](../server/run-isolation.md) |

Additional boundaries:

- **Carrier split:** cookies don't work on `/v1/`, CLI bearer tokens can't open `/ui/`, and `/ui/` enforces strict CSP and cross-origin checks ([Sign-in](../server/sign-in-and-access.md)).
- **Sealed secrets:** HTTP state, saved plans, and secret sets are AES-256-GCM sealed per environment (`state_key` or env `key`); unadopted states can't apply ([Adopt state](../use/adopt-state.md)).
- **Safe notifications:** notifications send only fixed wording, names, counts, and error classes over `https://` without redirects, and `url_file`/`secret_file` must be unreadable by `provider_uids` ([Notifications](../ci/notifications.md)).

## Review on the Git host

Writ checks default-branch sources and leaves code review to your Git host, so direct pushes or admin bypasses can still produce applicable plans (and one person can author, merge, and apply if permitted). Protect your default branch and require review before merge: [GitHub](../ci/github-actions.md#protect-the-default-branch) or [GitLab](../ci/gitlab-ci.md#protect-the-default-branch).

## Who holds what

| Party | Cloud credentials | State key & saved plans | Identity |
| --- | --- | --- | --- |
| Laptop | None (except `writ import bulk`) | None | `writ login` bearer token (`cli`, 12h) |
| Browser (`/ui/`) | None | None | `HttpOnly` `SameSite=Lax` `__Host-` cookie |
| CI job | None | None | Single-use OIDC JWT (`WRIT_ID_TOKEN`) |
| `writ serve` (plan) | Stack's `plan_role` via STS | Reads sealed state | Host AWS identity + OIDC/session |
| `writ serve` (apply) | Stack's `apply_role` via STS | Writes sealed state, opens saved plan | Plan ID + personal apply grant + policy |

## Rate limits and execution bounds

Defaults live in [API](../server/api.md) (rates, concurrency, timeouts), [Run isolation](../server/run-isolation.md) (cgroups, scratch, `64 MiB` output caps), and [Sign-in](../server/sign-in-and-access.md) (pending logins).

## Known limits and assumptions

- **Host root is trusted.** Access to the database and state key decrypts sealed data, and host root can assume configured AWS roles.
- **IAM owns role and S3 scope.** Keep `plan_role` read-only in IAM and isolate per-stack S3 keys with IAM policies.
- **Egress tradeoffs.** `report` only logs, `off` shares the host network outside the metadata firewall, and `enforce` filters by host/port rather than URL or payload (so `*.amazonaws.com` allows any S3 bucket) ([Run isolation](../server/run-isolation.md)).
- **Partial resource caps.** Cgroups need a delegated cgroup, `run_scratch` is polled rather than kernel-enforced (use filesystem quotas for hard bounds), and disk I/O isn't capped ([Run isolation](../server/run-isolation.md)).
- **Mask gaps.** Unmarked secrets in unmarked attributes, hashed `nonsensitive()` values, and line-wrapped unmarked base64 aren't masked ([Secrets](../server/secrets.md)).

See [Platforms and limits](../get-started/limits.md) for OS and feature limits.

## Next steps

- [Run isolation and egress](../server/run-isolation.md)
- [Secrets and the mask](../server/secrets.md)
- [API](../server/api.md)
- [`SECURITY.md`](../../SECURITY.md)
