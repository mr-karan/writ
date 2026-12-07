# Set up GitLab CI

Preview merge requests without giving jobs a Git checkout, cloud credentials, or state keys. Each job authenticates with its GitLab OIDC token.

See [How Writ works](../concepts/how-writ-works.md) for plan statuses, and [Plan and apply](../use/plan-and-apply.md) for the apply flow.

The [GitLab component notes](../../ci/gitlab/README.md) list the OIDC claims the plan job uses.

## Before you begin

- A team's `writ serve` with a `gitlab-ci` issuer ([Deploy and operate writ serve](../server/deploy.md)).
- Your GitLab project registered at a `gitlab` forge ([Add a repository](../server/repositories.md)).

## The CI jobs

The `writ-plan` component adds one preview job per stack and environment. It requests an OIDC token and uses `GIT_STRATEGY: none`.

## Print the CI config

Run `writ ci gitlab --repo NAME` to generate the `.gitlab-ci.yml` snippet and the `writ serve` team and grant for that project's numeric ID.

1. Add the printed YAML to `.gitlab-ci.yml`.
2. Add the printed HCL blocks to `/etc/writ/serve` and restart `writ serve`.
3. Protect the default branch and turn on **Pipelines must succeed**.

## Protect the default branch

Set **Allowed to push and merge** to **No one** on the protected default branch. Grant merge access under **Allowed to merge**. Check that overlapping branch rules also block direct pushes. [GitLab protected branches](https://docs.gitlab.com/user/project/repository/branches/protected/).

Set a merge request approval rule with required approvals. [GitLab merge request approval rules](https://docs.gitlab.com/user/project/merge_requests/approvals/rules/).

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
| Version skew warning or `which this writ cannot use` | Update the CI image tag to match `writ serve`'s version. |

## Next steps

- [Plan and apply](../use/plan-and-apply.md): apply, recover lost responses, and override policy.
- [Sign in and access](../server/sign-in-and-access.md): configure browser and CLI sign-in, teams, and grants.
- [Set up webhooks](webhooks.md): receive GitLab push events within seconds.
