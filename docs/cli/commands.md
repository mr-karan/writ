# Commands

Reference for every `writ` subcommand, flag, and `install.sh` option. For day-to-day usage, server and token lookup, environment variables, and version skew, see [Use the CLI](using-the-cli.md).

```sh
writ [--dir DIR] [--env ENV] [--server URL] [--verbose] [--debug] <command> [flags] [args]
```

## Commands

| Command | Purpose |
| --- | --- |
| `writ serve --config FILE` | Run a team control plane. `--check` checks config, policies, isolation, and notifiers without serving; `--check --notify-test` sends a test event to each notifier ([Deploy a server](../server/deploy.md)). |
| `writ serve --dev` | Run a single-user loopback control plane backed by SQLite (`$XDG_DATA_HOME/writ/dev`). `--data`, `--listen`, and `--database` override storage and listen address. See [Dev server config](../server/config.md#writ-serve---dev-defaults). |
| `writ serve rekey --config FILE [--dry-run] [--env ENV]` | Reseal retained HTTP state, saved plans, and secret sets. Use `--dry-run` to count rewrites or `--env` to select one environment. See [Rotate or merge state keys](../server/rotate-state-keys.md). |
| `writ plan` | In a stack directory, plan the current commit of a clean working tree. Infer the environment when exactly one has readable state for the stack. |
| `writ plan --remote --stack NAME --commit SHA` | Plan a commit without a local checkout (CI mode; `--repo NAME` optional in GitLab CI). |
| `writ plan --default-branch` | Plan the newest commit of the repository's default branch, which `writ serve` reads from the Git host itself. In a stack directory, Writ infers the repo and stack. From elsewhere, pass `--stack NAME` and, if needed, `--repo NAME`. Use a personal session. |
| `writ apply --remote ID` | Apply a saved default-branch plan and follow the run. Use `--override REASON` for an overridable policy deny if you have the override grant. First Ctrl-C detaches without stopping the run; sending it again for the same plan starts no second run ([Plan and apply](../use/plan-and-apply.md)). |
| `writ show --remote ID` | Print a stored plan (by ID or ref) or apply run (by ID). |
| `writ status` | List readable stacks with state or live plans, the default-branch plan of each that waits for its apply, and drift. Use `--env ENV` to scope the view. |
| `writ plans` | List plans newest first. Filter by `--env`, `--stack`, `--status`, `--started-by`, `--repo`, `--commit SHA`, or `--mr NUMBER`, and leave out the stale ones with `--hide-stale`. |
| `writ runs --remote` | List apply runs in `--env` newest first (`--stack`, `--limit`). |
| `writ audit --remote` | Query audit rows newest first (`--plan`, `--run`, `--env` + `--stack`, `--person`, `--op`, `--changes`, `--since`, `--until`, `--limit`, `--cursor`) ([Audit log](../use/audit-log.md)). |
| `writ state list` | List the resource instances in the newest `http` backend state of the stack, one address a line. In a stack directory, Writ infers the stack; elsewhere, pass `--stack NAME` and `--env ENV` (requires `read`). |
| `writ state show ADDRESS` | Print one resource instance's attributes as `tofu state show` does, with every secret as `(sensitive value)`. Data sources are refused (requires a person with `read`). |
| `writ output [NAME]` | Print the stack's outputs, or the value of one, with sensitive outputs as `(sensitive value)` (requires `read`). |
| `writ state adopt STACK --env ENV --version N\|--serial N --reason TEXT` | Seal a secret set for the newest HTTP version or S3 serial lacking one (requires human session + `adopt`) ([Adopt existing state](../use/adopt-state.md)). |
| `writ state migrate STACK --env ENV --reason TEXT` | Copy a stack's newest S3 state into Writ's `http` backend as state version 1; afterward, Writ refuses plans of `backend "s3"` code (requires human session + `adopt`) ([Move a stack's state from S3 to Writ](../use/migrate-state.md)). |
| `writ state move FROM TO --env ENV --reason TEXT` | Move every retained HTTP state version to another stack name in the same environment. Requires a person with `adopt` and `admin` on both names. To undo, swap `FROM` and `TO`. Writ then refuses plans and applies under the name you moved state back from. See [Move a stack to another repository](../use/migrate-state.md#move-a-stack-to-another-repository). |
| `writ state pull STACK --env ENV --reason TEXT [--out FILE]` | Print, or write to a new `0600` file, the newest `http` backend state unsealed, with every secret it contains (requires human session + `admin`; audited) ([Get the state back out](../use/migrate-state.md#get-the-state-back-out)). |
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
| `writ version` | Print the version. |
| `writ help [COMMAND]` | Print usage text. |

Remote commands use the selected control plane by default. Scripts can continue to pass `--remote`.

## Flags

| Flag | Commands | Meaning |
| --- | --- | --- |
| `--json` | all except `serve`, `ci`, `status`, `help` | Emit one JSON document on stdout (`--help`/`-h` still prints plain usage) ([JSON output](json-output.md)). |
| `--config FILE`, `--check` | `serve` | Load HCL config at `FILE`. `--check` checks config, policies, isolation, and notifiers without serving. |
| `--notify-test` | `serve` | With `--check`, send a test event to each `notify` destination and fail if any fails. |
| `--dev`, `--data DIR`, `--listen ADDR`, `--database DSN` | `serve` | Run single-user dev mode on loopback (`127.0.0.1:7340` default) with SQLite under `--data` (`$XDG_DATA_HOME/writ/dev` by default). Set `--database` to a Postgres URL to use Postgres. |
| `--out FILE` | `import bulk` | Output `.tf` path (default `imported.tf`). |
| `--imports FILE` | `import accept PLAN` | Manifest written by `writ import bulk` (for example `imported.imports.json`). |
| `--type TYPE`, `--id ID` | `import bulk` | Select objects inline without a selection file (repeat `--id`). |
| `--provider ADDR` | `import bulk` | Provider configuration alias (`NAME.ALIAS`). |
| `--max-objects N`, `--max-bytes N` | `import bulk` | Cap read objects (default `500`) and formatted output size (default `1 MiB`). |
| `--override REASON` | `apply --remote` | Apply despite an overridable policy deny. Requires an `override` grant and a reason of 10 to 500 characters. |
| `--version N`, `--serial N`, `--reason TEXT` | `state adopt` | Target HTTP state version or S3 serial and 10 to 500 character adoption reason. |
| `--reason TEXT` | `state migrate`, `state pull` | Why, 10 to 500 characters (required), recorded in the audit row. |
| `--out FILE` | `state pull` | Write the state to this new file with mode `0600` instead of stdout; never overwrites an existing file. |
| `--device`, `--browser`, `--issuer NAME` | `login` | Force device or PKCE browser flow, or choose among multiple `people` issuers. |
| `--path DIR`, `--prefix PREFIX` | `repo add` | Subdirectory for stack discovery and prefix prepended to stack names. |
| `--repo NAME`, `--envs a,b`, `--writ-version V`, `--runs-on LABEL` | `ci github` | Repository name, environments, the Writ release the workflow installs (`v0.1.9` or later; default: the CLI's version when it is such a release), and the runner label (default `ubuntu-24.04` at github.com; required for GitHub Enterprise Server). |
| `--repo NAME`, `--envs a,b`, `--image IMAGE`, `--component PATH` | `ci gitlab` | Repository name and overrides for generated `.gitlab-ci.yml`. |
| `--slot-wait DURATION` | `plan --remote` | Keep retrying for up to `DURATION` (at most `1h`, counted from before the first token is fetched and covering the lookup of a work tree's repository) while `writ serve` refuses the plan before taking it with a 429 marked `X-Writ-Retry: plan-slots` (busy plan slots) or a 503 marked `forge-rate-limit` (the Git host's rate limit). Waits for the response's `Retry-After`, or backs off with jitter from 5s to 1m. Other 429 and 503 responses aren't retried. Without this flag, a plan request retries like any other request. |
| `--remote` | `plan`, `apply`, `show`, `plans`, `runs`, `audit`, `state`, `output`, `whoami` | Target `writ serve` (`state`, `output`, and `whoami` always target it). |
| `--limit N` | `plans`, `runs`, `audit` (`--remote`) | Page size, 1 to 200 (default `50`). |
| `--status STATUS` | `plans --remote` | Filter by effective plan status (`ready`, `applied`, `no-changes`, etc.). |
| `--started-by person\|ci` | `plans --remote` | Filter by initiator kind. |
| `--hide-stale` | `plans --remote` | Leave out the ready plans that a newer plan replaced: a newer plan of their stack and environment, or of their merge request. The list shows such a plan's status as `stale`. |
| `--plan ID`, `--run ID`, `--person ID`, `--op OP` | `audit --remote` | Filter audit rows by plan, run, person ID, or operation. |
| `--changes` | `audit --remote` | Hide routine read requests (`read`, `state-read`, allowed read-only `GET`/`HEAD`, and successful sign-ins and sign-outs). |
| `--since TIME`, `--until TIME` | `audit --remote` | RFC 3339 lower (inclusive) and upper (exclusive) time bounds. |
| `--cursor C` | `plans`, `audit` (`--remote`) | Pagination cursor from the previous page. |
| `--stack NAME` | `plan`, `plans`, `runs`, `audit` (`--remote`), `state list`, `state show`, `output` | Target stack name (`audit` requires `--env` alongside `--stack`). |
| `--hint-merge-request N` | `plan --remote` | Optional merge request number hint (recorded for MR pipelines only). |
| `--skip-merge-gate` | `plan --remote` | In a GitLab merge request's pipeline, plan even when the default branch has merged changes to the stack that aren't applied ([The merge gate](../ci/gitlab-ci.md#the-merge-gate)). Writ records the skip on the plan, in the audit log, and in the merge request comment. |
| `--commit SHA`, `--repo NAME` | `plan` (`--remote`) | Verify the CI job's commit SHA and select a repository. Use `--repo` with `--default-branch` to select a repository from a personal session. |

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
