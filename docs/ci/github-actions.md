# Set up GitHub Actions

Run OpenTofu plans from GitHub Actions without giving CI jobs a Git checkout, cloud credentials, or state keys. Each job authenticates with its GitHub Actions ID token; teammates approve each plan and apply the merged commit's approved plan.

See [How Writ works](../concepts/how-writ-works.md) for plan statuses and merge matching, and [Plan and apply](../use/plan-and-apply.md) for approvals and applies.

**Limits.** GitHub repository reads, webhooks, and GitHub Actions OIDC support require `v0.1.9` or later. The workflow is verified against a local GitHub Enterprise Server stand-in and Actions token endpoint, not github.com or a live GitHub Enterprise Server. A GitHub Actions token can only plan; approving a run and applying after a merge from a GitHub Actions job aren't built yet, so people approve and apply. For GitLab, see [Set up GitLab CI](gitlab-ci.md).

## Before you begin

- A team's `writ serve` with a `github-actions` issuer named `github`: `url = "https://token.actions.githubusercontent.com"` for github.com, or `https://HOST/_services/token` for GitHub Enterprise Server ([Deploy and operate writ serve](../server/deploy.md)).
- Your GitHub repository registered at a `forge` of kind `github` ([Add a repository](../server/repositories.md)).
- A `people` issuer so teammates can approve and apply ([Sign in and access](../server/sign-in-and-access.md)).

## Print the workflow and server config

Run `writ ci github --repo NAME` to generate the workflow YAML and the `writ serve` team, grant, and approval rule for that repository's numeric ID. The command checks that the repository is registered, uses a GitHub forge, and has at least one served stack, and refuses more than the 256 jobs a matrix allows.

| Flag | Meaning |
| --- | --- |
| `--writ-version V` | Release tag `vX.Y.Z` at or after `v0.1.9` (the first release with GitHub Actions token fetch and `--slot-wait`). Defaults to the CLI's own version when it is such a release; commit-hash builds (such as Nix builds) must set this flag. |
| `--runs-on LABEL` | Runner label. Defaults to `ubuntu-24.04` on github.com; required for GitHub Enterprise Server. |
| `--envs a,b` | Limit the matrix to specific environments. |

`strategy.max-parallel` is set to the lesser of `limits.plans` and `limits.plans_per_principal`, because every job in a run shares one principal (its actor). `writ ci github` reads those limits from `GET /v1/config`, which exposes them only to an `admin`; for other callers it writes `1` with a comment to rerun as an admin.

Each plan step passes `--slot-wait 15m` with a 45-minute job timeout. When `writ serve` refuses a plan before accepting it because plan slots are full or GitHub rate-limits the forge, it returns `429` or `503` with `X-Writ-Retry`. `writ plan --remote` retries with exponential backoff and jitter (5 seconds to 1 minute) for up to 15 minutes, honoring `Retry-After` (seconds or HTTP-date) and fetching a fresh ID token on each try. A `429` or `503` without `X-Writ-Retry` isn't retried because a proxy might have returned it after `writ serve` accepted the plan. The wait clock starts before the first token fetch, no try starts after the deadline, and refused plans don't spend a token. While polling a running plan, `writ` reuses the ID token and fetches a new one if `writ serve` returns `401`.

```
$ writ ci github --repo web --writ-version v0.1.12 --runs-on self-hosted-linux
# .github/workflows/writ-plan.yml: each pull request and each push to the default
# branch plans each stack in each environment with writ serve, which takes the
# repository and the commit from the job's ID token and reads the commit itself, so no
# job checks it out or holds a cloud credential. People approve each plan, in /ui/plans
# or with writ approve --remote ID. After the merge, a person applies a pull request's
# approved plan with writ apply --remote --merged --env ENV --stack NAME --repo REPO
# --commit SHA, naming the merged commit, whose sources must be the plan's.
name: writ plan
on:
  pull_request:
  push:
    branches: ["main"]
permissions:
  contents: read
  id-token: write
defaults:
  run:
    shell: bash
jobs:
  plan:
    # A pull request from a fork and Dependabot's runs get no ID token, so the job skips
    # them, for any event that carries a pull request; the writ job below reports it.
    if: github.actor != 'dependabot[bot]' && (!github.event.pull_request || github.event.pull_request.head.repo.full_name == github.repository)
    runs-on: "self-hosted-linux"
    timeout-minutes: 45
    strategy:
      fail-fast: false
      # writ ci github could not read writ serve's limits, which only an admin may: an admin
      # who runs it again gets the lesser of limits.plans and limits.plans_per_principal.
      max-parallel: 1
      matrix:
        include:
          - stack: "app"
            env: "prod"
    steps:
      - uses: actions/setup-go@b7ad1dad31e06c5925ef5d2fc7ad053ef454303e # v7.0.0
        with:
          go-version: stable
          cache: false
      - name: Install writ
        env:
          WRIT_VERSION: "v0.1.12"
          CGO_ENABLED: "0"
          GOTOOLCHAIN: auto
          GOSUMDB: sum.golang.org
          GOFLAGS: ""
        # go install fetches the release through the Go module proxy and checks its modules
        # against the Go checksum database, not the release's own files; a runner must not
        # exempt github.com/mr-karan/writ with GONOSUMDB or GOPRIVATE. The binary goes to a
        # directory of this job only, and a failed step stops the job, so a runner never
        # plans with a writ left from before.
        run: |
          set -euo pipefail
          export GOBIN="$RUNNER_TEMP/writ-bin"
          rm -rf "$GOBIN"
          go install "github.com/mr-karan/writ/cmd/writ@${WRIT_VERSION}"
          test "$("$GOBIN/writ" version)" = "writ ${WRIT_VERSION}"
          echo "$GOBIN" >> "$GITHUB_PATH"
      - name: Plan
        env:
          WRIT_SERVER: "http://127.0.0.1:34789"
          WRIT_REPO: "web"
          WRIT_STACK: ${{ matrix.stack }}
          WRIT_ENV: ${{ matrix.env }}
        # writ asks GitHub Actions for the job's ID token, whose audience is WRIT_SERVER;
        # writ serve refuses a commit or a repository other than the token's. While writ serve's
        # plan slots are busy, as with overlapping runs, writ asks again for up to 15m.
        run: |
          set -euo pipefail
          writ plan --remote --env "$WRIT_ENV" --stack "$WRIT_STACK" --repo "$WRIT_REPO" --commit "$GITHUB_SHA" --slot-wait 15m
  writ:
    # The one check to require. It passes when every plan passed, or when the plan job was
    # skipped, as for a fork's or Dependabot's pull request, whose per-stack checks GitHub
    # never makes; it fails when a plan failed or was cancelled.
    needs: plan
    if: always()
    runs-on: "self-hosted-linux"
    timeout-minutes: 5
    steps:
      - name: Check the plans
        env:
          RESULT: ${{ needs.plan.result }}
        run: |
          set -euo pipefail
          case "$RESULT" in
            success|skipped) echo "writ plan: $RESULT" ;;
            *) echo "writ plan: $RESULT" >&2; exit 1 ;;
          esac

# The writ serve config: the team and grant of this repository's workflow runs, by the
# repository's id, 777001, which a renamed or moved repository keeps, and an approval rule.
# The issuer named github is GitHub Actions' token issuer: kind github-actions, at
# https://token.actions.githubusercontent.com, or https://HOST/_services/token on GitHub
# Enterprise Server.
team "web_ci" {
  issuer = "github"
  match  = { repository_id = ["777001"] }
}
grant {
  teams  = ["web_ci"]
  stacks = ["app"]
  envs   = ["prod"]
  can    = ["read", "plan"]
}
approval {
  stacks = ["app"]
  envs   = ["prod"]
  risks  = ["create", "update", "replace", "delete", "data-loss"]
  need   = 1
}
# Grant approve and apply on these stacks to a team of a people issuer.

# Repository settings of acme/web: protect main, and require the one check named writ, not
# the per-stack plan checks.
# max-parallel is 1: an admin who runs writ ci github again gets writ serve's own limit.
```

Output of a real run against a loopback stand-in for `writ serve` that answers for a GitHub Enterprise Server repository, 2026-12-01. The server URL, runner label, and repository ID belong to the stand-in. Run the command against your own control plane and copy what it prints.

1. Save the printed YAML as `.github/workflows/writ-plan.yml`.
2. Add the printed HCL blocks to `/etc/writ/serve`, grant `approve` and `apply` to a team on your `people` issuer, and restart `writ serve`.
3. Protect the default branch and require only the `writ` check, not the per-stack `plan` checks.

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

## Apply after the merge

Pull request plans run against `refs/pull/N/merge`, so their sources match the merged commit on the default branch. After merging, a person with `apply` runs:

```sh
writ apply --remote --merged --env prod --stack app --repo web --commit MERGED_SHA
```

If `writ serve` sets `apply_from = "default-branch"`, apply the default branch's plan instead: the workflow above already plans each push to `main`, and a person applies that plan with **Apply this plan** on its page or with `writ apply --remote ID`. `--merged` then matches only plans of the default branch ([Apply only the default branch's plan](../use/plan-and-apply.md#apply-only-the-default-branchs-plan)).

See [Plan and apply](../use/plan-and-apply.md) for merged applies and approval workflows.

## See plans on the pull request

The plan job prints each plan in its log. To also see them on the pull request, give the `github` forge a `write_token_file` with **Commit statuses: write** and **Pull requests: write**: Writ then keeps one comment on each pull request with every stack's plan and the next step, says when the default branch's plan is ready to apply after the merge, and sets a `writ/apply: STACK@ENV` commit status for each apply. A plan of a `pull_request` run belongs to the pull request its `refs/pull/N/merge` ref names. See [Merge request comments](merge-request-comments.md).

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

- [Plan and apply](../use/plan-and-apply.md): approve, apply, recover lost responses, and override rules.
- [Set up webhooks](webhooks.md): receive GitHub push events within seconds.
- [Sign in and access](../server/sign-in-and-access.md): configure browser and CLI sign-in, teams, and grants.
- [Set up GitLab CI](gitlab-ci.md): GitLab CI alternative with plan, approve, and apply jobs.
