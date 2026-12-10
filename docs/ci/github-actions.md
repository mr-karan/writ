# Set up GitHub Actions

Run OpenTofu plans from GitHub Actions without giving CI jobs a Git checkout, cloud credentials, or state keys. Each job authenticates with its GitHub Actions ID token. Review the change on GitHub. After merge, a person applies the saved default-branch plan.

See [How Writ works](../concepts/how-writ-works.md) for plan statuses, and [Plan and apply](../use/plan-and-apply.md) for the apply flow.

**Limits.** GitHub repository reads, webhooks, and GitHub Actions OIDC support require `v0.1.9` or later. The workflow is verified against a local GitHub Enterprise Server stand-in and Actions token endpoint, not github.com or a live GitHub Enterprise Server. A GitHub Actions token can plan. Sign in to apply. For GitLab, see [Set up GitLab CI](gitlab-ci.md).

## Before you begin

- A team's `writ serve` with a `github-actions` issuer named `github`: `url = "https://token.actions.githubusercontent.com"` for github.com, or `https://HOST/_services/token` for GitHub Enterprise Server ([Deploy and operate writ serve](../server/deploy.md)).
- Your GitHub repository registered at a `forge` of kind `github` ([Add a repository](../server/repositories.md)).
- A `people` issuer so people can sign in and apply ([Sign in and access](../server/sign-in-and-access.md)).

## Print the workflow and server config

Run `writ ci github --repo NAME` to generate the workflow YAML and the `writ serve` team and grant for that repository's numeric ID. The command checks that the repository is registered, uses a `github` forge, and has at least one served stack. It refuses more than the 256 jobs a matrix allows.

| Flag | Meaning |
| --- | --- |
| `--writ-version V` | Release tag `vX.Y.Z` at or after `v0.1.9` (the first release with GitHub Actions token fetch and `--slot-wait`). Defaults to the CLI's own version when it's such a release; commit-hash builds (such as Nix builds) must set this flag. |
| `--runs-on LABEL` | Runner label. Defaults to `ubuntu-24.04` on github.com; required for GitHub Enterprise Server. |
| `--envs a,b` | Limit the matrix to specific environments. |

`strategy.max-parallel` is set to the lesser of `limits.plans` and `limits.plans_per_principal`, because every job in a run shares one principal (its actor). `writ ci github` reads those limits from `GET /v1/config`, which exposes them only to an `admin`; for other callers it writes `1` with a comment to rerun as an admin.

Each plan step passes `--slot-wait 15m` with a 45-minute job timeout. When `writ serve` refuses a plan before accepting it because plan slots are full or GitHub rate-limits requests, it returns `429` or `503` with `X-Writ-Retry`. `writ plan --remote` retries with exponential backoff and jitter (5 seconds to 1 minute) for up to 15 minutes, honoring `Retry-After` (seconds or HTTP-date) and fetching a fresh ID token on each try.

A `429` or `503` without `X-Writ-Retry` isn't retried because a proxy might have returned it after `writ serve` accepted the plan. The wait clock starts before the first token fetch, no try starts after the deadline, and refused plans don't spend a token. While polling a running plan, `writ` reuses the ID token and fetches a new one if `writ serve` returns `401`.

1. Save the printed YAML as `.github/workflows/writ-plan.yml`.
2. Add the printed HCL blocks to `/etc/writ/serve`, grant `apply` to a team on your `people` issuer, and restart `writ serve`.
3. Protect the default branch and require the `writ` check.

### How the workflow installs writ

The workflow pins `actions/setup-go` by full commit SHA and installs `writ` with `go install github.com/mr-karan/writ/cmd/writ@VERSION` (`CGO_ENABLED=0`, `GOSUMDB=sum.golang.org`). The binary goes into a fresh directory under `$RUNNER_TEMP` and must report the requested version, so persistent runners can't reuse a stale binary. On self-hosted runners, don't exempt `github.com/mr-karan/writ` through `GONOSUMDB`, `GOPRIVATE`, or `go env -w`.

Every `run` step uses `bash` with `set -euo pipefail`, and matrix values pass through `env` rather than inline expressions. Runners need network access to the Go module proxy, `sum.golang.org`, `writ serve`, and Go downloads (unless Go is already cached).

## Pull requests from forks and Dependabot

The `plan` job skips pull requests from forks and runs started by `dependabot[bot]`, because GitHub issues neither an ID token. Because the condition checks `github.event.pull_request`, it also covers other pull-request events while letting `workflow_dispatch` and `merge_group` run normally.

GitHub evaluates job `if` conditions before expanding matrices, so a skipped `plan` job creates no per-stack checks. Requiring only the `writ` job (`needs: plan`, `if: always()`) avoids stuck checks: it passes when `plan` succeeds or is skipped, and fails when `plan` fails or is cancelled. Review fork pull requests and plan them from a branch in the repository before applying.

`writ serve` also enforces fork boundaries server-side:

- It refuses tokens whose signed `event_name` is `pull_request_target`. Plan on `pull_request` or `push`.
- For tokens whose `ref` is `refs/pull/N/merge` or `refs/pull/N/head`, it reads pull request `N` through the Git host's read token and refuses the plan unless the head repository matches the token's `repository_id` (or if reading the pull request fails).

## How a job gets its token

With `permissions: id-token: write` and `WRIT_ID_TOKEN` unset, `writ` reads `ACTIONS_ID_TOKEN_REQUEST_URL` and `ACTIONS_ID_TOKEN_REQUEST_TOKEN` and requests an ID token whose audience is `WRIT_SERVER` (which must match `url` in `/etc/writ/serve`). `writ` never prints the token. If `WRIT_ID_TOKEN` is set, it takes precedence.

`writ serve` binds the token to the repository matching `repository_id` on the issuer's GitHub host (`github.com` for `token.actions.githubusercontent.com`, `https://HOST` for `https://HOST/_services/token`). A job can plan only its own `sha`, and the Git host must confirm that commit is on the token's `ref`.

## Protect the default branch

Require pull requests with approving reviews before merge. Enable **Do not allow bypassing the above settings** so the rule also covers administrators and roles with bypass permission. [GitHub branch protection](https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-protected-branches/about-protected-branches).

## Apply after the merge

Writ plans changed stacks on the default branch. Open the default-branch plan in Writ and choose **Apply this plan**. See [Plan and apply](../use/plan-and-apply.md).

## See plans on the pull request

The plan job prints each plan in its log. To also see them on the pull request, give the `github` forge a `write_token_file` with **Commit statuses: write** and **Pull requests: write**: Writ posts one comment per reviewed commit on the pull request. After merge, a new comment lists the default-branch plans, and each apply sets a `writ/apply: STACK@ENV` commit status. A plan of a `pull_request` run belongs to the pull request its `refs/pull/N/merge` ref points to. See [Merge request comments](merge-request-comments.md).

## Troubleshooting

| Symptom | Fix |
| --- | --- |
| `no token for URL` | Add `permissions: id-token: write` to the workflow or job. |
| `GitHub Actions ... answered 403 to the ID token request` | Add `id-token: write`, or check whether the pull request is from a fork (forks receive no ID token). |
| `401 auth: audience: aud is not writ serve's URL` | Match `WRIT_SERVER` to `url` in `/etc/writ/serve` exactly (same scheme, no trailing slash). |
| `403 denied: project OWNER/REPO (id N) is not a repository of this control plane` | Register the repository at a `github` forge whose `url` matches the token's issuer. |
| `a job of a pull_request_target event may not plan` | Trigger the workflow on `pull_request`, not `pull_request_target`. |
| `still refused the plan with 429 after waiting 15m0s for a plan slot` | Plan slots stayed full for 15 minutes. Lower `max-parallel`, raise `limits.plans_per_principal`, or rerun. |
| `pull request N of repository NAME comes from another repository` | The pull request's head is in a fork. Plan from a branch in the repository itself. |
| `--runs-on LABEL` required | GitHub Enterprise Server requires an explicit Linux runner label. |
| `issuer URL is not the CI issuer of a forge this control plane knows` | Set the `github-actions` issuer `url` to `https://token.actions.githubusercontent.com` or `https://HOST/_services/token`. |

## Next steps

- [Plan and apply](../use/plan-and-apply.md): apply, recover lost responses, and override policy.
- [Set up webhooks](webhooks.md): receive GitHub push events within seconds.
- [Sign in and access](../server/sign-in-and-access.md): configure browser and CLI sign-in, teams, and grants.
- [Set up GitLab CI](gitlab-ci.md): GitLab CI plan jobs.
