# Set up GitLab CI

Plan merge requests from GitLab CI without giving jobs a Git checkout, cloud credentials, or state keys. Jobs authenticate with GitLab OIDC tokens ([How Writ works](../concepts/how-writ-works.md), [Plan and apply](../use/plan-and-apply.md), [GitLab component notes](../../ci/gitlab/README.md)).

## Before you begin

- `writ serve` with a `gitlab-ci` issuer ([Deploy](../server/deploy.md)).
- GitLab project registered at a `gitlab` forge ([Add a repository](../server/repositories.md)).

## Print the CI config

Generate the `.gitlab-ci.yml` `writ-plan` snippet (one job per stack and environment, `GIT_STRATEGY: none`) and the `writ serve` team/grant HCL for your project's numeric ID:

```sh
writ ci gitlab --repo NAME
```

1. Add the YAML to `.gitlab-ci.yml` and pin the CI image tag to your `writ serve` release (for example `0.1.12`).
2. Add the HCL blocks to `/etc/writ/serve` and restart `writ serve`.
3. Protect the default branch and enable **Pipelines must succeed**.

Each job requests an OIDC token whose `aud` matches `url` in `/etc/writ/serve`:

```yaml
id_tokens:
  WRIT_ID_TOKEN:
    aud: https://writ.example.com
```

The CLI reads `WRIT_SERVER` and `WRIT_ID_TOKEN` over HTTPS or loopback HTTP only. Use `writ plan --remote --json` for `writ.remote-plan/v0` output, or `writ show --remote ID` and `writ runs --remote` to inspect past work ([Using the CLI](../cli/using-the-cli.md)).

## Protect the default branch

Set **Allowed to push and merge** to **No one**, grant merge access under **Allowed to merge**, require approvals, and ensure overlapping branch rules block direct pushes ([protected branches](https://docs.gitlab.com/user/project/repository/branches/protected/), [approval rules](https://docs.gitlab.com/user/project/merge_requests/approvals/rules/)).

## Apply and merge request comments

After merge, Writ plans changed stacks on the default branch for someone with an `apply` grant to apply ([Plan and apply](../use/plan-and-apply.md)).

Add a `write_token_file` to the `gitlab` forge to post per-commit comments, post-merge summaries, and `writ/apply: STACK@ENV` statuses. `writ-plan` passes `--hint-merge-request "$CI_MERGE_REQUEST_IID"` ([Merge request comments](merge-request-comments.md)).

## The merge gate

Each GitLab merge request plan job compares the stack against the default branch's head:

- **Unchanged stack:** skips planning and passes.
- **Unapplied default-branch changes:** fails with `STACK@ENV has merged changes that are not applied. Apply plan ID first (URL), then retry this job.` (polls every 20s for up to 15m while a default-branch plan or apply is running).
- **Other changes** (including reverts matching applied state, or fixes after a failed/refused default-branch plan): plans normally.

Pair **Pipelines must succeed** with **Merge commit with semi-linear history** so other merge requests rebase and re-plan after each merge. To bypass, add the `writ-merge-anyway` label and start a new pipeline (`writ plan --skip-merge-gate`, recorded in `origin.merge_gate`, the audit log, and the MR comment).

**Limits.** The gate runs on GitLab merge request pipelines only (not GitHub PRs) and prevents mistakes rather than people who can add labels or edit `.gitlab-ci.yml`.

## Troubleshooting

| Symptom | Fix |
| --- | --- |
| `401 auth: audience: aud is not writ serve's URL` | Match `id_tokens.WRIT_ID_TOKEN.aud` to `url` in `/etc/writ/serve` (no trailing slash). |
| `401 auth: this token already made a plan` | Each OIDC token allows one write; rerun the job for a fresh `jti`. |
| `403 denied` on a fork merge request | Fork pipelines carry the fork's `project_id`, which Writ refuses by design. |
| Version skew warning or `which this writ cannot use` | Update the CI image tag to match `writ serve`. |

## Next steps

- [Plan and apply](../use/plan-and-apply.md): apply plans, recover lost responses, and override policy.
- [Sign in and access](../server/sign-in-and-access.md): configure sign-in, teams, and grants.
