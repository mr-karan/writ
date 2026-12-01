# Compare Writ

How Writ compares with running OpenTofu in plain GitLab CI, with three open-source control planes, and with four paid ones. Each vendor claim comes from that project's own documentation, cited with the date it was read.

No third-party tool was run for this comparison. "Not found" and "Not stated" mean the cited pages didn't say, not that the tool lacks the feature.

## Writ vs plain GitLab CI

In plain GitLab CI, your pipeline jobs run `tofu` themselves, so the runner has cloud credentials, state access, and the plan file. With Writ, those jobs send a commit SHA to `writ serve`, which runs OpenTofu inside a per-run sandbox on your server and binds approvals to one exact plan.

"Plain GitLab CI" here means a merge request job running `tofu plan` and a default-branch job running `tofu apply` through [GitLab's OpenTofu component][component], using [GitLab-managed state][state] and AWS credentials from [the job's OIDC token][aws]. GitLab details come from those pages and [deployment approvals][approvals], read on 2026-11-16. See [Supported platforms and limits](limits.md) for how Writ's GitLab CI component is tested.

| | OpenTofu in plain GitLab CI | Writ |
| --- | --- | --- |
| Where `tofu` runs | In the CI job, on the runner | In `writ serve`, in per-run Linux namespaces and its own UID |
| Cloud credentials | Held by the job via OIDC `sts:AssumeRoleWithWebIdentity` ([aws]) | Never given to CI. `writ serve` assumes the environment's `plan_role` for plans and `apply_role` for approved or overridden applies. AWS roles only |
| Code executed | The runner's checkout, which a merge request can change | Fetched from GitLab by commit SHA and verified against Git blob IDs; module sources must match an allow-list |
| State | GitLab-managed HTTP state, "encrypted with the Lockbox Ruby gem when at rest" (Developer reads; Maintainer/Owner applies) ([state]) | `writ serve` HTTP backend [sealed](../concepts/glossary.md) with AES-256-GCM and versioned (plan tokens are read-only), or the stack's `backend "s3"` |
| What gets approved | A merge request, or a deployment job with deployment approvals (Premium/Ultimate) ([approvals]) | A plan ID: SHA-256 over the masked plan, saved plan, commit, stack, and environment |
| Who can't approve | "By default, the user who triggers a deployment pipeline can't also approve the deployment job", configurable per project ([approvals]) | The plan's author, wherever an approval rule applies; no setting disables this |
| The plan that applies | `fetch-mr-plan` "retrieves the approved plan artifact from the associated merge request pipeline" (requires no merge trains and "merge commit with semi-linear history") ([component]) | The sealed plan stored on `writ serve`. Refused if a newer plan exists, state moved, or the branch moved |
| Policy | Experimental OPA template evaluated inside the pipeline ([component]) | Server-side Rego evaluated at plan time and again before apply; mandatory denies have no override |
| Drift | `detect-drift` template that fails or warns a scheduled job ([component]) | Scheduled drift checks in `writ serve`, shown in the control UI and API, with optional Slack or webhook alerts ([Drift checks](../use/drift.md), [Notifications](../ci/notifications.md)) |
| Logs and secrets | Raw `tofu` output in the job log | One mask over everything stored or shown, verified by a differential test, with [documented limits](../server/secrets.md) |
| Audit | Pipeline and job history | Synchronous row in the control database before each response (except health checks, discovery, and rate-limited requests); request fails if the row can't commit. Read via `GET /v1/audit`, `writ audit --remote`, or `/ui/audit` ([Audit log](../use/audit-log.md)) |

### What plain CI gives you that Writ doesn't

- **Less infrastructure to operate.** Plain CI uses GitLab and your runners. Writ adds a Linux host for `writ serve`, Postgres, a `provider_uids` range, and backups for each environment's state key.
- **Production GitLab history.** GitLab's OpenTofu component is widely used in production. Writ's GitLab CI component has been tested only against a local GitLab stand-in.
- **Merge request comments.** GitLab's component can post plans to merge requests with `post_mr_plan_comment` ([component]). Writ doesn't post comments to GitLab yet.
- **Multi-runner scaling.** A team's `writ serve` runs as a single node on Linux.
- **Uniform non-AWS cloud auth.** Writ's credential broker assumes AWS roles only; other providers read credentials from files on the server.

### Which should you choose?

- **Choose Writ** when merge requests and CI runners must never have cloud credentials or state encryption keys, every apply must run the exact reviewed plan with no self-approval, and you want server-enforced OPA/Rego policies, secret masking, scheduled drift checks, and synchronous audit logging.
- **Choose plain CI** when anyone who can merge is already trusted to change infrastructure directly and having credentials in CI jobs is acceptable.

## Writ vs open-source control planes

Four differences between Writ, Atlantis, OTF, and Terrakube, from each project's docs read on 2026-11-15:

| | Atlantis | OTF | Terrakube | Writ |
| --- | --- | --- | --- | --- |
| Approval bound to the plan, by default | Checks the Git host's approval when apply runs. Its docs say it doesn't check whether the approval came after the latest plan, unless `--discard-approval-on-plan` or branch protection is set | No approval rule found in its docs | An approval step sets a team. Binding to the saved plan is opt-in, with `requireSavedPlan: true` | Yes. Approval binds to the plan ID, and the author can't approve |
| Secret mask, with a test | No masking setting in its server configuration | The UI hides sensitive outputs. No masking of plan output found | Fixed a leak of sensitive attributes in structured output on 2026-08-15. No masking page found | One mask over everything stored or shown, verified by a differential test |
| Run sandbox | Runs on the server, with the host's credentials | A server or agent process, or an optional Kubernetes job | An executor, agents, or ephemeral Kubernetes jobs | Each `tofu` process in its own Linux namespaces; on a team server, also its own UID from `provider_uids` |
| Console to code | Not found | Not found | Not found | `writ import bulk` |

Sources: Atlantis's [command requirements](https://www.runatlantis.io/docs/command-requirements), [server configuration](https://www.runatlantis.io/docs/server-configuration), and [security](https://www.runatlantis.io/docs/security). OTF's [runners](https://docs.otf.ninja/runners/), [flags](https://docs.otf.ninja/config/flags/), and [issue 809](https://github.com/leg100/otf/issues/809). Terrakube's [README](https://github.com/terrakube-io/terrakube), [templates](https://docs.terrakube.io/user-guide/organizations/templates), and [pull request 3406](https://github.com/terrakube-io/terrakube/pull/3406).

All three also have what Writ lacks: years of production use and a GitHub App. Writ reads GitHub and GitLab with a read-only token, and shipped its first release on 2026-11-17.

## Writ vs paid control planes

Spacelift, HCP Terraform, env zero, and Scalr are paid control planes for the same job. Writ focuses on the approval, policy, and execution boundary, open source and self-hosted with no metering. Each vendor cell cites the page read on 2026-11-16.

| | Spacelift | HCP Terraform | env zero | Scalr | Writ |
| --- | --- | --- | --- | --- | --- |
| License and hosting | Closed source, as SaaS. Self-hosted is "Available upon request" with Enterprise ([pricing][sl-pricing]) | Closed source, as SaaS. Terraform Enterprise is self-managed, at "Custom Pricing" ([pricing][h-pricing]) | Closed source, as SaaS. Self-hosted agents run the deployments ([self-hosted agents][e-agents]) | Closed source, as SaaS. Self-hosted agents at no extra charge ([pricing][sc-pricing]) | Apache 2.0. Self-hosted only; no hosted service ([README](../../README.md)) |
| Price | Free for 2 users. Starter is "Starting at $399 / mo" ([pricing][sl-pricing]) | Free to 500 managed resources. Then from "$0.10 per month per resource" ([plans][h-overview], [pricing][h-pricing]) | Free for 250 runs a month. Paid plans are "Custom" ([pricing][e-pricing]) | Free up to 50 runs a month, then $0.99 a run ([pricing][sc-pricing]) | Free. No limit on users, runs, or resources ([README](../../README.md)) |
| What is metered | Not stated. Plans differ in users and workers ([pricing][sl-pricing]) | Managed resources ([pricing][h-pricing]) | Runs, on the Free tier. Paid plans have "no per-resource (RUM) pricing" ([pricing][e-pricing]) | Runs. Plans and applies both count ([pricing][sc-pricing]) | Nothing |
| OpenTofu | Yes. A founding member of OpenTofu ([OpenTofu page][sl-opentofu]) | Runs Terraform. The pages read don't mention OpenTofu ([product page][h-product]) | Yes. A founding member of OpenTofu ([home page][e-home]) | Yes, and Terraform ([docs][sc-docs]) | OpenTofu 1.13.9 only; no Terraform ([limits](limits.md)) |
| What an approval covers | A run that waits as "Unconfirmed". Reviews attach to the run ([tracked runs][sl-tracked], [approval policy][sl-approval]) | A run in "Needs Confirmation". The apply "uses that plan's output" ([run states][h-states], [remote operations][h-remote]) | A deployment whose approval is `pending` ([approval policies][e-approval]) | A run that waits for approval before its apply ([runs][sc-runs]) | A plan ID: a hash of the masked plan, saved plan, commit, stack, and environment ([What the plan ID covers](../concepts/how-writ-works.md#what-the-plan-id-covers)) |
| Who can't approve | Anyone with write access can, by default. A rule you write can exclude the person who triggered the run ([approval policy][sl-approval]) | Not stated. "a user with permission to apply runs" confirms ([run states][h-states]) | Not stated. Approvers are set by role or by Rego ([approval policies][e-approval]) | Not stated. Users with `runs:apply` approve ([runs][sc-runs]) | The plan's author, wherever an approval rule applies; no policy needed ([Plan and apply](../use/plan-and-apply.md)) |
| Policy | OPA, from the Starter plan ([pricing][sl-pricing], [home page][sl-home]) | Sentinel and OPA, in Standard and Premium. Free has one policy set of up to five policies ([plans][h-overview]) | OPA approval policies ([approval policies][e-approval]) | OPA and Checkov. Policy enforcement is on all plans ([home page][sc-home], [pricing][sc-pricing]) | OPA/Rego at plan time and again before apply; mandatory denies have no override ([Write a policy](../policies/write-a-policy.md)) |
| Drift checks | Business plan and up ([pricing][sl-pricing]) | Standard and Premium, as health assessments ([health assessments][h-health]) | Basic drift management in the Free tier, where a drift run counts toward its 250 runs ([pricing][e-pricing]) | All plans. Scheduled drift runs aren't billed. Runs that fix drift are ([pricing][sc-pricing]) | Scheduled in `writ serve`, shown in the control UI and API, with optional Slack or webhook alerts ([Drift checks](../use/drift.md), [Notifications](../ci/notifications.md)) |
| Audit log | Enterprise plan ([pricing][sl-pricing]) | Premium plan ([plans][h-overview]) | Listed. The plan that has it could not be read from the page ([pricing][e-pricing]) | Enterprise plan ([home page][sc-home]) | Written synchronously to your database before each response (except health checks, discovery, and rate-limited requests). Read via `GET /v1/audit`, `writ audit --remote`, or `/ui/audit` ([Audit log](../use/audit-log.md)) |
| Where a run executes | Spacelift's workers, or your private workers ([worker pools][sl-workers]) | HashiCorp's environments, or your agents ([remote operations][h-remote]) | env zero's runners, or your self-hosted agents ([self-hosted agents][e-agents]) | Scalr's runners, or your agents ([pricing][sc-pricing]) | On your own Linux host, each run in its own namespaces and UID; single node ([Run isolation and egress](../server/run-isolation.md)) |

## What these tools have that Writ doesn't

- A hosted SaaS service you don't operate.
- Commercial support ([Terraform Enterprise][h-pricing]) and vendor compliance reports such as SOC 2 Type II ([Spacelift security][sl-security]).
- Terraform support alongside OpenTofu, and a GitHub App alongside read-token access.
- Pre-approval cost estimates ([env zero][e-approval]).
- Self-service infrastructure templates such as Spacelift Blueprints ([pricing][sl-pricing]).
- Years of production mileage: Scalr reports "1,000+ teams made the switch" ([home page][sc-home]).

Writ runs OpenTofu 1.13.9 with GitHub (token-based) and GitLab on a single Linux node. If you need Terraform, a GitHub App, a hosted service, or commercial support today, choose one of the tools above.

## Next steps

- [Supported platforms and limits](limits.md): what's built, how it's tested, and what's missing.
- [Quick start](quick-start.md): try Writ locally with no cloud account.
- [Set up GitLab CI](../ci/gitlab-ci.md) and [Set up GitHub Actions](../ci/github-actions.md): connect CI jobs.
- [AWS roles and credentials](../server/aws-credentials.md): how `writ serve` assumes AWS roles per run.

[component]: https://gitlab.com/components/opentofu
[state]: https://docs.gitlab.com/user/infrastructure/iac/terraform_state/
[aws]: https://docs.gitlab.com/ci/cloud_services/aws/
[approvals]: https://docs.gitlab.com/ci/environments/deployment_approvals/
[sl-pricing]: https://spacelift.io/pricing
[sl-home]: https://spacelift.io/
[sl-opentofu]: https://spacelift.io/opentofu
[sl-approval]: https://docs.spacelift.io/concepts/policy/approval-policy
[sl-tracked]: https://docs.spacelift.io/concepts/run/tracked
[sl-workers]: https://docs.spacelift.io/concepts/worker-pools
[sl-security]: https://docs.spacelift.io/product/security
[h-pricing]: https://www.hashicorp.com/en/pricing
[h-product]: https://www.hashicorp.com/en/products/terraform
[h-overview]: https://developer.hashicorp.com/terraform/cloud-docs/overview
[h-states]: https://developer.hashicorp.com/terraform/cloud-docs/run/states
[h-remote]: https://developer.hashicorp.com/terraform/cloud-docs/run/remote-operations
[h-health]: https://developer.hashicorp.com/terraform/cloud-docs/workspaces/health
[e-home]: https://www.envzero.com/
[e-pricing]: https://www.envzero.com/pricing
[e-approval]: https://docs.envzero.com/guides/policies-governance/approval-policies
[e-agents]: https://docs.envzero.com/guides/admin-guide/self-hosted-kubernetes-agent/overview.md
[sc-home]: https://scalr.com/
[sc-pricing]: https://scalr.com/pricing
[sc-docs]: https://docs.scalr.io/docs/introduction
[sc-runs]: https://docs.scalr.io/docs/workspaces-runs
