# Set up GitLab CI

Plan merge requests, gate merges on manual teammate approvals, and apply approved plans on the default branch from GitLab CI without giving jobs a Git checkout, cloud credentials, or state keys. Each job authenticates with its GitLab OIDC token.

See [How Writ works](../concepts/how-writ-works.md) for plan statuses and merge matching, and [Plan and apply](../use/plan-and-apply.md) for approval and apply rules.

**Limits.** The CI templates are verified against a local GitLab stand-in, not a live GitLab instance. See [`ci/gitlab/README.md`](../../ci/gitlab/README.md) for the OIDC claims (`user_access_level` and manual-job `user_id`) your GitLab instance must emit.

## Before you begin

- A team's `writ serve` with a `gitlab-ci` issuer ([Deploy and operate writ serve](../server/deploy.md)).
- Your GitLab project registered at a `gitlab` forge ([Add a repository](../server/repositories.md)).

## The three jobs

The component in `ci/gitlab/templates` provides three templates, each setting `GIT_STRATEGY: none`:

| Template | Job | Runs | Command |
| --- | --- | --- | --- |
| `writ-plan.yml` | `writ-plan-STACK-ENV` | Merge request pipelines | `writ plan --remote --commit "$CI_COMMIT_SHA"` |
| `writ-approve.yml` | `writ-approve` | Merge request pipelines (manual, blocking) | `writ approve --remote --pipeline` |
| `writ-apply.yml` | `writ-apply-STACK-ENV` | Push to default branch | `writ apply --remote --merged` |

With `apply_from = "default-branch"`, the apply job needs a plan of the default branch. Run `writ plan --remote` from the protected default-branch pipeline before the apply job. To apply from the control UI, see [Plan on the default branch, apply from Writ](#plan-on-the-default-branch-apply-from-writ).

See [`ci/gitlab/example.gitlab-ci.yml`](../../ci/gitlab/example.gitlab-ci.yml) for a complete example. Enable **Pipelines must succeed** in GitLab so the manual `writ-approve` job blocks merging until every plan in the pipeline has its required approvals.

## Print the CI config

Run `writ ci gitlab --repo NAME` to generate the `.gitlab-ci.yml` snippet and the `writ serve` teams, grants, and approval rule for that project's numeric ID:

```
$ writ ci gitlab --repo infra --image registry.example.com/writ:0.1.0
# .gitlab-ci.yml: add these lines. A merge request pipeline plans each stack in each
# environment, and its manual approve job blocks the merge until each plan has its
# approvals. The pipeline on the default branch applies each approved plan whose sources
# equal the merged commit's. No job needs a checkout.
stages: [writ-plan, writ-approve, writ-apply]
include:
  - component: $CI_SERVER_FQDN/platform/writ-ci/writ-plan@0.1.0
    inputs:
      server: http://127.0.0.1:40185
      env: prod
      stack: app
      image: registry.example.com/writ:0.1.0
  - component: $CI_SERVER_FQDN/platform/writ-ci/writ-approve@0.1.0
    inputs:
      server: http://127.0.0.1:40185
      image: registry.example.com/writ:0.1.0
  - component: $CI_SERVER_FQDN/platform/writ-ci/writ-apply@0.1.0
    inputs:
      server: http://127.0.0.1:40185
      env: prod
      stack: app
      image: registry.example.com/writ:0.1.0

# The writ serve config: the teams and grants of this repository's pipelines, by the
# project's id, 4242, which a renamed project keeps, and an approval rule.
team "infra_mr" {
  issuer = "gitlab"
  match  = { project_id = ["4242"], pipeline_source = ["merge_request_event"] }
}
team "infra_reviewers" {
  issuer = "gitlab"
  match  = { project_id = ["4242"], user_access_level = ["maintainer", "owner"] }
}
team "infra_main" {
  issuer = "gitlab"
  match  = { project_id = ["4242"], ref_path = ["refs/heads/main"], ref_protected = ["true"] }
}
grant {
  teams  = ["infra_mr"]
  stacks = ["app"]
  envs   = ["prod"]
  can    = ["read", "plan"]
}
grant {
  teams  = ["infra_reviewers"]
  stacks = ["app"]
  envs   = ["prod"]
  can    = ["approve"]
}
grant {
  teams  = ["infra_main"]
  stacks = ["app"]
  envs   = ["prod"]
  can    = ["read", "apply"]
  risks  = ["create", "update", "replace", "delete"]
}
approval {
  stacks = ["app"]
  envs   = ["prod"]
  risks  = ["create", "update", "replace", "delete", "data-loss"]
  need   = 1
}

# Project settings of acme/infra: protect main, and turn on "Pipelines must succeed".
```

Output of a real run against a local test `writ serve` on loopback, 2026-11-16. The image tag and `http://127.0.0.1:40185` server URL belong to the test. Run the command against your own control plane with your release's image tag and copy what it prints.

1. Add the printed YAML to `.gitlab-ci.yml`.
2. Add the printed HCL blocks to `/etc/writ/serve` and restart `writ serve`.
3. Protect the default branch and turn on **Pipelines must succeed** in GitLab.

## Plan on the default branch, apply from Writ

With `apply_from = "default-branch"`, `writ serve` applies only a plan of the default branch's head, and a person applies it from the plan page or with `writ apply --remote ID` ([Plan and apply](../use/plan-and-apply.md#apply-only-the-default-branchs-plan)). The `writ-apply` job's `writ apply --remote --merged` would apply from CI, so drop it, and plan each push to the default branch instead:

```yaml
writ-plan-app-prod-main:
  stage: writ-plan
  image: registry.example.com/writ:0.1.0
  id_tokens:
    WRIT_ID_TOKEN:
      aud: https://writ.example.com
  variables:
    GIT_STRATEGY: none
    WRIT_SERVER: https://writ.example.com
  rules:
    - if: $CI_COMMIT_BRANCH == $CI_DEFAULT_BRANCH
  script:
    - writ plan --remote --env prod --stack app --commit "$CI_COMMIT_SHA"
```

Give the `infra_main` team `can = ["read", "plan"]` in place of `["read", "apply"]`, and grant `apply` to the people who apply. Merged code that nobody applied shows in the next [drift check](../use/drift.md) as "merged code not applied yet".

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
| `401 auth: this token already made a plan` (or `already applied`) | Each CI OIDC token allows one write. Rerun the job so GitLab issues a fresh `jti`. |
| `403 denied` on a fork merge request | Fork pipelines carry the fork's `project_id`, which doesn't match your `repo` or `team` rules. Writ refuses fork plans by design. |
| `403 denied` when the MR author runs `writ-approve` | Authors can't approve their own plans whenever an approval rule applies. Have a teammate in `infra_reviewers` run the job or approve in the control UI. |
| No-op merge request or retried apply job | Both succeed with no new apply when sources match current state; on S3 or moved state, Writ asks for a new plan. See [How Writ works](../concepts/how-writ-works.md) and [Plan and apply](../use/plan-and-apply.md). |
| Version skew warning or `which this writ cannot use` | Update the CI image tag to match `writ serve`'s version. |
| `409 state: ... applies only plans of its default branch` on `writ-apply` | Plan the merged commit from the default branch. Check that the branch still has the same stack sources, then rerun the job. |
| `saved-plan: no approved plan matches` on `main` | The branch changed after the approved plan (for example after a rebase). Plan and approve the latest commit. |

## Next steps

- [Plan and apply](../use/plan-and-apply.md): approve, apply, recover lost responses, and override rules.
- [Configure approval rules](../server/approval-rules.md): configure `approval` blocks.
- [Sign in and access](../server/sign-in-and-access.md): configure browser and CLI sign-in, teams, and grants.
- [Set up webhooks](webhooks.md): receive GitLab push events within seconds.
