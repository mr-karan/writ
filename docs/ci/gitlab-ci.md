# Set up GitLab CI

Plan merge requests and gate merges on manual teammate approvals without giving jobs a Git checkout, cloud credentials, or state keys. Each job authenticates with its GitLab OIDC token.

See [How Writ works](../concepts/how-writ-works.md) for plan statuses, and [Plan and apply](../use/plan-and-apply.md) for approval and apply rules.

**Limits.** The CI templates are verified against a local GitLab stand-in, not a live GitLab instance. See [`ci/gitlab/README.md`](../../ci/gitlab/README.md) for the OIDC claims (`user_access_level` and manual-job `user_id`) your GitLab instance must emit.

## Before you begin

- A team's `writ serve` with a `gitlab-ci` issuer ([Deploy and operate writ serve](../server/deploy.md)).
- Your GitLab project registered at a `gitlab` forge ([Add a repository](../server/repositories.md)).

## The CI jobs

The component in `ci/gitlab/templates` provides two templates, each setting `GIT_STRATEGY: none`:

| Template | Job | Runs | Command |
| --- | --- | --- | --- |
| `writ-plan.yml` | `writ-plan-STACK-ENV` | Merge request pipelines | `writ plan --remote --commit "$CI_COMMIT_SHA"` |
| `writ-approve.yml` | `writ-approve` | Merge request pipelines (manual, blocking) | `writ approve --remote --pipeline` |

See [`ci/gitlab/example.gitlab-ci.yml`](../../ci/gitlab/example.gitlab-ci.yml) for a complete example. Enable **Pipelines must succeed** in GitLab so the manual `writ-approve` job blocks merging until every plan in the pipeline has its required approvals.

## Print the CI config

Run `writ ci gitlab --repo NAME` to generate the `.gitlab-ci.yml` snippet and the `writ serve` teams, grants, and approval rule for that project's numeric ID.

1. Add the printed YAML to `.gitlab-ci.yml`.
2. Add the printed HCL blocks to `/etc/writ/serve` and restart `writ serve`.
3. Protect the default branch and turn on **Pipelines must succeed** in GitLab.

## Apply after the merge

Writ plans changed stacks on the default branch. Grant `apply` to the people who apply, and have them open the default-branch plan in Writ. See [Plan and apply](../use/plan-and-apply.md).

## How a job gets its token

Each job requests an OIDC token whose `aud` matches `url` in `/etc/writ/serve`:

```yaml
id_tokens:
  WRIT_ID_TOKEN:
    aud: https://writ.example.com
```

The CLI reads `WRIT_SERVER` and `WRIT_ID_TOKEN` and sends tokens only over HTTPS or loopback HTTP.

## Pin the CLI version

Pin the CI image tag to the same release as `writ serve` (for example `0.1.12`) and upgrade both together. See [Using the CLI](../cli/using-the-cli.md) for version skew behavior.

Use `writ plan --remote --json` for machine-readable output (`writ.remote-plan/v0`), or inspect past work with `writ show --remote ID` and `writ runs --remote`.

## See plans on the merge request

The plan job prints each plan in its log. To also see them on the merge request, give the `gitlab` forge a `write_token_file`: Writ posts one comment per reviewed commit on the merge request. After merge, a new comment lists the default branch plans, and each apply sets a `writ/apply: STACK@ENV` commit status. The `writ-plan` job's `--hint-merge-request "$CI_MERGE_REQUEST_IID"` tells Writ which merge request a plan belongs to. See [Merge request comments](merge-request-comments.md).

## Troubleshooting

| Symptom | Fix |
| --- | --- |
| `401 auth: audience: aud is not writ serve's URL` | Match `id_tokens.WRIT_ID_TOKEN.aud` to `url` in `/etc/writ/serve` exactly (same scheme, no trailing slash). |
| `401 auth: this token already made a plan` | Each CI OIDC token allows one write. Rerun the job so GitLab issues a fresh `jti`. |
| `403 denied` on a fork merge request | Fork pipelines carry the fork's `project_id`, which doesn't match your `repo` or `team` rules. Writ refuses fork plans by design. |
| `403 denied` when the MR author runs `writ-approve` | Authors can't approve their own plans whenever an approval rule applies. Have a teammate in `infra_reviewers` run the job or approve in the control UI. |
| Version skew warning or `which this writ cannot use` | Update the CI image tag to match `writ serve`'s version. |

## Next steps

- [Plan and apply](../use/plan-and-apply.md): approve, apply, recover lost responses, and override rules.
- [Configure approval rules](../server/approval-rules.md): configure `approval` blocks.
- [Sign in and access](../server/sign-in-and-access.md): configure browser and CLI sign-in, teams, and grants.
- [Set up webhooks](webhooks.md): receive GitLab push events within seconds.
