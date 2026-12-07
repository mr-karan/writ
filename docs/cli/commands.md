# Commands

Reference for every `writ` subcommand, flag, and `install.sh` option. For day-to-day usage, server and token lookup, environment variables, and version skew, see [Use the CLI](using-the-cli.md).

```sh
writ [--dir DIR] [--env ENV] [--server URL] [--verbose] [--debug] <command> [flags] [args]
```

## Commands

| Command | Purpose |
| --- | --- |
| `writ serve --config FILE` | Run a team control plane. `--check` validates config, policies, isolation, and notifiers without serving; `--check --notify-test` sends a test event to each notifier ([Deploy a server](../server/deploy.md)). |
| `writ serve --dev` | Run a single-user loopback control plane backed by SQLite (`$XDG_DATA_HOME/writ/dev`). `--data`, `--listen`, and `--database` override storage/address; `--config FILE` accepts `forge`, `repo`, `poll_every`, `poll_every_with_hook`, `tofu`, and `policy` ([Deploy a server](../server/deploy.md)). |
| `writ plan` | In a stack directory, plan the current commit of a clean working tree. Infer the environment when exactly one holds readable state for the stack. |
| `writ plan --remote --stack NAME --commit SHA` | Plan a commit without a local checkout (CI mode; `--repo NAME` optional in GitLab CI). |
| `writ plan --default-branch` | Plan the newest commit of the repository's default branch, which `writ serve` reads from the Git host itself. In a stack directory, Writ infers the repo and stack. From elsewhere, pass `--stack NAME` and, if needed, `--repo NAME`. The plan records the branch, so it applies under `apply_from = "default-branch"`. Not for CI jobs. |
| `writ approve --remote ID` | Approve another person's plan (`--withdraw` revokes your approval before apply starts) ([Plan and apply](../use/plan-and-apply.md)). |
| `writ approve --remote --pipeline` | In CI, approve all live plans in the current pipeline atomically (passes with no-op if all plans are `no-changes`). |
| `writ reject --remote ID --reason TEXT` | End a pending or approved plan so it is never approved or applied; for its author or a person who may approve it. Prints `Rejected plan ID for ENV (STACK): REASON.`, or the `writ.remote-plan/v0` document with `--json` ([Reject a plan](../use/plan-and-apply.md#reject-a-plan)). |
| `writ apply` | In a stack directory, show the latest applicable default-branch plan, ask for confirmation, and follow the run. Pass `--yes` to skip confirmation. |
| `writ apply ID` | Apply an approved plan and follow it (`--override REASON` covers missing approvals and eligible policy denies for a person with `override`). First Ctrl-C detaches without stopping the run; uses an idempotency key for lost-response recovery ([Plan and apply](../use/plan-and-apply.md)). |
| `writ apply --remote --merged --env ENV --stack NAME` | Apply the approved plan whose sources match the merged default-branch commit (CI token `sha`, or `--repo` + `--commit`). Exits 0 if a current `no-changes` plan matches. |
| `writ apply --remote --yes` | Plan and immediately apply when the plan needs no approval (exits 0 with no run on `no-changes`). |
| `writ show --remote ID` | Print a stored plan (by ID or ref) or apply run (by ID). |
| `writ show --remote --request KEY` | Query the outcome of an apply idempotency `KEY` and close it if no run started. |
| `writ status` | List readable stacks with state or live plans, including default-branch plans that need approval or apply, and drift. Use `--env ENV` to scope the view. |
| `writ plans` | List plans newest first. Filter by `--env`, `--stack`, `--status`, `--started-by`, `--repo`, `--commit SHA`, or `--mr NUMBER`. |
| `writ runs --remote` | List apply runs in `--env` newest first (`--stack`, `--limit`). |
| `writ audit --remote` | Query audit rows newest first (`--plan`, `--run`, `--env` + `--stack`, `--person`, `--op`, `--changes`, `--since`, `--until`, `--limit`, `--cursor`) ([Audit log](../use/audit-log.md)). |
| `writ state adopt STACK --env ENV --version N\|--serial N --reason TEXT` | Seal a secret set for the newest HTTP version or S3 serial lacking one (requires human session + `adopt`) ([Adopt existing state](../use/adopt-state.md)). |
| `writ state migrate STACK --env ENV --reason TEXT` | Copy a stack's newest S3 state into Writ's `http` backend as state version 1; afterwards plans of `backend "s3"` code are refused (requires human session + `adopt`) ([Move a stack's state from S3 to Writ](../use/migrate-state.md)). |
| `writ state move FROM TO --env ENV --reason TEXT` | Move every retained HTTP state version to another stack name in the same environment. Requires a person with `adopt` and `admin` on both names. To undo, swap `FROM` and `TO`. Writ then refuses plans and applies under the name you moved state back from. See [Move a stack to another repository](../use/migrate-state.md#move-a-stack-to-another-repository). |
| `writ state pull STACK --env ENV --reason TEXT [--out FILE]` | Print, or write to a new `0600` file, the newest `http` backend state unsealed, with every secret it holds (requires human session + `admin`; audited) ([Get the state back out](../use/migrate-state.md#get-the-state-back-out)). |
| `writ repo add NAME FORGE/PROJECT` | Register a GitHub or GitLab repository (`--path`, `--prefix`; requires global `admin`) ([Repositories](../server/repositories.md)). |
| `writ repo add [NAME] DIR` | Under `writ serve --dev`, register a local Git repository (such as `.`). |
| `writ repo list`, `writ repo show NAME` | List registered repositories or inspect one repository's discovered stacks. |
| `writ ci github --repo NAME` | Generate a GitHub Actions workflow that plans each stack on `pull_request` and `push`, and server HCL config for a repository's ID (`--envs`, `--writ-version`, `--runs-on`) ([Set up GitHub Actions](../ci/github-actions.md)). |
| `writ ci gitlab --repo NAME` | Generate `.gitlab-ci.yml` jobs and server HCL config for a repository's project ID (`--envs`, `--image`, `--component`) ([Set up GitLab CI](../ci/gitlab-ci.md)). |
| `writ ui` | Print the control UI URL (and a one-time 10-minute sign-in link under `writ serve --dev`). |
| `writ login [URL]` | Sign in via OAuth device flow or loopback PKCE browser flow (`--device`, `--browser`, `--issuer`), saving the session to `~/.config/writ/sessions.json` ([Sign-in and access](../server/sign-in-and-access.md)). |
| `writ logout [URL]` | Revoke your session on `writ serve` and remove it from `sessions.json`. |
| `writ whoami` | Print selected control plane, token source, principal, teams, and grants (accepts `--remote`). |
| `writ import bulk SELECTION.json` | Read existing objects via pinned providers and write `imported.tf` + `imported.imports.json` without modifying state (`--type` + `--id` skips the JSON file) ([Import existing objects](../use/import.md)). |
| `writ import accept --imports FILE PLAN` | Verify a saved OpenTofu plan (or JSON plan for no-op imports) imports only the objects in `FILE` ([Import existing objects](../use/import.md)). |
| `writ agent init` | Install the Writ skill into `.agents/skills/writ` and `.claude/skills/writ` and add a marked section to `AGENTS.md` (`--print`, `--force`) ([Use Writ with a coding agent](../agents/agents.md)). |
| `writ mcp` | Run the stdio MCP server for stacks under `--dir` (`--allow-providers` enables `import_bulk` and provider downloads in `schema`) ([Use Writ with a coding agent](../agents/agents.md)). |
| `writ version` | Print the version. |
| `writ help [COMMAND]` | Print usage text. |

Remote commands use the selected control plane by default. Scripts can continue to pass `--remote`.

## Flags

| Flag | Commands | Meaning |
| --- | --- | --- |
| `--json` | all except `serve`, `mcp`, `ci`, `help` | Emit one JSON document on stdout (`--help`/`-h` still prints plain usage) ([JSON output](json-output.md)). |
| `--config FILE`, `--check` | `serve` | Load HCL config at `FILE`. `--check` validates config, policies, isolation, and notifiers without serving. |
| `--notify-test` | `serve` | With `--check`, send a test event to each `notify` destination and fail if any fails. |
| `--dev`, `--data DIR`, `--listen ADDR`, `--database DSN` | `serve` | Run single-user dev mode on loopback (`127.0.0.1:7340` default), storing files under `--data` (`$XDG_DATA_HOME/writ/dev`) and SQLite or Postgres at `--database`. Use `--config FILE` for `policy`, `tofu`, `forge`, `repo`, `poll_every`, and `poll_every_with_hook`. |
| `--out FILE` | `import bulk` | Output `.tf` path (default `imported.tf`). |
| `--imports FILE` | `import accept PLAN` | Manifest written by `writ import bulk` (for example `imported.imports.json`). |
| `--type TYPE`, `--id ID` | `import bulk` | Select objects inline without a selection file (repeat `--id`). |
| `--provider ADDR` | `import bulk` | Provider configuration alias (`NAME.ALIAS`). |
| `--max-objects N`, `--max-bytes N` | `import bulk` | Cap read objects (default `500`) and formatted output size (default `1 MiB`). |
| `--print`, `--force` | `agent init` | Preview files without writing (`--print`) or overwrite modified skill files (`--force`). |
| `--allow-providers` | `mcp` | Enable `import_bulk` and allow `schema` to download uncached providers. |
| `--yes` | `apply` | Skip confirmation for the selected plan. The explicit `apply --remote --yes` and `apply --server URL --yes` forms still plan before applying. |
| `--merged` | `apply --remote` | Apply the approved plan matching the merged default-branch commit's sources. |
| `--reason TEXT` | `reject --remote` | Why the plan should not apply, 10 to 500 characters (required). |
| `--override REASON` | `apply --remote` | Skip approval rules with a 10 to 500 character reason (requires `override`; never bypasses mandatory policy). |
| `--withdraw`, `--pipeline` | `approve --remote` | Revoke your approval (`--withdraw`) or approve all live plans in the CI pipeline (`--pipeline`). |
| `--request KEY` | `show --remote` | Query or close an apply request idempotency key. |
| `--version N`, `--serial N`, `--reason TEXT` | `state adopt` | Target HTTP state version or S3 serial and 10 to 500 character adoption reason. |
| `--reason TEXT` | `state migrate`, `state pull` | Why, 10 to 500 characters (required), recorded in the audit row. |
| `--out FILE` | `state pull` | Write the state to this new file with mode `0600` instead of stdout; an existing file is never replaced. |
| `--device`, `--browser`, `--issuer NAME` | `login` | Force device or PKCE browser flow, or choose among multiple `people` issuers. |
| `--path DIR`, `--prefix PREFIX` | `repo add` | Subdirectory for stack discovery and prefix prepended to stack names. |
| `--repo NAME`, `--envs a,b`, `--writ-version V`, `--runs-on LABEL` | `ci github` | Repository name, environments, the Writ release the workflow installs (`v0.1.9` or later; default: the CLI's version when it is such a release), and the runner label (default `ubuntu-24.04` at github.com; required for GitHub Enterprise Server). |
| `--repo NAME`, `--envs a,b`, `--image IMAGE`, `--component PATH` | `ci gitlab` | Repository name and overrides for generated `.gitlab-ci.yml`. |
| `--slot-wait DURATION` | `plan --remote` | Keep asking for up to `DURATION` (at most `1h`, counted from before the first token is fetched, and covering the lookup of a work tree's repository) while `writ serve` refuses the plan before taking it, with a 429 marked `X-Writ-Retry: plan-slots` (busy plan slots) or a 503 marked `forge-rate-limit` (the Git host's rate limit). Waits for the answer's `Retry-After`, else backs off with jitter from 5s to 1m. Any other 429 or 503 isn't retried. Without the flag, a plan request is retried as every request is. |
| `--remote` | `plan`, `apply`, `approve`, `show`, `plans`, `runs`, `audit`, `state`, `whoami` | Target `writ serve` (`state` and `whoami` always target it). |
| `--limit N` | `plans`, `runs`, `audit` (`--remote`) | Page size, 1 to 200 (default `50`). |
| `--status STATUS` | `plans --remote` | Filter by effective plan status (`pending`, `applied`, `no-changes`, etc.). |
| `--started-by person\|ci` | `plans --remote` | Filter by initiator kind. |
| `--plan ID`, `--run ID`, `--person ID`, `--op OP` | `audit --remote` | Filter audit rows by plan, run, person ID, or operation. |
| `--changes` | `audit --remote` | Hide routine read requests (`read`, `state-read`, allowed read-only `GET`/`HEAD`, and successful sign-ins and sign-outs). |
| `--since TIME`, `--until TIME` | `audit --remote` | RFC 3339 lower (inclusive) and upper (exclusive) time bounds. |
| `--cursor C` | `plans`, `audit` (`--remote`) | Pagination cursor from the previous page. |
| `--stack NAME` | `plan`, `apply`, `plans`, `runs`, `audit` (`--remote`) | Target stack name (`audit` requires `--env` alongside `--stack`). |
| `--hint-merge-request N` | `plan --remote` | Optional merge request number hint (recorded for MR pipelines only). |
| `--commit SHA`, `--repo NAME` | `plan`, `apply` (`--remote`) | Commit SHA and repository name without a local checkout. |

### Global flags

Accepted before or after the subcommand:

| Flag | Meaning |
| --- | --- |
| `--dir DIR` | Stack directory (default `.`). |
| `--env ENV` | Target environment (same as `WRIT_ENV`). |
| `--server URL` | Control plane URL or `dev` (implies `--remote`; takes precedence over `WRIT_SERVER` and sessions). |
| `--verbose` | Explain how Writ selected the server, repository, stack, environment, and plan on stderr. |
| `--debug` | Add control-plane HTTP methods, routes, status, timing, and retries to the verbose output. |

## install.sh flags

The [install script](../get-started/install.md#the-install-script) takes these flags, passed through a pipe with `sh -s --`.

The script refuses to overwrite a symlink or directory at the target path, rejects `--version` values outside `[A-Za-z0-9._-]`, and never follows symlinks when it installs.

| Flag | Env var | Meaning |
| --- | --- | --- |
| `--version V` | `WRIT_VERSION` | Release tag to install. Default: the latest release, or the release whose `install.sh` you downloaded. |
| `--dir DIR` | `WRIT_INSTALL_DIR` | Install directory. Default `~/.local/bin`. |
| `--from DIR` | | Install from a local directory with no network. |
| `--insecure-skip-signature` | | Skip signature verification (still checks SHA-256 and warns). |
| | `WRIT_MINISIGN_PUBKEY` | Override the release public key. |
| | `WRIT_BASE_URL` | Override the download base URL (`https://`). |

## See also

- [Use the CLI](using-the-cli.md): server and token lookup, output formatting, environment variables, and version skew.
- [Errors](errors.md): exit codes and error classes.
- [JSON output](json-output.md): `--json` schemas for every command.
