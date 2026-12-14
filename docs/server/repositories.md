# Add a repository

Register a GitHub, GitHub Enterprise Server, GitLab, or local (`--dev`) repository so `writ serve` reads commits by SHA, verifies every Git SHA-1 blob ID, and discovers OpenTofu stacks. Clients never upload stack files to a team server.

## Configure a Git host

### GitHub

Create a fine-grained PAT with **Contents: read** and **Metadata: read**, then add a `forge` block (`url` defaults to `https://github.com`; set `https://HOST` for GHES):

```hcl
forge "github" {
  kind            = "github"
  read_token_file = "/run/secrets/writ/github_read"
}
```

Calls `https://api.github.com` (or `HOST/api/v3`) with `Authorization: Bearer`. Rate limits (`403`/`429` with `Retry-After`, `X-RateLimit-Remaining: 0` with `X-RateLimit-Reset`, or secondary `403` for 1m) pause calls to that host until reset (max 1h).

### GitLab

Create a token with Reporter role and `read_api` scope (group/project token on Self-Managed, Dedicated, Premium, or Ultimate; bot PAT on GitLab.com Free; deploy tokens fail):

```hcl
forge "gitlab" {
  kind            = "gitlab"
  url             = "https://gitlab.com"
  read_token_file = "/run/secrets/writ/gitlab_read"
}
```

Sends `PRIVATE-TOKEN`. A `429` fails only that call and retries on the next poll.

### Token handling and limits

- `read_token_file` is re-read on every call (rotate without restart). Redirects are off; raw responses and tokens are never echoed.
- Optional keys (`ca_file`, `write_token_file`, `poll_every` default `60s`): [Server config](config.md#forge-and-repo). Team servers read over HTTPS and need `git` on `PATH` only for `git::https://` modules.
- **Limits:** GitHub reads and GitLab `read_api` coverage are tested against local stand-ins, not live GitHub, GHES, or GitLab.

## Add a repository

### Pin in server config (recommended)

Any `repo` block disables `POST /v1/repos` and makes polling reconcile the database to match config:

```hcl
repo {
  name    = "infra"
  forge   = "github"
  project = "acme/infra"
  path    = "infra"
}
```

For GitLab, set `forge = "gitlab"` and `project = "namespace/project"`.

### Add from the CLI or control UI

With global `admin` (`envs = ["*"]`, `stacks = ["**"]`) and no `repo` blocks in config:

```sh
writ repo add NAME FORGE/PROJECT [--path DIR] [--prefix TEAM/]
```

`FORGE` is a `forge` block name or host, `PROJECT` is `OWNER/REPO` (GitHub) or `namespace/project` (GitLab), and `--path` scopes discovery. Writ resolves the numeric project ID, discovers stacks, and suggests `writ ci github/gitlab --repo NAME`. Also available at `/ui/repos/new`, `/ui/repos`, and `/ui/repos/NAME`.

### Add a local repository (`--dev`)

Inside a repo owned by the `writ serve --dev` user (requires `git` on `PATH`):

```sh
writ repo add .
```

Reads committed Git objects only (never the working tree) with hooks, `core.fsmonitor`, global/system config (including `safe.directory`), `GIT_*` env vars, replacements, and network transports disabled. Follows `.git/objects/info/alternates`, `.git/commondir`, and `.git` files.

## Repository, stack, and prefix rules

Any directory under `path` with `.terraform.lock.hcl` and `.tf` or `.tofu` files is a stack, served in every configured env when `tofu` is set (repos with no stacks are refused). `prefix` (ending in `/`) prepends to stack names (`payments/` + `network` = `payments/network`). Inspect with `writ repo list` and `writ repo show NAME`.

### Transaction rules when adding a repository

| Rule | Detail |
| --- | --- |
| Global `admin` | Needs `envs = ["*"]` and `stacks` matching all 64 depths (e.g. `["**"]`). In `--dev`, `dev` team can add any repo. |
| Unique names and targets | No duplicate `name`, or duplicate `project` + `path`. |
| Unique stack names | Stack names are global per server. Pass `--prefix TEAM/` on collisions. |
| Disjoint prefixes | Can't nest (`payments/` vs `payments/eu/`). Same prefix or unprefixed is allowed; bad pinned blocks are skipped and logged. |
| No stack under another prefix | Unprefixed `a/x` conflicts with prefix `a/` (and vice versa). Polling rejects bad commits and keeps the previous head. |

### What a stack can't contain

| Rule | Refused |
| --- | --- |
| Files | Missing `.terraform.lock.hcl`; `.terraform/`; `.tf.json`/`.tofu.json`; symlinks under `path`. Submodules ignored. |
| Backend | Anything except empty `backend "http" {}` or allow-listed `backend "s3"` ([S3 backend rules](aws-credentials.md#s3-backend-rules)). Missing backend and `cloud {}` refused. |
| Module `source` | Non-literals, or anything outside: relative paths (`./`, `../`) inside `path`; registries (`[HOST/]NS/NAME/SYS[//SUBDIR]`); remote `git::`, `hg::`, `s3::`, `gcs::`, `http::`, `https::`, `github.com/`, `bitbucket.org/`. |
| Module address parts | Query params besides literal `ref` and `depth` (`checksum`, `archive`, `filename`, `sshkey`, `rev`, S3 params), `#`, `file:` (even percent-encoded), backslashes, absolute/`~`/Windows/UNC paths, `oci://`. |
| Size and fetch limits | `1 MiB` per `.tf`/`.tofu`/`.tfvars`/lock; `16 MiB` other file; `2,000` files or `64 MiB` total; `2,000` lock files (`16 MiB`); `20,000` tree entries; `1 MiB` tree page; `8 MiB` API response; `10s` per HTTP call. |

## Default branch planning

On a new default-branch head, Writ diffs stack sources and local modules and plans changed stacks in envs with prior state or a prior successful plan.

- Source read errors retry at the same head; after two failed polls and 5 minutes, Writ advances the head and surfaces the error on the plan page.
- Tracked stacks re-check when a plan expires or an apply ends. No-change plans wait for source changes or applies; refusals wait for the next head; failures retry and fire `plan-failed` once.
- Only default-branch plans can apply, checking the live head and allowing unrelated commits.

## Troubleshooting

| Problem | Fix |
| --- | --- |
| `409 usage: the config pins the repositories with repos` | `repo` blocks disable `POST /v1/repos`. Edit config and restart. |
| Stack collision (`409`) | Set `--prefix TEAM/` or `prefix = "TEAM/"`. |
| Prefix overlap refused | Use non-nesting prefixes. |
| `writ repo add .` Git ownership error | Repo must be owned by the `--dev` user (`safe.directory` is ignored). |
| Refused for symlinks / missing lock file | Remove symlinks under `path` and commit `.terraform.lock.hcl`. |
| `404` adding GitHub or GitLab repo | Check `FORGE/PROJECT` and read token permissions. |
| `the forge limits the rate of calls until ...` | GitHub rate limit active; resumes after the shown time. |

## Next steps

[GitHub Actions](../ci/github-actions.md) · [GitLab CI](../ci/gitlab-ci.md) · [Server config](config.md#forge-and-repo) · [API repository routes](api.md#repository-routes)
