# Use Writ with a coding agent

Let a coding agent edit OpenTofu code, commit, request a remote plan, and inspect masked output without cloud credentials, state access, or approval authority. For exact tool inputs, outputs, and refusal actions, see [MCP tool reference](mcp-reference.md).

## Before you begin

- A repository registered with a control plane ([Repositories](../server/repositories.md)), or `writ serve --dev` with a local repository.
- `writ` on `PATH`, signed in with `writ login` or able to find `writ serve --dev` ([Using the CLI](../cli/using-the-cli.md)).

## Install the Claude Code plugin

For Claude Code on your own machine, install the `writ` plugin from this repository's marketplace:

```
/plugin install writ --marketplace mr-karan/writ
```

On older Claude Code, add the marketplace first: `/plugin marketplace add mr-karan/writ`, then `/plugin install writ@writ`. The plugin holds the same skill that `writ agent init` writes, and starts `writ mcp --dir` on the project's directory, so the `writ` binary must be on `PATH`. Its version is the Writ release it came with; keep `writ` at the same version. Other agents that read skill directories can use [`skills/writ/`](../../skills/writ/SKILL.md) from this repository.

To set the skill up inside a repository for everyone who clones it, use `writ agent init` instead.

## 1. Set up a repository with `writ agent init`

Run `writ agent init` (targets `--dir`, default `.`) to install the agent instructions and skill files:

- `.agents/skills/writ/SKILL.md` and `reference.md` (a copy of [MCP tool reference](mcp-reference.md)).
- `.claude/skills/writ/SKILL.md` and `reference.md` (exact copies, not symlinks, because `writ serve` refuses repositories with symlinks).
- A marked section in `AGENTS.md` directing agents to commit, plan remotely, and never apply or approve.

```
$ writ agent init
appended AGENTS.md
created .agents/skills/writ/SKILL.md
created .agents/skills/writ/reference.md
created .claude/skills/writ/SKILL.md
created .claude/skills/writ/reference.md
```

Real run, 2026-11-15. Running it again reports each file `unchanged`.

### How `writ agent init` treats your files

- `AGENTS.md` updates only between Writ's marker lines, leaving surrounding bytes untouched. Malformed or duplicate markers return an error without editing the file.
- Modified skill files are kept with a warning unless you pass `--force`.
- `--print` outputs the generated files without touching disk.
- `AGENTS.md` can be a symlink to a regular file inside `--dir`. Symlinks that escape `--dir`, and absolute symlinks on `.agents` or `.claude`, fail.
- `writ agent init` never writes through a symlink at `.agents/skills/writ` or `.claude/skills/writ`. `--force` replaces the symlink itself.

## 2. Wire `writ mcp` into your agent

`writ mcp` runs a stdio Model Context Protocol server for stacks under `--dir` (default `.`), using your normal Writ auth (`--server`, `WRIT_SERVER`, `writ login`, or `writ serve --dev`).

| Tool | Purpose |
| --- | --- |
| `plan` | Requests and waits for a commit plan (policy verdict first) |
| `get_plan` | Reads a plan as text or `writ.remote-plan/v0` (optional `addresses` filter) |
| `list_plans` | Lists environment plans (`writ.remote-plans/v0`) with filters and cursor |
| `policy` | Returns server policy sets and `.rego` source (`writ.policy/v0`) |
| `runs` | Lists environment applies or fetches one masked apply run |
| `drift` | Lists OpenTofu stacks with index version, outside writes, and latest drift check |
| `state_index` | Lists managed resources for one stack from the state index |
| `schema` | Returns provider resource and data schemas from `.terraform.lock.hcl` and local cache |
| `import_accept` | Verifies a remote plan imports only the objects in an imports manifest |
| `import_bulk` | Generates `resource` and `import` blocks (enabled only with `--allow-providers`) |

### Add it to Claude Code

```
$ claude mcp add --scope project writ -- writ mcp
Added stdio MCP server writ with command: writ mcp to project config
```

Output of Claude Code 2.1.318, 2026-11-10. Tools appear as `mcp__writ__plan`, `mcp__writ__get_plan`, and so on.

Any MCP client that supports stdio servers wires in the same way by running `writ mcp` (pass `--dir DIR` to confine file access to one repository, and `--allow-providers` only when you intend local provider reads).

> **Warning:** under `writ serve --dev` with a local repository added by `writ repo add`, the agent can commit locally, so a commit plan proves clean local files, not peer review.

## The plan loop the skill teaches

1. Check resource attributes with `schema` before editing `.tf` files.
2. Commit changes (Writ plans commits, never dirty working trees).
3. Call `plan` in the stack directory (passing `env` on a team control plane).
4. Read the masked plan. Fix errors, commit, and re-plan.
5. On a [policy](../policies/write-a-policy.md) deny, inspect the rule through `policy`, update the code to satisfy it, commit, and re-plan.
6. Return the plan ID, summary of changes, and required approvers, then stop.

The skill forbids running `tofu` or `terraform` locally, applying, and approving. If an agent ignores the skill, the control plane still enforces the boundary: authors can't approve their own plans, and `writ mcp` has no approve or apply tool.

## Guarantees and bounds

Key guarantees:

- **Minimal mutation:** `plan` creates a remote plan; `import_bulk` creates two new files without overwriting. All other tools are read-only. No tool approves, applies, or writes state.
- **One concurrent plan:** `writ mcp` allows only one in-flight `plan` call per process so an agent can't exhaust shared server slots.
- **Masked output only:** Every plan, run, drift check, and state index comes from Writ's masked server documents.
- **Policy visibility:** `plan` and `get_plan` move the stored policy verdict and results (`OUTCOME: [SET, LEVEL] RULE: MESSAGE`, denies first) to the top of text output so truncation never hides a deny.
- **Import safety:** `import_accept` checks remote plans (refusing in-place updates; those require `writ import accept` on a saved plan) and omits raw import IDs from refusals.

Response and per-call bounds:

- Max tool response: `64 KiB` and `50` diagnostics. Oversized JSON documents fall back to a valid truncated JSON envelope keeping `format`, `ok`, up to `32 KiB` of `policy` results (`omitted_results`), `truncated: true`, and `message`.
- Plan text includes up to `20` policy results (denies first) plus a count of the rest.
- Per-call caps: `schema` (1 to 20 types, 50 field patterns), `get_plan` (50 addresses), `state_index` (20 types), `import_bulk` (1 to 100 IDs).

## Files, work trees, and Git isolation

### Files under `--dir`

- Tool `dir` paths must stay inside `--dir`. Files a tool reads (`.terraform.lock.hcl` for `schema`, the imports file for `import_accept`) are confined to `--dir`, so escaping and absolute symlinks fail. The check is on paths: a hard link or bind mount under `--dir` to a file outside it is read.
- `schema` reads providers from `WRIT_CACHE_DIR`, verified against `.terraform.lock.hcl` hashes, and downloads nothing unless `--allow-providers` is passed. If the cache lacks a provider's schema, Writ starts the provider once, with no configuration, to report it, even without `--allow-providers`.
- `import_bulk` exists only with `--allow-providers`, because it runs stack providers with `writ mcp`'s local credentials and network access.

### Planning from a work tree

Calling `plan` with `dir` plans the checked-out commit (Linux only, regular `.git` directory inside `--dir`). Pass `stack` and `commit` instead to skip reading local files.

`plan` with `dir` refuses:

- Linked worktrees or submodules (`.git` as a file), or repositories with `.git/commondir` or `.git/objects/info/alternates`.
- Repositories outside `--dir` or unregistered on the control plane.
- Dirty working trees in the stack or its local modules: Writ runs `git status` scoped to the stack directory and every local module directory referenced by its `.tf` or `.tofu` files. Any edit, untracked non-ignored file, deletion, mode change, symlink replacement, or moved submodule commit refuses the plan (showing up to three paths). Files outside those directories don't block planning.
- Files marked `assume-unchanged` or `skip-worktree` in the Git index (clear with `git update-index --no-assume-unchanged --no-skip-worktree`).

### How Writ runs Git

`writ mcp` runs only `git config`, `git rev-parse`, `git ls-files`, `git status`, `git symbolic-ref`, and `git branch --contains`, with `core.fsmonitor=false`, `core.hooksPath=/dev/null`, optional locks disabled, clean/smudge/process filters neutralized (Writ lists the filter drivers and runs `git status` as two commands, so a config that changes between them isn't covered), no system or global config, no inherited `GIT_*` variables, `GIT_ALLOW_PROTOCOL=""`, `GIT_NO_LAZY_FETCH=1`, and `GIT_NO_REPLACE_OBJECTS=1`. `writ serve --dev` uses the same isolation when reading local commits.

**Limits:** `.git/info/grafts`, `.git/shallow`, and symlinks or `include.path` inside `.git/` aren't confined to `--dir`.

## Troubleshooting

| Problem | Fix |
| --- | --- |
| `writ agent init` warns `kept .agents/skills/writ/...` | Your files differ from this version. `writ agent init --force` overwrites them. |
| Second `plan` call refused | `writ mcp` runs one plan at a time. Wait for the active one. |
| `import_bulk` missing | Pass `--allow-providers` to `writ mcp`, only when you intend local cloud reads. |
| Symlink errors in `writ agent init` | Remove symlinks under `.agents/skills/writ` or `.claude/skills/writ` (or pass `--force`), and avoid symlinks pointing outside `--dir`. |
| `plan` refused for a dirty tree, linked worktree, or index flags | Commit or clean the stack and its local modules, or pass `stack` and `commit` instead of `dir`. |

## Next steps

- [MCP tool reference](mcp-reference.md): exact tool inputs, outputs, and refusal recovery.
- [Write and test a policy](../policies/write-a-policy.md): enforce rules agents can't override.
- [Plan and apply](../use/plan-and-apply.md): review, approve, and apply plans an agent creates.
