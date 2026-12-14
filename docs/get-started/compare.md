# Compare Writ

Writ is an Apache 2.0 Go binary that runs an OpenTofu control plane on your Linux server, keeping cloud keys, state keys, policy, drift checks, and audit logs on your hardware with no metering.

## Writ vs running OpenTofu in CI (GitHub Actions and GitLab CI)

Plain CI gives runners cloud write credentials, state access, and raw plan logs. With Writ, CI sends only a commit SHA with an unprivileged OIDC token, while `writ serve` plans in a Linux sandbox and requires a signed-in person with an apply grant to apply merged changes.

| | Plain CI (GitHub Actions / GitLab CI) | Writ |
| --- | --- | --- |
| Execution | CI runner | `writ serve` in Linux namespaces with dedicated UID and metadata firewall |
| Cloud keys | Held by CI via OIDC or secrets ([aws]) | Stay on server: `plan_role` for plans, `apply_role` on human apply |
| Code | Runner checkout (PR-editable) | Fetched by commit SHA from GitHub/GitLab, blob-verified, allow-listed modules |
| State | Direct runner access to S3 or GitLab state ([state]) | AES-256-GCM [sealed](../concepts/glossary.md) HTTP backend or existing `backend "s3"` |
| Apply | PR plan artifacts or merge auto-apply ([component]) | Exact sealed default-branch plan; refused if state or code moved |
| Policy | Pipeline checks PRs can edit ([component]) | Server-side OPA/Rego at plan and apply; mandatory denies can't override |
| Drift | CI jobs mixing code and console edits ([component]) | Scheduled checks separating outside edits from code ([Drift checks](../use/drift.md)) |
| Secrets | Raw `tofu` output in job logs | Single mask over plans, logs, diagnostics, and state index ([Secrets](../server/secrets.md)) |
| Audit | Scattered across CI job logs | Synchronous Postgres audit log per API, UI, and state request ([Audit log](../use/audit-log.md)) |

Plain CI is simpler when merge access already implies cloud write access; choose Writ when CI and PRs must never hold cloud keys.

## Writ vs open-source control planes

| | Atlantis | OTF | Terrakube | Writ |
| --- | --- | --- | --- | --- |
| Footprint | Single Go webhook binary | Go server + Postgres + optional agents/K8s | Java/React multi-service + DB + object store | One Go binary + Postgres, built-in UI and CLI (`--dev` uses SQLite) |
| Apply gate | PR comments before merge; binding to latest plan needs extra flags | No built-in approval rule found | Team approval; saved-plan binding opt-in (`requireSavedPlan: true`) | Review on Git host; person applies exact sealed default-branch plan |
| Isolation | Host credentials | Server/agent or K8s job | Executor, agents, or K8s jobs | Linux namespaces, `provider_uids`, nftables, cgroups/seccomp, egress proxy |
| Masking | None in config | UI hides sensitive outputs; no plan mask found | Fixed structured leak; no masking architecture documented | Single mask over plans, logs, diagnostics, state index (fuzzed) |
| Bulk import | Not found | Not found | Not found | `writ import bulk` ([Import](../use/import.md)) |

## Writ vs hosted control planes

Hosted platforms meter users, runs, or resources and gate governance features by tier; Writ ships policy, drift checks, and audit logs in every Apache 2.0 build.

| | Spacelift | HCP Terraform | env zero | Scalr | Writ |
| --- | --- | --- | --- | --- | --- |
| License | Closed SaaS; self-hosted Enterprise ([pricing][sl-pricing]) | Closed SaaS; TFE Custom ([pricing][h-pricing]) | Closed SaaS + self-hosted agents ([agents][e-agents]) | Closed SaaS + self-hosted agents ([pricing][sc-pricing]) | Apache 2.0, self-hosted ([README](../../README.md)) |
| Price | Free (2 users); Starter $399+/mo ([pricing][sl-pricing]) | Free (500 resources), then $0.10+/resource/mo ([plans][h-overview], [pricing][h-pricing]) | Free (250 runs/mo); paid Custom ([pricing][e-pricing]) | Free (50 runs/mo), then $0.99/run ([pricing][sc-pricing]) | Free |
| Metering | Users, workers ([pricing][sl-pricing]) | Managed resources ([pricing][h-pricing]) | Runs on Free; custom paid ([pricing][e-pricing]) | Runs (plans + applies) ([pricing][sc-pricing]) | None |
| Custody | Third-party SaaS | Third-party SaaS | Third-party SaaS | Third-party SaaS | Your server |
| Policy | Starter+ ([pricing][sl-pricing]) | Free: 1 set of 5; Standard/Premium ([plans][h-overview]) | Approval policies ([approval][e-approval]) | All plans ([pricing][sc-pricing]) | Plan + apply Rego, Conftest parity ([Policies](../policies/write-a-policy.md)) |
| Drift | Business+ ([pricing][sl-pricing]) | Standard/Premium ([health][h-health]) | Basic on Free (counts as runs) ([pricing][e-pricing]) | Included; fix runs billed ([pricing][sc-pricing]) | Scheduled + UI/Slack/webhook ([Drift](../use/drift.md)) |
| Audit log | Enterprise ([pricing][sl-pricing]) | Premium ([plans][h-overview]) | Tier not stated ([pricing][e-pricing]) | Enterprise ([home][sc-home]) | Synchronous Postgres ([Audit](../use/audit-log.md)) |
| State | Managed or external | HCP-managed | Managed or external | Managed or external | Sealed HTTP backend or S3, one-way S3 migration ([Adopt](../use/adopt-state.md), [Migrate](../use/migrate-state.md)) |

## Tradeoffs and scope

Team `writ serve` runs on Linux with Postgres (`--dev` also runs on macOS). Choose a hosted SaaS if you need vendor-managed hosting, SLAs, or Terraform Enterprise; see [Platforms and limits](limits.md).

## Next steps

- [Quick start](quick-start.md)
- [Security model](../concepts/security-model.md)
- [GitHub Actions](../ci/github-actions.md) and [GitLab CI](../ci/gitlab-ci.md)
- [Platforms and limits](limits.md)

## Sources

Facts come from each project's docs read on 2026-11-15 (open-source) and 2026-11-16 (GitLab CI and hosted). "Not found" means the cited pages didn't document that feature.

- GitLab CI: [OpenTofu component][component], [GitLab-managed Terraform state][state], [AWS OIDC][aws], [Deployment approvals][approvals].
- Open-source: Atlantis ([command requirements](https://www.runatlantis.io/docs/command-requirements), [server configuration](https://www.runatlantis.io/docs/server-configuration), [security](https://www.runatlantis.io/docs/security)); OTF ([runners](https://docs.otf.ninja/runners/), [flags](https://docs.otf.ninja/config/flags/), [issue 809](https://github.com/leg100/otf/issues/809)); Terrakube ([README](https://github.com/terrakube-io/terrakube), [templates](https://docs.terrakube.io/user-guide/organizations/templates), [PR 3406](https://github.com/terrakube-io/terrakube/pull/3406)).
- Hosted: Spacelift ([pricing][sl-pricing], [OpenTofu][sl-opentofu], [tracked runs][sl-tracked], [approval policy][sl-approval], [worker pools][sl-workers]); HCP Terraform ([plans][h-overview], [pricing][h-pricing], [health assessments][h-health]); env zero ([pricing][e-pricing], [approval policies][e-approval], [self-hosted agents][e-agents]); Scalr ([home][sc-home], [pricing][sc-pricing], [runs][sc-runs]).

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
