# Security model

Writ's one rule: **cloud credentials and state encryption keys stay on `writ serve`, never in CI pipelines or on developer laptops.** Planning an unmerged branch runs provider and module code, so Writ layers defenses across identity, masking, sandboxing, policy, and state integrity.

## Thirteen layers Writ enforces

| # | Layer | What it does | Detail |
| --- | --- | --- | --- |
| 1 | No cloud credentials in CI | CI jobs authenticate with single-use OIDC tokens (`WRIT_ID_TOKEN`), checked strictly (`RS256` or `ES256`, exact `iss`, single `aud`, `jti` replay). Identity provider errors map to fixed refusals, never the provider's text. AWS credentials and state keys never leave `writ serve`. | [API](../server/api.md) |
| 2 | A short-lived STS session per run | Each run gets a loopback STS session for `plan_role` or `apply_role`, 15 minutes long by default and renewed while the run lasts, with `SourceIdentity` for CloudTrail. `stack_roles` gives a stack its own roles, and `aws.session_tags` tags the session with its stack, env, run kind, and plan for ABAC policies. Credentials expire on their TTL; Writ doesn't revoke them one by one. | [AWS roles and credentials](../server/aws-credentials.md) |
| 3 | Dedicated provider UIDs and a metadata firewall | Concurrent runs get distinct UIDs from `provider_uids`, with no supplementary groups, `no_new_privs`, and a non-dumpable server. `nftables` drops `169.254.169.254` and `fd00:ec2::254`, tested by `writ serve --check`. | [Run isolation and egress](../server/run-isolation.md) |
| 4 | Linux user, mount, PID, and IPC namespaces | A read-only `pivot_root` `tmpfs` with empty capabilities and no `data`, keys, database files, shells, `ssh`, or `hg`. Commits are blob-verified, and symlinks, JSON, and `.terraform` are refused. | [Run isolation and egress](../server/run-isolation.md) |
| 5 | One secret-masking boundary | One mask writes every run output (plans, diagnostics, logs, state index rows) using sensitive marks, a value sweep, secret-like names, and a key allow-list. Raw state JSON never leaves a run unmasked. | [Secrets and the mask](../server/secrets.md) |
| 6 | Sealed, immutable saved plans | A person applies the exact saved plan for the merged code. Writ seals saved plans and HTTP states per environment with AES-256-GCM and refuses stale or expired plans. | [What the plan ID covers](how-writ-works.md#what-the-plan-id-covers) |
| 7 | Server grants and Rego policies | Server config controls teams, grants, and policy. Rego reads the masked plan in a bounded subprocess with a built-in allow-list. | [Policy reference](../policies/reference.md) |
| 8 | Apply requires a person and a default-branch plan | Writ checks the apply grant for the stack, environment, and risk classes. The saved plan must match the current default branch sources. | [Plan and apply](../use/plan-and-apply.md) |
| 9 | Synchronous audit logging | Every API, UI, and state request, except `/healthz`, `/v1/server`, and per-IP `429`s, commits an audit row before it responds (5-second timeout, else `503`). Audit reads hide client IPs and state hashes and withhold refusal reasons. | [Audit log](../use/audit-log.md) |
| 10 | Drift checks and outside-write detection | Scheduled drift checks find cloud changes and out-of-band S3 state writes, and block applies until someone with `adopt` runs `writ state adopt`. | [Drift checks](../use/drift.md) |
| 11 | Rate limits and execution deadlines | Per-IP and per-principal rate limits, bounded concurrency, and plan and apply timeouts. | [API](../server/api.md) |
| 12 | Per-run egress proxy | With a `tofu` block, each run's only exit is Writ's proxy, which refuses metadata, loopback, and link-local addresses. Under `egress_mode = "report"`, the default, it records every other destination. Under `"enforce"`, it allows only `env.egress` and also refuses wildcard-matched private IPs. | [Run isolation and egress](../server/run-isolation.md) |
| 13 | Per-step cgroup limits and a seccomp filter | `run_memory` (no swap), `run_pids`, `run_cpus`, `run_scratch`, and a seccomp filter against mount, namespace, `ptrace`, keyring, `bpf`, `userfaultfd`, `io_uring`, and kernel module calls. The limits need a delegated cgroup and the filter Linux 4.14+ on amd64 or arm64; `--check` says when either is off. | [Run isolation and egress](../server/run-isolation.md) |

Other boundaries:

- **Carriers:** browser cookies aren't accepted on `/v1/`, and CLI bearer tokens can't open `/ui/`. `/ui/` sets a strict CSP and checks cross-origin requests ([Sign-in and access](../server/sign-in-and-access.md)).
- **Webhooks:** a delivery is verified by the pinned repository's secret in constant time (or a `whsec_` signature with a 5-minute replay window), its body is ignored, and every failure gets the same `401` ([API](../server/api.md)).
- **Encryption at rest:** HTTP state, saved plans, and secret sets use AES-256-GCM with keys derived from the shared `state_key` or an environment's own `key`. The associated data binds each blob to its environment and stack. Every apply seals its mask's known secrets with the state. Adopt a state without a secret set before applying. See [Adopt existing state](../use/adopt-state.md).
- **Notifications** carry only fixed wording, names, counts, and error classes, go to `https://` only with no redirects, and their `url_file` and `secret_file` are checked unreadable by `provider_uids` ([Notifications](../ci/notifications.md)).

## Review on the Git host

Writ checks the default branch's sources and leaves review enforcement to your Git host. A direct push or an administrator bypass can produce an applicable plan. Writ allows the same person to author, merge, and apply a change if the Git host permits the merge and the person has the apply grant.

Protect the default branch, block direct pushes and bypasses, and require review before merge. Follow the setup for your Git host. [GitHub branch protection](../ci/github-actions.md#protect-the-default-branch) and [GitLab branch protection](../ci/gitlab-ci.md#protect-the-default-branch).

## Who holds what

| Party | Cloud credentials | State key and saved plans | Proof of identity |
| --- | --- | --- | --- |
| Developer laptop | None (except local `writ import bulk`) | None | `writ login` bearer token (`cli` carrier, 12h default) |
| Browser (Control UI) | None | None | `HttpOnly` `SameSite=Lax` `__Host-` cookie (`browser` carrier) |
| CI job | None | None | Single-use OIDC JWT (`WRIT_ID_TOKEN`) |
| `writ serve` (plan) | The stack's `plan_role` (env or `stack_roles`) via STS | Reads sealed state | Host AWS identity + verified OIDC/session |
| `writ serve` (apply) | The stack's `apply_role` (env or `stack_roles`) via STS | Locks/writes sealed state, opens sealed plan | Saved plan ID + personal apply grant + policy decision |

## Rate limits and execution bounds

Per-IP, per-principal, webhook, concurrency, and timeout defaults live in [API](../server/api.md). Per-step cgroup, scratch, and stdout/stderr caps (`64 MiB`) live in [Run isolation and egress](../server/run-isolation.md), and pending `writ login` handle limits live in [Sign-in and access](../server/sign-in-and-access.md).

## Known limits and assumptions

- **Host root and the server operator are trusted.** Access to the control database and a state key can decrypt data sealed with that key. Host root can also assume the configured AWS roles.
- **`plan_role` scope is your job.** Keep `plan_role` strictly read-only in AWS IAM. Writ chooses which role a run assumes; IAM decides what that role can do.
- **S3 state isolation is IAM's job.** IAM policies, not Writ grants, isolate S3 keys across stacks within one env.
- **Egress defaults to `report`, which records but doesn't restrict.** Under `off`, runs and the provider install share the host's network, apart from the metadata rule for provider UIDs, so code a commit chose can reach anything the host reaches. Under `enforce`, an allowed host can still carry data out: `*.amazonaws.com` allows any S3 bucket, and the proxy decides by host and port, not URL or content ([Run isolation and egress](../server/run-isolation.md)).
- **Cgroup and scratch bounds are partial.** `run_memory`, `run_pids`, and `run_cpus` apply only when `writ serve` runs alone in a cgroup delegated to its user; otherwise it warns and runs steps without them. `run_scratch` is polled, not enforced by the kernel: it bounds a runaway or careless run, not one that hides what it uses on disk, and a filesystem quota is the hard bound. Disk I/O bandwidth isn't capped ([Run isolation and egress](../server/run-isolation.md)).
- **The mask has gaps.** Unmarked secrets in unmarked attributes, hashed values under `nonsensitive()`, and line-wrapped unmarked base64 aren't masked ([Secrets and the mask](../server/secrets.md)).

Platform requirements are in [Supported platforms and limits](../get-started/limits.md).

## Next steps

- [Run isolation and egress](../server/run-isolation.md): configure `provider_uids`, `nftables`, cgroups, and egress.
- [Secrets and the mask](../server/secrets.md): masking rules and known gaps.
- [API](../server/api.md): token checks, rate limits, and API defenses.
- [`SECURITY.md`](../../SECURITY.md): private security reporting.
