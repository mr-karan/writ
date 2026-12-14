# Set up GitHub Actions

Plan pull requests from GitHub Actions without giving CI jobs a Git checkout, cloud credentials, or state keys. Jobs authenticate with a GitHub Actions ID token, and a person signs in to apply the saved default-branch plan after merge ([How Writ works](../concepts/how-writ-works.md), [Plan and apply](../use/plan-and-apply.md)).

**Limits.** Requires `v0.1.9` or later. Verified against a local GitHub Enterprise Server stand-in, not live github.com or GitHub Enterprise Server. Actions tokens can plan only. For GitLab, see [Set up GitLab CI](gitlab-ci.md).

## Before you begin

- `writ serve` with a `github-actions` issuer named `github` (`https://token.actions.githubusercontent.com` or `https://HOST/_services/token`; [Deploy](../server/deploy.md)).
- Repository registered at a `github` forge ([Add a repository](../server/repositories.md)).
- A `people` issuer for sign-in and apply ([Sign in and access](../server/sign-in-and-access.md)).

## Print the workflow and server config

Generate the workflow YAML and `writ serve` team/grant HCL for your repository's numeric ID:

```sh
writ ci github --repo NAME
```

1. Save the YAML as `.github/workflows/writ-plan.yml`.
2. Add the HCL blocks to `/etc/writ/serve`, grant `apply` to a team on your `people` issuer, and restart `writ serve`.
3. Protect the default branch and require the `writ` check.

| Flag | Meaning |
| --- | --- |
| `--writ-version V` | Release tag `vX.Y.Z` (`>= v0.1.9`). Defaults to the CLI version on tagged releases; required for commit-hash or Nix builds. |
| `--runs-on LABEL` | Runner label. Defaults to `ubuntu-24.04` on github.com; required for GitHub Enterprise Server. |
| `--envs a,b` | Limit the matrix to listed environments. |

## Protect the default branch

Require pull requests with approving reviews, require the `writ` check, and enable **Do not allow bypassing the above settings**. See [GitHub branch protection](https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-protected-branches/about-protected-branches).

## Apply and pull request comments

After merge, Writ plans changed stacks on the default branch. Open the plan in Writ and choose **Apply this plan** ([Plan and apply](../use/plan-and-apply.md)).

Each job prints its plan in the log. Add a `write_token_file` with **Commit statuses: write** and **Pull requests: write** to the `github` forge to also post per-commit comments, post-merge summaries, and `writ/apply: STACK@ENV` statuses ([Merge request comments](merge-request-comments.md)).

## How the workflow runs

- **Forks and Dependabot:** `plan` skips forks and `dependabot[bot]` because neither gets an ID token. Requiring only the `writ` job (`needs: plan`, `if: always()`) prevents stuck checks. Server-side, `writ serve` refuses `pull_request_target` tokens and checks `refs/pull/N/{merge,head}` against `repository_id`. Plan fork PRs from a branch in your repo.
- **OIDC token:** With `permissions: id-token: write` and `WRIT_ID_TOKEN` unset, `writ` requests a token for `WRIT_SERVER` (matching `url` in `/etc/writ/serve`); `WRIT_ID_TOKEN` overrides it. Jobs can plan only their own `sha` confirmed on their `ref`.
- **Install and limits:** The workflow pins `actions/setup-go` by commit SHA and installs `writ` into `$RUNNER_TEMP` with `CGO_ENABLED=0` and `GOSUMDB=sum.golang.org` (keep checksum verification on self-hosted runners). `writ ci github` refuses matrices over 256 jobs and caps `strategy.max-parallel` at `min(limits.plans, limits.plans_per_principal)`, falling back to `1` unless you run it as an `admin`.
- **Retries:** Plan steps run with `--slot-wait 15m` and a 45-minute timeout. On `429` or `503` with `X-Writ-Retry`, `writ plan --remote` retries with backoff, jitter, `Retry-After`, and fresh tokens, and refreshes the token if polling returns `401`; responses without `X-Writ-Retry` fail immediately.

## Troubleshooting

| Symptom | Fix |
| --- | --- |
| `no token for URL` | Add `permissions: id-token: write`. |
| `GitHub Actions ... answered 403 to the ID token request` | Add `id-token: write`, or check if the PR is from a fork. |
| `401 auth: audience: aud is not writ serve's URL` | Match `WRIT_SERVER` to `url` in `/etc/writ/serve` (no trailing slash). |
| `403 denied: project OWNER/REPO (id N) is not a repository of this control plane` | Register the repo at a `github` forge matching the token's issuer. |
| `a job of a pull_request_target event may not plan` | Trigger on `pull_request`, not `pull_request_target`. |
| `still refused the plan with 429 after waiting 15m0s for a plan slot` | Lower `max-parallel`, raise `limits.plans_per_principal`, or rerun. |
| `pull request N of repository NAME comes from another repository` | PR head is in a fork; plan from a branch in this repo. |
| `--runs-on LABEL` required | Pass an explicit Linux runner label for GitHub Enterprise Server. |
| `issuer URL is not the CI issuer of a forge this control plane knows` | Set issuer `url` to `https://token.actions.githubusercontent.com` or `https://HOST/_services/token`. |

## Next steps

- [Plan and apply](../use/plan-and-apply.md): apply plans, recover lost responses, and override policy.
- [Sign in and access](../server/sign-in-and-access.md): configure sign-in, teams, and grants.
- [Set up GitLab CI](gitlab-ci.md): GitLab CI plan jobs.
