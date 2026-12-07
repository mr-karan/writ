# Add a repository

Register a Git repository so `writ serve` can read its commits and discover OpenTofu stacks. Clients never upload stack files to a team control plane: `writ serve` fetches commits from Git by SHA, verifies each file's Git SHA-1 blob ID, and plans those exact bytes.

GitHub (github.com or GitHub Enterprise Server) and GitLab are supported remote Git hosts.

## Before you begin

- **Team control plane:** a `forge` block with a read-only GitHub or GitLab token. To add repositories from the CLI or API instead of pinning them in config, you need global `admin` (`envs = ["*"]`, `stacks = ["**"]`).
- **Git:** `git` on `PATH` for `writ` and `writ serve --dev`. The Nix package includes it; the standalone binary and container image don't. A team's `writ serve` reads GitHub and GitLab over HTTPS and needs `git` only if stacks clone `git::https://` modules ([Install](../get-started/install.md)).

## Configure a Git host

### GitHub

1. Create a fine-grained personal access token with access to the target repositories and repository permissions **Contents: read** and **Metadata: read**. A GitHub App isn't built yet (`app_id` and `key_file` are reserved and refused).
2. Add a `forge` block of kind `github` to `/etc/writ/serve` (`url` defaults to `https://github.com`; set `https://HOST` for GitHub Enterprise Server):

   ```hcl
   forge "github" {
     kind            = "github"
     read_token_file = "/run/secrets/writ/github_read"
   }
   ```

   Writ calls `https://api.github.com` for github.com and `HOST/api/v3` for GitHub Enterprise Server, sending the token as `Authorization: Bearer`. On a rate-limit response (`403` or `429` with `Retry-After`, `X-RateLimit-Remaining: 0` with `X-RateLimit-Reset`, or a `403` naming a secondary rate limit, held for 1 minute), Writ pauses all calls to that forge until the limit resets (at most 1 hour).

### GitLab

1. Create a read token with `read_api` scope:

   | GitLab tier | Read token |
   | --- | --- |
   | Self-Managed, Dedicated, GitLab.com Premium or Ultimate | Group or project access token, Reporter role, `read_api` |
   | GitLab.com Free | Bot user personal access token, Reporter role on the group, `read_api` |

   Don't use deploy tokens; GitLab's REST API rejects them.

2. Add a `forge` block to `/etc/writ/serve`:

   ```hcl
   forge "gitlab" {
     kind            = "gitlab"
     url             = "https://gitlab.com"
     read_token_file = "/run/secrets/writ/gitlab_read"
   }
   ```

   Writ sends the token in `PRIVATE-TOKEN`. A GitLab `429` fails only that call, and the next poll tries again.

### Forge token handling and polling

- `read_token_file` is re-read on every call, so you can rotate tokens without restarting `writ serve`.
- Calls run with redirects disabled. Writ never echoes raw Git host responses in API replies, logs, or database rows; read tokens are redacted from errors and refused if echoed back.
- Optional `forge` keys (`ca_file`, `write_token_file`) and `poll_every` (default `60s`) / `poll_every_with_hook` (default `5m`) are in [Server config: forge and repo](config.md#forge-and-repo).

**Limits.** GitHub reads are tested against a local GitHub stand-in, not github.com or a live GitHub Enterprise Server. `read_api` coverage of GitLab's tree and raw blob endpoints hasn't been verified against a live GitLab instance.

## Add a GitHub repository or GitLab project

### Pin in server config (recommended)

Most teams pin repositories with `repo` blocks in `/etc/writ/serve` so config review governs them. When any `repo` block is present, `POST /v1/repos` is disabled and the poller reconciles the database to match the config. Pinned repositories can also receive [webhooks](../ci/webhooks.md):

```hcl
repo {
  name    = "infra"
  forge   = "github"
  project = "acme/infra"
  path    = "infra"
}
```

On GitLab, set `forge = "gitlab"` and `project = "namespace/project"`.

### Add from the CLI or control UI

With global `admin` (and no `repo` blocks in config), run:

```sh
writ repo add NAME FORGE/PROJECT [--path DIR] [--prefix TEAM/]
```

`FORGE` is a `forge` block's name or host, `--path` limits stack discovery to a subdirectory, and `PROJECT` is `OWNER/REPO` on GitHub (for example `github.com/acme/infra`) or `namespace/project` on GitLab. `writ serve` resolves the numeric project ID, reads the default branch head with the read token, discovers stacks, and suggests `writ ci github --repo NAME` or `writ ci gitlab --repo NAME`.

You can also add repositories in `/ui/repos/new` (using the same validation as `POST /v1/repos`), view poll and webhook status at `/ui/repos`, inspect stacks at `/ui/repos/NAME`, or follow `/ui/start`.

## Add a local repository to writ serve --dev

From inside the repository, run `writ repo add .`. Writ registers the enclosing Git repository, sets `path` to your current directory relative to the repo root, and names it after that directory:

```
$ writ repo add .
Repository demo: /home/alice/demo, path the root, branch main.
Read main at 42bf997f from the local repository: 1 file, 1 stack.
STACK  SERVED
app    dev
Next: in a clean work tree of it, writ plan --remote plans the commit you are on.
```

- `writ serve --dev` never reads your working tree. It reads commits via `git` with hooks, `core.fsmonitor`, system and global config, `GIT_*` env vars, replacement objects, and network transports disabled.
- Unlike `writ mcp`'s `plan` tool, it follows `.git/objects/info/alternates`, `.git/commondir`, and `.git` files because a person registered the repository.
- Because `git` ignores global config including `safe.directory`, the repository must be owned by the user running `writ serve --dev`.

## Repository, stack, and prefix rules

Any directory under `path` containing a `.terraform.lock.hcl` and `.tf` or `.tofu` files is an OpenTofu stack. When `tofu` is configured, every discovered stack is served in every configured environment, bounded by grants. A repository with no stacks under `path` is refused.

```
$ writ repo list
NAME  PROJECT           PATH      BRANCH  HEAD      STACKS  LAST POLL
demo  /home/alice/demo  the root  main    42bf997f  1       2026-11-16T03:29:49Z
```

Use `writ repo show NAME` to list one repository's stacks.

A repository's `prefix` (ending in `/`) prepends to each stack directory (`prefix = "payments/"` + `network` = `payments/network`). Grants and state key off this full name.

### Rules for adding a repository

Writ checks these rules inside the database transaction that stores the repository, so concurrent adds can't both succeed:

| Rule | Detail |
| --- | --- |
| Global `admin` scope | Only grants with `envs = ["*"]` count, and their `stacks` patterns must match every depth up to 64 parts (the max for a 128-character name). A pattern of `*` parts matches one exact depth; `stacks = ["**"]` alone covers every depth. On `writ serve --dev`, the `dev` team can add any repository. |
| Unique names and targets | No two repositories share a `name`, or the same `project` and `path`. |
| Unique stack names | Stack names are global per control plane because state is stored by stack name. On a collision, pass `--prefix TEAM/` (or `prefix = "TEAM/"`). |
| Disjoint prefixes | No prefix can start with another's (`payments/` and `payments/eu/` are refused together). Two repositories can share the exact same prefix, or one can have none. Pinned `repo` blocks follow the same rule; offending entries are skipped and logged. |
| No stack under another's prefix | An unprefixed stack `a/x` is refused next to a repository with prefix `a/`, and the reverse. Polling enforces this on new commits: Writ refuses the commit, keeps the previous head, and records the error until fixed. |

### What a stack can't contain

Before OpenTofu runs, Writ refuses a commit or stack for any of these:

| Rule | Refused |
| --- | --- |
| Files | Missing `.terraform.lock.hcl`; committed `.terraform/` directory; any `.tf.json`, `.tofu.json`, or `.writ` file; any symlink under `path`. Submodules are ignored. |
| Backend | Anything except an empty `backend "http" {}` or an allow-listed `backend "s3"` ([AWS roles, credentials, and S3 state](aws-credentials.md#s3-backend-rules)). Missing backends and `cloud {}` are refused. |
| Module `source` | Non-literal sources, or anything other than: a relative path (`./`, `../`) inside `path`; a registry address (`[HOST/]NS/NAME/SYS[//SUBDIR]`); or a remote address (`git::`, `hg::`, `s3::`, `gcs::`, `http::`, `https::`, `github.com/`, `bitbucket.org/`). |
| Module address parts | Any query parameter other than literal `ref` and `depth` (so `checksum`, `archive`, `filename`, `sshkey`, `rev`, S3 credential params, and so on), `#` fragments, `file:` (even percent-encoded), backslashes, absolute paths, `~`, Windows and UNC paths, `oci://`. |
| Size and fetch limits | `1 MiB` per `.tf`, `.tofu`, `.tfvars`, or lock file; `16 MiB` per other file; `2,000` files or `64 MiB` across a stack and local modules; `2,000` lock files (`16 MiB` total); `20,000` tree entries; `1 MiB` per tree page; `8 MiB` per other API response; `10s` per Git host HTTP call. |

## Troubleshooting

| Problem | Fix |
| --- | --- |
| `409 usage: the config pins the repositories with repos` | `repo` blocks disable `POST /v1/repos`. Edit the config and restart `writ serve`. |
| Stack name collision (`409`) | Another repository defines that stack. Set `--prefix TEAM/` or `prefix = "TEAM/"`. |
| Prefix overlap refused | Prefixes can't nest (`payments/` and `payments/eu/`). Pick disjoint prefixes. |
| `writ repo add .` fails with a Git ownership error | `writ serve --dev` ignores global `safe.directory`. The repository must be owned by the user running it. |
| Commit refused for symlinks or a missing lock file | Remove symlinks under `path` and commit `.terraform.lock.hcl` in every stack directory. |
| `404` adding a GitHub repository | The repository doesn't exist, or the fine-grained token lacks access to it (GitHub returns `404` for both). |
| `the forge limits the rate of calls until ...` | GitHub rate-limited the forge (primary or secondary). `writ serve` waits until the time shown and resumes at the next poll. |
| `404` adding a GitLab project | The project doesn't exist or the read token lacks Reporter + `read_api` access. Check `FORGE/PROJECT` and token permissions. |

## Next steps

- [Set up webhooks](../ci/webhooks.md): read pushed default-branch commits in seconds.
- [Set up GitHub Actions](../ci/github-actions.md) or [Set up GitLab CI](../ci/gitlab-ci.md): generate CI workflows and server config.
- [Server config: forge and repo](config.md#forge-and-repo): full key reference.
- [API: Repository routes](api.md#repository-routes): HTTP API behind `writ repo add`.

## Default branch planning

After a poll or webhook sees a new default-branch head, Writ compares each stack's sources and local modules. It plans changed stacks in environments where it holds the stack's state or where a plan succeeded.

Writ retries a stack source read error at the same head. If the read still fails after two failed polls and at least five minutes since the first failure, Writ treats the stack as changed and advances the repository's head. The plan reads the new head's stack sources and shows any error on the plan page.

Writ checks tracked stacks again when a plan expires or an apply ends. A plan with no changes waits for the next source change or apply. A refusal waits for the next head. Writ retries failures and sends a `plan-failed` notification for the first failure in the series.

Writ can replace a plan rejected in an older version by planning the same sources again.

Only plans from the default branch can apply. The apply checks the live branch head and allows commits that leave the stack's sources alone.
