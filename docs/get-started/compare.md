# Compare Writ

Writ gives teams the trust boundary and governance of a dedicated infrastructure control plane in one Apache 2.0 Go binary on your own Linux server. Cloud credentials, state encryption keys, policy checks, drift detection, and audit logs stay on hardware you control, with no seat, run, or resource metering.

## Writ vs running OpenTofu in CI (GitHub Actions and GitLab CI)

When CI jobs run `tofu` directly, every pipeline runner needs cloud write credentials, direct state access, and raw plan output in job logs. With Writ, CI jobs only send a commit SHA using an OIDC token that has no cloud permissions. `writ serve` runs OpenTofu inside a per-run Linux sandbox, holds your cloud roles on your server, and requires a signed-in teammate with an apply grant to apply each merged change.

| | Plain CI (GitHub Actions / GitLab CI) | Writ |
| --- | --- | --- |
| Where `tofu` runs | On the CI runner | On `writ serve`, in per-run Linux namespaces with a dedicated UID and metadata firewall |
| Cloud credentials | Held by CI jobs via OIDC or runner secrets ([aws]) | Never given to CI. `writ serve` assumes `plan_role` for plans and `apply_role` only when a signed-in person applies |
| Code executed | The runner's checkout, which a pull request can modify | Fetched from GitHub or GitLab by commit SHA, verified against Git blob IDs, with allow-listed module sources |
| State | Runner has direct access to S3 or GitLab-managed HTTP state ([state]) | AES-256-GCM [sealed](../concepts/glossary.md) HTTP backend with read-only plan tokens, or keep your existing `backend "s3"` |
| What gets applied | PR plan artifacts that can go stale, or unreviewed auto-apply on merge ([component]) | The exact sealed default-branch plan, refused if state, code, or a newer plan moved |
| Policy | In-pipeline checks that a pull request can edit or skip ([component]) | Server-side OPA/Rego checked at plan time and again before apply; mandatory denies cannot be bypassed |
| Drift detection | Scheduled CI jobs that fail pipelines without separating code vs console edits ([component]) | Built-in scheduled drift checks separating outside edits from pending code changes, with UI, Slack, and webhook alerts ([Drift checks](../use/drift.md)) |
| Secrets in plans and logs | Raw `tofu` output written to job logs | One mask over plans, logs, diagnostics, and state index before storage, verified by a differential test ([Secrets](../server/secrets.md)) |
| Audit log | Scattered across CI job histories | Synchronous Postgres row committed before each response, queryable from the UI, CLI, and API ([Audit log](../use/audit-log.md)) |
| Coding agents | No safe boundary between agent plans and cloud write keys | Built-in `writ mcp` lets agents inspect state and request plans without apply rights or cloud credentials ([Coding agents](../agents/agents.md)) |

Plain CI is a lighter setup when anyone who can merge already has direct cloud write access and keeping credentials in CI jobs is acceptable. Choose Writ when CI runners and merge requests must never hold cloud keys, and every production apply needs a saved default-branch plan, server-enforced policy, and a durable audit trail.

## Writ vs open-source control planes

Atlantis, OTF, and Terrakube solve parts of the same problem with different tradeoffs in footprint, isolation, and how applies are gated.

| | Atlantis | OTF | Terrakube | Writ |
| --- | --- | --- | --- | --- |
| Architecture and footprint | Single Go webhook binary | Go server + Postgres + optional agents or Kubernetes jobs | Multi-service Java/React stack + database + object store + executors | One Go binary + Postgres, with built-in control UI, CLI, and MCP server (`writ serve --dev` boots in ~100 ms on SQLite) |
| Apply boundary | Applies from PR comments before merge by default; docs note approval isn't bound to the latest plan unless extra flags or branch protection are configured | No built-in approval rule found in docs | Team approval step; binding to the saved plan is opt-in (`requireSavedPlan: true`) | Review happens on GitHub or GitLab; applies only the exact sealed default-branch plan selected by a signed-in person |
| Run isolation | Runs on the server with the host's credentials | Server/agent process or optional Kubernetes job | Executor, agents, or ephemeral Kubernetes jobs | Per-run Linux namespaces, dedicated UID from `provider_uids`, nftables metadata firewall, cgroups/seccomp, and optional egress proxy |
| Secret masking | No masking setting in server config | UI hides sensitive outputs; no plan output mask found | Fixed a sensitive attribute leak in structured output; no masking architecture documented | One mask over everything stored or shown, verified by a differential test and fuzzer |
| Coding agents and bulk import | Not found | Not found | Not found | Built-in `writ mcp` for plan-only coding agents and `writ import bulk` for existing cloud objects |

## Writ vs hosted control planes

Spacelift, HCP Terraform, env zero, and Scalr are closed-source SaaS platforms that meter users, runs, or managed resources and gate governance features like drift checks and audit logs behind upper tiers. Writ ships those features on day one under Apache 2.0 on your own server.

| | Spacelift | HCP Terraform | env zero | Scalr | Writ |
| --- | --- | --- | --- | --- | --- |
| License and hosting | Closed source SaaS; self-hosted on Enterprise ([pricing][sl-pricing]) | Closed source SaaS; Terraform Enterprise at Custom Pricing ([pricing][h-pricing]) | Closed source SaaS with optional self-hosted agents ([agents][e-agents]) | Closed source SaaS with optional self-hosted agents ([pricing][sc-pricing]) | Apache 2.0, self-hosted on your own server ([README](../../README.md)) |
| Price | Free for 2 users; Starter from $399/mo ([pricing][sl-pricing]) | Free up to 500 resources, then from $0.10/resource/mo ([plans][h-overview], [pricing][h-pricing]) | Free for 250 runs/mo; paid plans Custom ([pricing][e-pricing]) | Free for 50 runs/mo, then $0.99/run ([pricing][sc-pricing]) | Free, Apache 2.0 |
| Metering | Users and workers ([pricing][sl-pricing]) | Managed resources ([pricing][h-pricing]) | Runs on Free; custom on paid ([pricing][e-pricing]) | Runs; plans and applies both count ([pricing][sc-pricing]) | Nothing metered (unlimited users, stacks, runs, and resources) |
| Key and state custody | Third-party SaaS control plane | Third-party SaaS control plane | Third-party SaaS control plane | Third-party SaaS control plane | Cloud credentials, state, and encryption keys stay on your server |
| Policy (OPA/Rego) | Starter plan and up ([pricing][sl-pricing]) | Free capped at 1 set of 5 policies; full on Standard/Premium ([plans][h-overview]) | Included as approval policies ([approval][e-approval]) | Included on all plans ([pricing][sc-pricing]) | Included at plan and apply time, with mandatory denies and Conftest parity ([Write a policy](../policies/write-a-policy.md)) |
| Drift detection | Business plan and up ([pricing][sl-pricing]) | Standard and Premium ([health][h-health]) | Basic drift on Free (counts against 250 runs) ([pricing][e-pricing]) | Included; drift-fix runs billed ([pricing][sc-pricing]) | Included, scheduled on your server with UI, Slack, and webhook alerts ([Drift checks](../use/drift.md)) |
| Audit log | Enterprise plan ([pricing][sl-pricing]) | Premium plan ([plans][h-overview]) | Tier not stated ([pricing][e-pricing]) | Enterprise plan ([home][sc-home]) | Included, committed synchronously to Postgres before each response ([Audit log](../use/audit-log.md)) |
| State backend | Managed by platform or external | Managed by HCP Terraform | Managed by platform or external | Managed by platform or external | Sealed Postgres HTTP backend or your existing S3 buckets, with migration in either direction ([Adopt state](../use/adopt-state.md)) |
| Coding agents | Not built in | Not built in | Not built in | Not built in | Built-in `writ mcp` server with read and plan access only ([Coding agents](../agents/agents.md)) |

## Tradeoffs and scope

Writ is self-hosted software built specifically for OpenTofu on Linux with Postgres. If you want a vendor-managed SaaS control plane, commercial SLAs, or Terraform Enterprise support, a hosted platform may fit better. For full platform, forge, and scaling details, see [Supported platforms and limits](limits.md).

## Next steps

- [Quick start](quick-start.md): run `writ serve --dev` locally in four steps with no cloud account.
- [Security model](../concepts/security-model.md): trust boundaries, credential separation, and run isolation.
- [Set up GitHub Actions](../ci/github-actions.md) and [Set up GitLab CI](../ci/gitlab-ci.md): connect CI jobs without cloud keys.
- [Supported platforms and limits](limits.md): supported platforms, OpenTofu version, and operational limits.

## Sources

Every third-party detail comes from that project's own documentation, cited as read on 2026-11-15 (open-source tools) and 2026-11-16 (GitLab CI and hosted control planes). "Not found" means the cited pages did not document that capability at the time of reading.

- GitLab CI: [OpenTofu component][component], [GitLab-managed Terraform state][state], [AWS OIDC][aws], [Deployment approvals][approvals].
- Open-source control planes: Atlantis ([command requirements](https://www.runatlantis.io/docs/command-requirements), [server configuration](https://www.runatlantis.io/docs/server-configuration), [security](https://www.runatlantis.io/docs/security)); OTF ([runners](https://docs.otf.ninja/runners/), [flags](https://docs.otf.ninja/config/flags/), [issue 809](https://github.com/leg100/otf/issues/809)); Terrakube ([README](https://github.com/terrakube-io/terrakube), [templates](https://docs.terrakube.io/user-guide/organizations/templates), [PR 3406](https://github.com/terrakube-io/terrakube/pull/3406)).
- Hosted control planes: Spacelift ([pricing][sl-pricing], [OpenTofu][sl-opentofu], [tracked runs][sl-tracked], [approval policy][sl-approval], [worker pools][sl-workers]); HCP Terraform ([plans][h-overview], [pricing][h-pricing], [health assessments][h-health]); env zero ([pricing][e-pricing], [approval policies][e-approval], [self-hosted agents][e-agents]); Scalr ([home][sc-home], [pricing][sc-pricing], [runs][sc-runs]).

[component]: https://gitlab.com/components/opentofu
[state]: https://docs.gitlab.com/user/infrastructure/iac/terraform_state/
[aws]: https://docs.gitlab.com/ci/cloud_services/aws/
[approvals]: https://docs.gitlab.com/ci/environments/deployment_approvals/
[sl-pricing]: https://spacelift.io/pricing
[sl-opentofu]: https://spacelift.io/opentofu
[sl-approval]: https://docs.spacelift.io/concepts/policy/approval-policy
[sl-tracked]: https://docs.spacelift.io/concepts/run/tracked
[sl-workers]: https://docs.spacelift.io/concepts/worker-pools
[h-pricing]: https://www.hashicorp.com/en/pricing
[h-overview]: https://developer.hashicorp.com/terraform/cloud-docs/overview
[h-health]: https://developer.hashicorp.com/terraform/cloud-docs/workspaces/health
[e-pricing]: https://www.envzero.com/pricing
[e-approval]: https://docs.envzero.com/guides/policies-governance/approval-policies
[e-agents]: https://docs.envzero.com/guides/admin-guide/self-hosted-kubernetes-agent/overview.md
[sc-home]: https://scalr.com/
[sc-pricing]: https://scalr.com/pricing
[sc-runs]: https://docs.scalr.io/docs/workspaces-runs
