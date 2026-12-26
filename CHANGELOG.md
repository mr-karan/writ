# Changelog

Writ's notable changes, newest first. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow [Semantic Versioning](https://semver.org/). Until 1.0, a minor version may change behavior.

## Unreleased

### Changed

- The control UI compresses the overview, the stacks list, and the settings with gzip, so they open sooner on a slow link. With 130 stacks, the overview and the stacks list are about 11 times smaller. Every other page stays uncompressed: a compressed page's size could help someone who watches the network guess what it holds. See [Security headers and browser behavior](docs/use/control-ui.md#security-headers-and-browser-behavior).
### Fixed

- `writ import` no longer fails with `type dynamic is not supported in version 0` on a provider that has a data source with an attribute of any type. Writ reads no data source. A resource type with such an attribute still stops it.
- `writ serve --check` refuses an empty `tofu.binary` as an error in the config, with its line. Before, the check of OpenTofu failed later, without the setting's name.
- A repository's page in the control UI returns `404` for a name with `?` or `#` after it. Before, it showed the repository under the wrong name.
### Upgrade notes

- If your server sets `HTTPS_PROXY` and a forge or an issuer sets `ca_file`, Writ now calls that host through the proxy. If the proxy can't reach it, add the host to `NO_PROXY` before you upgrade.

### Fixed

- `writ serve` uses `HTTPS_PROXY` for a forge or an issuer that sets `ca_file`, as it does without `ca_file`. Before, it called the host directly, which fails on a network that only allows the proxy.

## 0.2.9 - 2026-12-25

### Upgrade notes

- There's no migration and no config change. You can start v0.2.8 again on a database that v0.2.9 used.
- A write to an S3 state made outside Writ can take up to 30 minutes to show, instead of 5. This also delays its `outside-write` notification.
- A new line in a live run log shows up to half a second later.
- Writ no longer adds `audit_stacks` rows for audit rows without an environment. The audit log returns the same rows. If your own SQL reads `audit_stacks`, read the `stacks` column of `audit` for these rows.
- Stop v0.2.8 only when no apply is running. It kills a running apply when it stops, and the state of what that apply created is lost. The same is true if you go back to v0.2.8 later.
- Give your service manager a long stop timeout. When `writ serve` stops, it now waits up to 2 hours for running applies. Under systemd, set `KillMode=mixed` and `TimeoutStopSec`. Under Nomad, raise three settings: the task's `kill_timeout`, the client's `max_kill_timeout`, which caps it at `30s` by default, and the job's `progress_deadline`, which must be longer than `kill_timeout`. See [Stop during an apply](docs/server/deploy.md#stop-during-an-apply).
- If Writ is killed during that wait, the stack's next plan can fail with `no secret set for state version N`. OpenTofu's last stored state is kept, but Writ didn't get to seal the secrets it masks for it. [Adopt that state](docs/use/adopt-state.md), then plan again. A change that was still running can be missing from the state, so check for it at the provider before you apply.

  ```sh
  writ state adopt app --env prod --version 7 --reason "writ serve was killed during an apply"
  ```

### Added

- `GET /v1/plans/{id}/status` returns only a plan's `status` and `newer_plan`, as `writ.plan-status/v0`. It takes `wait`, as `GET /v1/plans/{id}` does, and never calls the Git host or evaluates a policy.

### Changed

- The page of a plan still being created reloads once, when the plan ends. Before, it reloaded every 3 seconds. Without JavaScript, it still does.
- An open page of a ready plan checks for changes with `GET /v1/plans/{id}/status`. Before, each check every 15 seconds read the whole plan, called the Git host for the default branch's newest commit, and evaluated the apply-time policy.
- A plan, apply, or drift check starts sooner when `writ serve` already installed the providers of its `.terraform.lock.hcl`: it no longer runs an extra `tofu init` to install them again, and runs that start together no longer wait for each other to do so. Each run still checks every provider against the lock file's hashes. If you clear `tofu.plugin_cache` while `writ serve` runs, the next run installs the providers again.
- On a new default-branch commit, Writ keeps the stack files it reads from the Git host. Before, it read the files that no plan had stored yet twice at every commit, and kept none of them. A repository with more of these files than Writ could read in 2 minutes stayed at its old commit, because each poll started again. Now the next poll goes on from where the last one stopped.
- Writ reads the state of an unchanged S3 stack less often. Each read is an OpenTofu job. The wait between reads doubles from 5 up to 30 minutes. A plan or drift check that runs sooner still notices a write made outside Writ, and a new serial, an apply, or an adoption sets the wait back to 5 minutes. See [The state index](docs/concepts/how-writ-works.md#the-state-index).
- When Writ can't index a state because it has no secret set, it logs the reason once as a warning, not every 5 minutes as an error.
- Drift checks no longer render the plan's text, so each one runs one OpenTofu process less.
- A page view no longer writes an `audit_stacks` row for each stack the page lists.

### Fixed

- Stopping `writ serve` no longer kills a running apply, which lost the state of what the apply had created. Writ interrupts OpenTofu as it does at `limits.apply_timeout`: OpenTofu starts no more changes, finishes the ones it started, and writes its state. The run ends `failed`; plan again to apply the rest. Until then, Writ serves reads and returns `503` for new work.
- The log on a run's page no longer stops for five seconds when an apply writes many lines a second. `GET /v1/runs/{id}/log` with `wait` gathers new lines for up to half a second before it returns, so following a run takes about two requests a second at most. Before, each line could cost a request, which passed `limits.requests_per_second`.
- `writ serve --check` prints whole durations. It printed a `drift.every` of `30m` as `checked every 3`, and an `aws.session` of `20m` as `sessions of 2`.
- `writ serve --check` prints a team's warnings in the same order each time, and a `tofu.binary` that isn't a string as one error, not two.
- `--server` no longer overrides `--remote=false`. The command is refused, as it is without `--server`.

## 0.2.8 - 2026-12-18

### Changed

- Replaced `preview_provider_env` and `preview_refresh` in `env` blocks with a single `merge_request_plans` block taking `provider_env` (a map of `provider_env` names to files, or `{}` for none) and optional `refresh` (`true` by default; `false` runs `tofu plan -refresh=false` and is required with `provider_env = {}`). Omit the block to give merge request plans the environment's `provider_env` and refresh. `writ serve --check`, `GET /v1/config` (`envs[].merge_request_plans`), plan notes, and refusal warnings now describe `merge_request_plans` in plain words. No database migration is required. See [Credentials for merge request plans](docs/server/aws-credentials.md#credentials-for-merge-request-plans).

### Deprecated

- `env.preview_provider_env` and `env.preview_refresh` are still accepted and translated to `merge_request_plans`, with a `writ serve --check` warning naming the replacement.

## 0.2.7 - 2026-12-18

### Added

- `preview_provider_env` takes a map of `provider_env` names to files. A preview, which would otherwise get none of `provider_env`, gets the map's values and plans with refresh, so with a provider's read-only token, data sources and `import` blocks work in merge request plans. For a provider with no read-only token, map only the values that aren't its credential and set `preview_refresh = false`, and a preview plans with `-refresh=false`. A name the map leaves out is withheld as with `false`, and each map name must be in `provider_env`. Plans of the default branch's head, drift checks, and applies keep `provider_env`. Every run's mask learns the map's values. `GET /v1/plans/{id}` returns `"preview_provider_env": true` for such a preview, and `"no_refresh": true` with `preview_refresh = false`. Its text says which values it ran with, and a failed one gets a warning that names the setting. `GET /v1/config` adds `preview_provider_env_names` and `preview_refresh`, and `writ serve --check` prints both and warns under `egress_mode` `off` or `report`. Migration 0039 adds the `preview_env` column. See [Keep provider_env out of previews](docs/server/aws-credentials.md#keep-provider_env-out-of-previews).

### Changed

- A merge request comment on a plan that failed, or that OpenTofu refused, shows the plan's first error, and the warning of a preview that ran without the environment's `provider_env`. Before, it said only `This plan is failed` or `This plan is refused`.
- The sentence that says why a plan can't apply reads as a sentence for every status, in `apply_blocked`, the control UI, and comments: `This plan failed.`, `OpenTofu couldn't complete this plan.`, `Writ is still creating this plan.`, `This plan is being applied.`, `This plan was rejected.`, and `This plan changes nothing.` It always ends with a period, so a merged plan's line no longer runs it into the comparison with the reviewed plan.
- A drift check that finds no change outside OpenTofu, only merged code not applied yet, is `unapplied`, not `drifted`. The Drift page, the overview's alerts and **Drifted** count, and `writ status` leave it out of drift, and the Stacks page and `writ status` list the stack as waiting to apply. A `drift` notifier sends no "Drift found" for it under either `drift_mode`, and sends "Drift cleared" when it follows drift outside OpenTofu. `GET /v1/drift` returns `"status": "unapplied"` with an empty `drifted_since`. Writ still stores such a check as drifted and derives the status when it reads one, so there's no migration.

## 0.2.6 - 2026-12-17

### Changed

- When more drift checks or plans of a default branch are due than Writ has plan slots for, Writ starts the next one as soon as a slot frees. Before, a drift check waited up to 30 seconds and a default-branch plan up to 10 seconds for the next scan. How long one plan takes is unchanged.

## 0.2.5 - 2026-12-17

### Added

- Each merge request or pull request has one page in the control UI, `/ui/repos/{name}/merge-requests/{number}`, which stays the same for every push. It shows the current plan of each `stack@env`, stacks the newest commit dropped, plans and runs after the merge, and earlier commits. Plan pages, **Plans**, **Waiting to apply**, the command palette (`!N` or `#N`), and merge request comments link to it. `GET /v1/repos/{name}/merge-requests/{number}` returns the same as `writ.merge-request/v0`.
- **Waiting to apply**, **Plans**, and **Runs** show only your own with **Show: mine**. A plan is yours when you started it, opened its merge request, or merged it. A run is yours when you started it.
- **Waiting to apply** also filters by stack name and status, **Runs** by stack name, status, and override, **Drift** by stack name and status, and **Stacks** by status. Filters stay in the URL and when you switch environment.
- **Runs** pages through older runs, as `GET /v1/applies` does with `cursor` and `next`.
- A plan page searches its changes by resource address, and shows its page links above the changes too.
- A drift check page links each resource and shows its masked values before and after. `GET /v1/drift/{id}` returns them as `changes[].values`. Writ keeps up to 64 KiB of them for each check, from this version on.
- **Audit** filters by result, and by a person's name as well as their ID. A stack page links to its audit log.
- Plan, run, and drift check pages open from the first 8 or more characters of an ID when one record you can read matches. The API still needs the full ID.
- `GET /v1/plans` takes `stack_contains` and `mine`, `GET /v1/applies` takes `stack_contains`, `status`, `mine`, and `override`, and `GET /v1/audit` takes `result`. A plan adds `yours`, `merge.author_display`, and the apply-time policy decision as `apply_verdict.policy`.

### Changed

- The stack filter of **Plans** and **Runs** matches part of a name. Before, it matched only a full name.
- A stack's **Resources** tab shows 200 resources on a page. Search, groups, and counts still cover all of them.
- **Audit** takes plain UTC dates, and shows an invalid filter beside the form with what you typed, in place of an error page.

### Fixed

- **Plans** and **Runs** open on **All** when nothing is live, not on an idle environment.
- **Overview** and **Stacks** open an idle environment you can read, where they answered `400`.
- A superseded plan links to the plan and run that replaced it.
- A ready plan that policy blocks at apply time says so, and lists the rules that block it.
- **Getting started** marks **First apply** done after an apply, and says what each stack count counts.
- Relative times update while a page stays open.
- The environment tabs scroll to the open tab on a narrow screen and show that more follow.
- **Settings** shows sizes in KiB or MiB and long periods in days.

## 0.2.4 - 2026-12-17

### Added

- A plan page and a stack's **Resources** tab warn when another stack also manages a resource, and link to that stack. `GET /v1/plans/{id}` and `GET /v1/index` list such resources as `shared`. [Two stacks manage one resource](docs/use/plan-and-apply.md#two-stacks-manage-one-resource) says what Writ compares and how to fix it.

### Changed

- A merge request comment counts the resources a plan forgets, and says they are not destroyed. Before, a plan that only forgets read as all zeros.
- A merge request comment lists the stacks whose plans change nothing on one line, after the stacks that change. They no longer count toward the 20 stacks a comment shows.
- A refused apply or override says which permission is missing, on which stack, and what to ask an administrator for. When grants cover only some of a plan's risk classes, it names every class they miss, not only the first.
- A plan page left open in another tab rechecks the plan when you return to it, so it does not offer a plan someone already applied. The page shows who started the plan's run and when, and a refused apply links back to the plan.
- A plan page shows each policy result under its rule's title and description, linked to the rule on **Policies**, and links the resource a message names to its change in the plan.

## 0.2.3 - 2026-12-15

### Changed

- A "Drift found" message in Slack or Mattermost lists what drifted: up to five changes made outside OpenTofu, each with its address and the attributes that changed, then up to five changes of merged code not applied yet. A `webhook` notifier receives the same list as `drift`.

## 0.2.2 - 2026-12-14

### Fixed

- A plan or drift check no longer fails with "writ could not measure the run's directory" when OpenTofu removes a directory while Writ measures it for `limits.run_scratch`. Writ counts a removed directory as empty.

## 0.2.1 - 2026-12-14

### Added

- **Waiting to apply** and **Drift** in the control UI sidebar and command palette. Both pages filter by environment and show only plans and stacks you can read. The Drift page lists drifted stacks and shows the reason for each failed check.

### Fixed

- Writ stops checking a stack removed from every default branch when its newest state is indexed and empty. It keeps the state versions and resumes checks when the stack returns to a default branch.
- Writ stops checking an old stack name when its newest S3 state was migrated to another stack in the same environment. The audit log records why Writ stopped checking a stack.

## 0.2.0 - 2026-12-12

### Changed

- When Linux refuses namespaces, as Docker does under its default seccomp profile, `writ serve --dev` runs OpenTofu as your user without run isolation, as it does on macOS, and says so in its startup log and in `/healthz`. Before, it reported that OpenTofu was missing and refused every stack. A team `writ serve` still refuses to run OpenTofu without namespaces.
- When `writ serve --dev` can't run OpenTofu, `/healthz` answers 503 with `"ok": false` and the cause, the startup line says OpenTofu is unavailable, and `writ repo add` and each plan name the same cause.
- Writ's mark is a W, in the control UI and its icon.
- A release runs the CI checks before it builds, and takes its notes from this changelog.

### Fixed

- `writ serve --dev` plans and applies on macOS. Before, every OpenTofu step failed, because Writ asked Linux's `/proc` for the run's directory.
- On macOS, and on Linux without namespaces, each OpenTofu step gets a private temporary directory, in Writ's `TMPDIR` when a socket path there fits and in `/tmp` otherwise, removed when the step ends, so a provider's socket path fits macOS's limit with the default data directory.
- `install.sh` sets `umask 022`, so the directories it makes are never writable by other users.

## 0.1.39 - 2026-12-12

### Changed

- A merge request's plan of a stack that no default branch holds yet, with its state on S3, still fails with `no secret set for state version N`, but now says to merge, plan the stack on the default branch, and then adopt. It no longer offers a `writ state adopt` command, which Writ refuses until a default branch holds the stack. After the merge, plan the stack once on the default branch before you adopt it. See [Adopt state](docs/use/adopt-state.md).

### Fixed

- A merge request's plan no longer makes a stack that no default branch holds a drift target. Its read of the stack's state on S3 used to start tracking the stack@env, so every drift check of it failed with `no repository of this control plane holds STACK as an OpenTofu stack at the head of its default branch` and sent a **Drift check failed** alert. Writ now records such a read only when a default branch's head holds the stack or Writ already tracks it. A drift check that finds a stack that only such reads back stops tracking it, with no alert. A stack that a default branch held, and that an apply, an adoption, or a default-branch plan backs, still fails and says to add it back. See [Drift](docs/use/drift.md).
- A drift alert no longer says "Merged code not applied yet" when the only planned change sets back what someone changed outside OpenTofu. Such a resource counts once, under `outside`, in alerts, the control UI, and `writ status`. A replace, an unknown value, a sensitive value, or a value the mask hides still counts as `code`.

## 0.1.38 - 2026-12-11

### Added

- `preview_provider_env` in an `env` block, for a provider whose only credential can write. With `preview_provider_env = false`, a plan gets the environment's `provider_env` only when it's of the default branch and its stack sources match those at the branch's head as the Git host shows it. Every other plan, such as one of a merge request, a pull request, or an older commit of the default branch, is a preview that runs `tofu plan -refresh=false` and gets none of `provider_env`. A `TF_VAR_*` name whose variable has no default and takes a string gets an empty value, and every other name is left out. The credential is only as safe as push protection on the default branch, and a preview still reads the stack's state, so use the setting with `egress_mode = "enforce"`; `writ serve --check` warns otherwise. Drift checks keep `provider_env` and refresh, and `plan_role` is unchanged. A preview with a plan ends its text with a `No refresh:` line, a failed one gets a warning that names the setting, and `GET /v1/plans/{id}` returns `"no_refresh": true` for both. `writ serve --check` and `GET /v1/config` show each environment's setting. Migration 0037 adds the `no_refresh` column. See [Keep provider_env out of previews](docs/server/aws-credentials.md#keep-provider_env-out-of-previews).
- The Plans page can hide stale plans, the ready plans a newer plan replaced. The **Stale plans** picker sets `hide_stale=true` or `hide_stale=false` in the URL, so it works with scripts off and stays in filter, tab, and pagination links, environment tabs included. The **Status: ready** view hides stale plans unless you pick **shown**; every other view shows them. A ready plan is stale when it has a `newer_plan` or when a newer plan of its merge request superseded it. `GET /v1/plans?hide_stale=true` and `writ plans --hide-stale` leave such plans out before the page is cut, and `writ plans` prints their status as `stale`. See [Control UI](docs/use/control-ui.md#plans).

### Changed

- On the Plans page, the environment tabs keep the status, starter, and stale filters, and the **Expires** column is empty for a stale plan.
- The Plans page's stack filter says it takes the full stack name, which is what it matches.

### Fixed

- Settings write the audit and spent plan retention as `720h`, in place of `720h0m0s`.
- On a phone, the Overview's **Waiting to apply** rows put **Review and apply** under their text, so the stack name and the merge request have the width of the screen. Stack names in plan lists wrap in place of running past the card.
- The Overview, Stacks, and the sidebar no longer count a stale plan as a ready plan. A stack whose only ready plans are stale no longer shows as waiting, `GET /v1/overview` leaves them out of `plans.ready` and no longer reads them into its 200 ready plans, and Writ no longer raises a **Plan expires soon** alert for a plan that can't apply.

## 0.1.37 - 2026-12-11

### Added

- Labels on merge requests and pull requests. With `merge_request_labels = true` in a `forge` block, Writ sets labels that sum up the newest plan of each stack of the commit it planned last, once none of that commit's plans for the merge request is still planning: `writ: no-changes`, `writ: changes`, `writ: import`, `writ: destroy`, `writ: forget`, `writ: data-loss`, `writ: policy-denied`, and `writ: plan-failed`. `writ: forget` marks a plan that removes a resource from state and leaves its object, as `removed { lifecycle { destroy = false } }` does. Writ creates a missing label with a fixed color and description, removes its own labels that no longer hold, and never changes a label without the `writ: ` prefix. A label write that fails doesn't fail the plan or the comment, and Settings records it. The write token needs no other scope. `GET /v1/config` shows the key as each forge's `merge_request_labels`. See [Labels](docs/ci/merge-request-comments.md#labels).
- A command palette in the control UI. Press `Ctrl K` (`Cmd K` on macOS), press `/` outside a text field, or click the shortcut button in the sidebar header to search pages, the `stack@env` pairs you can read, and recent plans and runs. It lists the stacks the Overview lists, at most 200, plus those of recent plans and runs; past that, it links to the Stacks page. Paste a plan ID, plan ref, or run ID to open it. `GET /ui/palette` serves the list through your browser session, limited by your `read` grants. See [Control UI](docs/use/control-ui.md#navigation-and-pages).

### Changed

- Control UI pages and `GET /v1/overview` send fewer database statements. Writ writes the stacks of an audit row in one statement, where it wrote one for each stack, and reads drift for every environment in one query, where it read each environment apart. Plan lists no longer read plan documents or plan text, and plans, applies, and drift checks read a stack's state version without its sealed state.
- On narrow screens, the control UI's sidebar opens as a drawer over the page with a backdrop, in place of pushing the page down. `Esc` or a click on the backdrop closes it, and it closes when the window narrows from desktop width.

### Fixed

- Stack pages (`/ui/stack`), resource pages (`/ui/stack/resource`), and drift check pages (`/ui/drift/{id}`) highlight **Stacks** in the sidebar. Before, they highlighted **Overview**.

## 0.1.36 - 2026-12-10

### Added

- The Overview and each stack page list the plans that wait for an apply under **Waiting to apply**: for each stack, its default branch's newest plan while it is `planning`, `ready`, or `applying`, with the merge request it came from and who merged it. `GET /v1/plans?pending=true` and the overview's `pending` field return the same list from one query, and a plan's `merge` points to the merge request. `writ status` reads it too.
- The merge gate: a GitLab merge request's plan job fails while the default branch has merged changes to the stack that aren't applied, with "Apply plan ID first (URL), then retry this job." It plans nothing when the merge request leaves the stack unchanged, and waits while Writ plans the default branch or applies its plan. `writ plan --skip-merge-gate` skips it, and Writ records the skip on the plan, in the audit log, and in the merge request comment. The GitLab component passes the flag when the merge request has the label `writ-merge-anyway`. See [The merge gate](docs/ci/gitlab-ci.md#the-merge-gate).
- The plan page, `writ plan --remote`, and `writ show` show a plan's changes as OpenTofu prints them. Writ keeps the text `tofu show` prints for each OpenTofu plan, after the mask, and `GET /v1/plans/{id}` serves it as `tofu_text`. A plan without that text, such as one created before this version or one whose text the mask withheld, shows a diff Writ builds from the masked plan, says why, and serves the reason as `tofu_text_note`. Migration 0036 adds the two columns. See [OpenTofu's plan text](docs/server/secrets.md#opentofus-plan-text).
- `writ state list`, `writ state show ADDRESS`, and `writ output [NAME]` read the newest state version of a stack on Writ's `http` backend, as `tofu state list`, `tofu state show`, and `tofu output` print them. A value OpenTofu marks sensitive and a secret Writ knows print as `(sensitive value)`. The control UI's resource page shows the same attributes. The API routes are `GET /v1/state/resources` and `GET /v1/state/outputs`. Data sources are listed without their values, and only a signed-in person can read a resource's attributes. `writ state pull` stays admin-only. See [Using the CLI](docs/cli/using-the-cli.md).

### Changed

- A plan applies at most once, so `POST /v1/runs` for a plan that already has a run returns `202` with that run and starts none. The response carries a warning when another person started the run. After a dropped connection, a timeout, a `429` or a `503`, `writ apply --remote` sends the same request again and follows the returned run. See [Repeating an apply request](docs/server/api.md#repeating-an-apply-request).
- A plan with changes of a merge request, another branch, or a commit with no branch ends `preview` and keeps no saved plan. `ready` now means only a default-branch plan that a person can apply, so ready counts, `GET /v1/plans?status=ready`, and plan expiry alerts no longer include previews. An upgrade moves live plans of other branches to `preview`, and each plan's timeline records the move.
- The database stores a live plan as `ready`, the status the API returns, in place of `pending` or `approved`. Migration 0035 moves the stored rows and their plan events, and the plans table's status CHECK no longer takes the two names. A timeline keeps its past approval events, and a plan rejected before stays `rejected`.
- Writ no longer hides values by attribute name. It hides what OpenTofu marks sensitive and the secrets it knows: sensitive variables, `provider_env` values, and the state's secret set. A value OpenTofu doesn't mark, such as `metadata_options.http_tokens` or the minimum length of a password policy, now shows in plans, apply events, and the state index, as it does in the state. See [Secrets and the mask](docs/server/secrets.md).

### Removed

- Webhooks from Git hosts. `POST /v1/hooks/{forge}/{repo}`, the `writ.hook/v0` document, the config keys `poll_every_with_hook` and `repo.webhook_secret_file`, the `hook` and `hook_at` fields of `writ.repo/v0`, and the webhook chip in the control UI are gone. Writ reads each repository's default branch every `poll_every`. Remove those keys from `/etc/writ/serve` before you upgrade, since `writ serve` refuses an unknown key, and delete the webhook at your Git host.
- `writ mcp` and `writ agent init`. The MCP server, the Writ skill it installed (`skills/writ`), the Claude Code plugin (`plugin/`, `.claude-plugin/`), and the `writ.agent-init/v0` and `writ.provider-schema/v0` documents are gone. A coding agent runs the CLI with `--json`.
- The NixOS module (`nixosModules.writ`, `nixosModules.writ-serve`, `services.writ`). Run `writ serve` from the release binary, the container image, or the flake's package under a unit of your own.
- The plan approval, withdrawal and rejection routes, which returned `410`, and the `recorded_approvals` field of `writ.remote-plan/v0`. `writ show` and the plan page no longer list past approvals. A plan rejected before v0.1.32 still shows as `rejected`.
- Speculative plans. A plan's `source.kind` is `commit` or absent, never `speculative`, and the `speculative` apply refusal is gone: a plan with no commit is refused as not of the default branch.
- The messages for settings, fields and flags removed in earlier versions. `writ serve` now refuses `approval`, `apply_from`, `plan_default_branch`, `providers_dir`, `provider`, `limits.files`, `env.secret_env`, `env.state`, `approve` in a grant's `can`, `notify.approval_mentions`, and `forge.app_id` and `forge.key_file` as unknown settings. `POST /v1/runs` refuses `merged`, `env` and `stacks` as unknown fields, and `writ apply` refuses `--merged`, `--yes`, `--repo`, `--commit` and `--stack` as unknown flags.
- The refusal of a stack directory that has a `.writ` file. Writ ignores such files.
- Apply request keys. `POST /v1/runs` ignores the `Idempotency-Key` header, and `POST /v1/apply-requests/{key}/outcome`, the `writ.apply-outcome/v0` document, `writ show --request KEY`, and the `outcome` and `key_closed` fields of a refusal of `POST /v1/runs` are gone. See Changed.
- The **Needs apply** and **By stack** views of the Plans page, with their lanes by source and their search and source, repository, author, and time filters. The Plans page lists every plan newest first. A link to `/ui/plans?view=apply` opens the Overview's **Waiting to apply**.

### Fixed

- When git refuses a work tree, `writ plan --remote` and `writ repo add` show what git said. Before, a work tree that git does not trust, such as one another user owns, was reported only as not in a Git work tree.
- A merge request's **Merged.** comment keeps the outcome of a stack's apply after Writ plans the default branch again. Before, the new plan replaced the run, so an applied stack showed the new plan and a failed apply read "Ready to apply".

## 0.1.35 - 2026-12-09

### Fixed

- A plan of an older commit of a branch no longer makes a plan of a newer commit stale. Before, a plan of the default branch's previous head, requested after a merge, made the plan of the merge unappliable. Writ orders commits by when it first read them.
- Writ's automatic default-branch plan plans the branch's head at the Git host. When the last poll read an older head, Writ waits for the poll to read the new head, and asks for that poll right away.

## 0.1.34 - 2026-12-09

### Changed

- `writ login` opens the verification page in your browser in the device flow too, as it already did in the browser flow. It prefers the IdP's link that carries the code, so you only confirm.

## 0.1.33 - 2026-12-08

### Added

- Set a server-wide `state_key` to share a key across environments. An environment's `key` takes precedence. Set `previous_state_keys` during a rotation and run `writ serve rekey` to reseal retained HTTP state, saved plans, and secret sets while Writ runs. See [Rotate or merge state keys](docs/server/rotate-state-keys.md).

### Changed

- Failure notifications quote one line of the failure's masked diagnostic, so a chat channel that reaches people without grants on the stack sees that line. Webhook payloads carry it in the new `reason` field, with the suggested fix in the new `fix` field.

### Fixed

- Plan, apply, and drift failure notifications show a specific masked reason, a fix when Writ knows one, and a direct link when the control UI is enabled. State adoption failures include the adoption command with the affected state version or S3 serial.
- Drift checks read the live default-branch head, including stacks merged since the last repository poll. When that read fails, they use the indexed head if it contains the stack. Repeated failures alert again when the reason changes or a successful check breaks the series.
- CI prepares the pinned provider cache before running the offline test suite. Run `just providers` online before `just check` on a fresh development setup.
- The release version file and the published agent plugin's manifest match Writ v0.1.32. The cgroup mount test runs inside the offline CI suite.
- Unreadable stack sources stop blocking other default-branch plans after two failed polls at the same head and at least five minutes since the first failure. Writ keeps the new source digest when it can read the new head's stack sources.
- A plan rejected in an older version no longer blocks automatic planning for its stack.
- Retry hints for failed or refused plans suggest `--default-branch` for plans of that branch. Apply refusals for changed sources give a command in the CLI, MCP, and API. The control UI links to the new plan when it exists.

## 0.1.32 - 2026-12-07

### Added

- `writ state move FROM TO --env ENV --reason TEXT` moves retained HTTP state when a stack directory changes name or repository. It requires `adopt` and `admin` on both names and refuses moves involving live S3 state that Writ has read. The destination's code must use `backend "http" {}` to plan or apply. Writ supersedes live plans for both names and records the move in the audit log. Undo by reversing the names. Writ blocks plans and applies under the name you move state back from.
- A recorded override can cover denies from `overridable` policy sets. The plan page offers **Apply with override** to people whose grants cover the plan. Writ records the reason with the run and includes it in run notifications.

### Changed

- Slack and Mattermost group plan updates for a merge request into one message each 60-second window. The message lists each stack's changes and imports.
- Requests reuse current default branch plans for the same sources. Writ sends one ready notification for each stack, environment, commit, and source digest.
- Ready notifications suppress drift alerts for unapplied code on the same commit. Drift alerts still report changes outside OpenTofu.
- Only default branch plans send `plan-failed` notifications. Check the merge request pipeline for branch plan failures.
- Default branch failure messages mention the merger when configured. OpenTofu failures name the failed operation and include a diagnostic heading when safe for chat.
- Apply refusals use the same reason in the API, plan page, merge request comment, and chat for the checks they share. Apply and override grants must each cover every risk class in the plan.
- Open **Plan timeline** from a plan to see its audit rows in order. The audit log shows who requested and applied the plan, explains refusals, and displays each plan form with its API result in one row.

### Removed

- Delete `approval` blocks, `approve` from grants, and `approval_mentions` from notifiers. Remove the `approval-needed` and `rejected` notification subscriptions and any policy that reads `input.writ.approvals`.
- Delete the GitLab `writ-approve` component and stage, and CI jobs that run `writ approve` or `writ reject`. Review changes on the Git host. After merge, a person with an apply grant selects the saved default-branch plan in Writ.
- The API returns `ready` for live plans that used to read `pending` or `approved`. Use `ready` in status filters. The former approval and rejection routes return `410`. The plan page and `writ show` display past approvals and the rejection reason.
- Delete `apply_from` and `plan_default_branch` from the server config and every `repo` block. Writ automatically plans changes to the default branch. Apply requires a person and a default-branch plan whose stack sources still match the live head.
- Remove `merged`, `env`, and `stacks` from requests to `POST /v1/runs`. Send the default-branch plan ID as `plan`. `GET /v1/config` no longer returns `apply_from` or `repo_apply_from`.
- Remove the GitLab `writ-apply.yml` component, CI apply jobs, CI apply grants, and any jobs that plan pushes to the default branch. Regenerate the GitLab or GitHub CI config to preview merge requests. Grant `apply` to the people who apply in Writ.
- Remove `--merged`, `--yes`, `--repo`, `--commit`, and `--stack` from `writ apply`. Open the default-branch plan in Writ or sign in and run `writ apply --remote PLAN_ID`. An override covers policy denies from overridable sets.
- Use `writ plan --remote --default-branch` or **Plan again** in Writ in place of `writ plan --commit` from a personal session. CI jobs still use `writ plan --commit` to confirm the commit from their token.

### Upgrade notes

- On upgrade, unexpired default-branch plans that were waiting for Writ approvals become `ready`. This includes plans waiting for a second approver under `need = 2`. A signed-in person with the required apply grant can apply them if they pass the other apply checks. Writ sends no new `ready-to-apply` notification for the status change. Check outstanding plans before upgrading.
- If an earlier version reused a branch plan for a default-branch request, choose **Plan again** in Writ before applying. The saved plan still points to the branch where it was created.

### Fixed

- The default-branch planner skips repositories whose Git host configuration is unavailable. If the previous head is gone or its snapshot is invalid, Writ compares the new stack sources with stored planning data and plans the stacks that changed.
- Writ discards drift checks interrupted by shutdown or a crash and checks their stacks again after startup.
- Failed drift checks retry after 15 minutes or at their regular interval, whichever comes first. Writ sends one notification per series of failures. The control UI shows a short explanation and keeps the diagnostic on the check's detail page.

## 0.1.31 - 2026-12-04

### Added

- Slack and Mattermost notifiers can mention configured reviewers when a plan needs approval. Set `approval_mentions` on a notifier that subscribes to `approval-needed`.

### Changed

- Writ posts one plan comment per reviewed commit on a merge request or pull request. The post-merge comment links to the default branch's plan and gives the next step for approval, apply, and retry.

## 0.1.30 - 2026-12-04

### Changed

- `writ import bulk` names AWS attachments by what they join, such as `app-apply_administratoraccess` for a role policy attachment or `web_i-0123456789abcdef0` for a target group attachment, in place of keys numbered from 1. A name inside an ARN is used, never the ARN or its account id. Role, user, and group policy attachments, target group attachments, volume attachments, and autoscaling attachments get these names.

## 0.1.29 - 2026-12-04

### Added

- `writ import accept` accepts imports into resources inside module calls. An import in the imports file names its module instance in `module`, such as `module.zone["a"]`, and matches the plan's change by its full address, module keys included ([Imports into module calls](docs/use/import.md#imports-into-module-calls)).

## 0.1.28 - 2026-12-04

### Fixed

- In the plans list grouped by stack, a long stack name drew over the default branch column. It now wraps after a slash.
- On a phone, pages with environment tabs scrolled sideways.

## 0.1.27 - 2026-12-04

### Fixed

- `plan_default_branch` planned each changed stack in every served environment, including ones the stack does not live in, and retried each refusal every minute with a notification each time. It now plans a stack only in environments where Writ holds its state or where a plan of it by a person or CI succeeded. A refused plan waits for the next default branch head, a failed one is retried at most 3 times 5 minutes apart, and only the first failure notifies.

## 0.1.26 - 2026-12-04

### Fixed

- A value the provider moves on its own, such as the next `start_time` of a recurring `aws_autoscaling_schedule`, no longer marks a stack drifted or makes a plan with no changes need an apply. An object changed outside OpenTofu counts only when it was created or deleted, the plan also changes it, or the configuration relies on a changed attribute, as OpenTofu's `relevant_attributes` lists them. The plan page lists the same.

## 0.1.25 - 2026-12-04

### Changed

- Plan-failed and apply-failed notifications say in words why it failed and whose it is to fix, such as "Writ hit a bug; the code is not at fault", in place of "Failed with a `internal` error".

## 0.1.24 - 2026-12-03

### Fixed

- Plans of any stack whose code has a nested block, such as a security group's `ingress` block, failed with "the document does not have the shape of tofu show -json output". 0.1.23 broke them.

## 0.1.23 - 2026-12-03

### Added

- `--debug` adds control-plane HTTP timings, statuses, and retries to verbose output.
- Filter `writ plans` by commit, merge request number, or repository.
- `writ status` lists stacks with state or live plans and highlights default-branch plans that need approval or apply, and stacks with drift.

### Changed

- `--verbose` explains how Writ selected the control plane, repository, stack, environment, and plan on stderr.
- `writ whoami` starts with your identity and labels the columns in the grants table.
- `writ apply` shows the stack's latest applicable default-branch plan, asks for confirmation, and follows the run. `--yes` skips the prompt.
- `writ plan` infers the repository, stack, and the only environment with readable state. `--default-branch` works from the same stack directory.
- CLI plan output starts with the plan ID, stack, environment, and status. Request progress goes to stderr.
- Usage errors, missing plans, and failed plans or applies suggest a next command on stderr.
- Command help lists the purpose, common flags, and examples for each command. Running `writ` shows five everyday commands.
- Remote commands use the selected control plane by default. Existing scripts can still pass `--remote`.

## 0.1.22 - 2026-12-03

### Added

- `plan_default_branch = true` saves a plan when the default branch changes a stack's sources. Writ refreshes the plan after expiry or an apply and records the merger when the forge identifies them.
- The `ready-to-apply` notification links the default branch plan and its merge request. Slack and Mattermost notifiers can mention the merger using a `mentions` map.
- Deleting or replacing a stateful resource adds `data-loss` to the plan and merge request comment. Approval rules and apply grants use the risk. Set `data_loss_types` to replace the built-in AWS and Nomad list.
- A matching delete and create can suggest a `moved` block on the plan page, in merge request comments, and in `writ show --remote`.

### Changed

- The control UI disables actions your grants don't allow and shows which teams have the grants. Plan pages show known apply refusals before you press Apply.
- Failed run pages lead with completed, failed, and unstarted resources and explain the failure from masked diagnostics. **Retry** plans the default branch from the current state.
- Plan pages and merge request comments lead with deletes and replacements, the attributes that force replacement, and how many of the stack's resources the plan destroys.
- Plan pages identify default-branch plans started by Writ and show the merge request number when available.
## 0.1.21 - 2026-12-03

### Added

- **Plan again** in the control UI, on a stack's page, on a plan that failed, expired, was superseded, or went stale, and on a failed run. It plans the stack at the newest commit of its repository's default branch, as the signed-in person, and opens the new plan, so a failed apply or an expired plan no longer needs a retried CI job. It needs the person's `plan` grant, and the page shows Writ's refusal without it.
- A run's page shows a live **Log** while the run applies: a line when OpenTofu starts, completes, or fails each resource, added as it happens with no reload, and kept on the page after the run. `writ apply --remote` writes the same lines to stderr as it follows the run; stdout and `--json` are unchanged. `GET /v1/runs/{id}/log?after=N&wait=25s` (`writ.run-log/v0`) serves them, and holds a read until a new line arrives. The lines are the run's masked events, swept by a mask that learned the plan's secrets before the apply began; a plan the mask can't read gets no log.
- `writ plan --remote --stack NAME --default-branch [--repo NAME]` plans the newest commit of a repository's default branch, which `writ serve` reads from the Git host itself. The plan records that branch, so a person can apply it under `apply_from = "default-branch"`, where a `--commit` plan is refused as "of a commit with no branch". A plan page now offers **Plan again** for such a refused plan too.
- `POST /v1/plans` takes `"source": {"default_branch": true}` from a person: writ serve reads the default branch's newest commit from the Git host and plans it, and finds the repository by the stack when `repo` is left out.

### Changed

- The control UI's Plans page groups plans by `stack@env` and then by source: the default branch, each merge request or pull request, each other branch, and commits planned with no ref. A stack's row says where its default branch's newest plan stands, and opens to each source's newest plan with its older plans folded under it. A plan that a newer plan replaced shows `stale` in every list and says what replaced it, such as "Replaced by `9c41f0aa`, a newer plan of `main` made by karan from the CLI"; the plan page says the same. A **Needs apply** view lists the stacks whose default branch's plan waits for its apply, and the page searches and filters the newest 200 plans by status, source, repository, author, and time. The former list is the **All plans** view, `/ui/plans?view=all`; a link with a `cursor` or `started_by` still opens it.
- `GET /v1/plans` and the plans of `GET /v1/overview` carry `newer_plan` on a pending or approved plan, as `GET /v1/plans/{id}` does, so a list tells a stale plan from one that can still apply.

## 0.1.20 - 2026-12-03

### Added

- The Writ flake exports a CLI app, a package overlay, and a NixOS service with structured settings, pinned OpenTofu, local PostgreSQL, and provider isolation. An offline VM test starts the service and authenticates with the CLI.
- `apply_from = "default-branch"`, at the top of the server config or on a `repo` block, makes `writ serve` apply only a plan of the repository's default branch whose sources of the stack are still those of the branch head. Applies by ID, `--merged`, `--yes`, and **Apply this plan** in the control UI follow it; any other plan, a plan of files a client sent included, is refused with `409` `state`, and the plan page shows the button disabled with the reason. `--merged` matches only plans of the default branch under it, and only a newer plan of the default branch makes a default branch plan stale: a merge request plan made after the merge no longer does. The default, `"any"`, keeps today's behavior ([Apply only the default branch's plan](docs/use/plan-and-apply.md#apply-only-the-default-branchs-plan)).
- `GET /v1/plans/{id}` carries `apply_blocked`, and `GET /v1/config` carries `apply_from` and `repo_apply_from`. `writ serve --check` prints the setting.
- `write_token_file` on a `forge` or `repo` block posts plans back to the Git host. Writ keeps one comment on each merge request or pull request, found by the hidden marker `<!-- writ:plans -->` and edited in place, that shows each stack's newest plan: its status and the next step, counts, first five addresses, policy result, OpenTofu warnings, and a link. When the default branch's commit is a merge request's merge, the comment says the plan is ready to apply and whether its changes are the same as the plan reviewed in the merge request, and then who applied it or that the apply failed. Each apply sets a `writ/apply: STACK@ENV` commit status on its commit (a commit status on GitHub, not a check run). A failed write never fails a plan or an apply; it is retried, logged, and shown on Settings and in `GET /v1/config` as the forge's `write_back` ([Merge request comments](docs/ci/merge-request-comments.md)). Before, `write_token_file` warned and did nothing.
- A Claude Code plugin marketplace in this repository: `/plugin install writ --marketplace mr-karan/writ` installs the `writ` skill and the `writ mcp` server for the project's directory. `skills/writ/` holds the same skill for other agents. Both are copies of what `writ agent init` writes, and a test keeps them equal; the plugin's version is the Writ release.

### Changed

- A drift check is due again when the stack's repository's default branch moves past the commit its newest check planned, not only after `drift.every`. A merged change, or code switched to `backend "http" {}` after `writ state migrate`, shows in the drift view at once instead of up to `drift.every` later.
- A drift check's changes that the default branch's code would make read "merged code not applied yet: apply the default branch's plan, which makes N changes" in the overview's drift alert and in the Slack and Mattermost `drift` message, in place of "N changes the code would make".
- `writ apply --remote` and `writ plan --remote` poll a run or a plan with a hold of 25 seconds, not 60, so a load balancer's 60-second limit no longer ends the poll. A poll that gets no answer, or a `502`, `503`, or `504` page, is sent again after 2 to 16 seconds, with a line on stderr, up to 10 in a row. Before, a `504` from a proxy ended the command with exit code 1 while the run went on. Every minute of a long run, the CLI writes on stderr that it is still running.
- A `rejected` notification carries the person's reason as `reason`, on one line and cut to 300 characters, and the Slack and Mattermost message shows it: "`karan` rejected this plan: `deletes the cache cluster`". Before, the message pointed to the plan page for it.

## 0.1.19 - 2026-12-03

### Added

- `writ state migrate STACK --env ENV --reason TEXT` (`POST /v1/state/migrate`) copies a stack's newest S3 state into Writ's `http` backend as state version 1, with its secret set, the state index, and a `state-migrate` audit row, in one transaction. It needs `adopt` and a signed-in person. Writ never writes or deletes the S3 object, and stops reading it. After a migration, a plan or an apply whose code still says `backend "s3"` is refused, and the error says to switch to `backend "http" {}` ([Move a stack's state from S3 to Writ](docs/use/migrate-state.md)).
- `writ state pull STACK --env ENV --reason TEXT [--out FILE]` (`POST /v1/state/pull`) returns the newest `http` backend state unsealed, for when Writ can't run the stack. It needs `admin` and a signed-in person, and commits a `state-pull` audit row before it sends the state. The output holds every secret of the state; `--out` writes a new file with mode `0600`.
- `writ.notification/v0` carries `resources` (counts by action, the first five changes, and `more`) and `source` (`repo`, `commit`, `forge`, `merge_request`, `merge_request_url`) on `approval-needed`, `rejected`, and `applied`. No field was removed.

### Changed

- A plan whose code says `backend "http" {}` is refused when Writ read a serial of the stack's state on S3 and keeps no state version for it on the `http` backend, since the plan would create every resource again. The error says to run `writ state migrate` first.
- Slack and Mattermost messages for a plan waiting for approval, a rejected plan, and a successful apply open with a headline of what the plan does, such as "Adds 3, changes 1, replaces 1, destroys 2." An import is named as one ("Imports 22 existing objects; adds, changes and destroys nothing."), and a plan that only imports shows `import` in the Risks field instead of `create`. Approval rules still match an import as `create`.
- The same messages list up to five resource addresses from the masked plan with their action, then "and N more", and show the repository, short commit, and merge request or pull request the plan came from.
- An apply that adds, changes, destroys, imports, and forgets nothing sends no `applied` notification.
- A notifier gets "Drift cleared" for a stack@env only if it was sent "Drift found" for it since the last "Drift cleared". After a restart, Writ assumes each notifier that matches a drifted stack@env was sent it.

## 0.1.18 - 2026-12-03

### Added

- A plan's page has an **Apply this plan** button once the plan has its approvals. It sends the same request as `writ apply --remote` and opens the run's page; writ serve still decides who may apply.
- `GET /v1/plans/{id}` carries `newer_plan` on a pending or approved plan when a newer plan of its stack@env exists. The plan's page then shows the plan as **stale**, links to the newer plan, and offers no approval or apply, since writ serve refuses to apply it.

## 0.1.17 - 2026-12-02

### Changed

- A plan's page settles once the plan has its approvals: it says "Approved. It needed 1 approval", and the approve button is disabled for everyone, as it is for a reader whose approval already counts. The approve and reject buttons disable themselves when clicked, and an open plan page reloads when the plan's status or approvals change.
- "Started by" on a plan's page names the person ("karan, signed in", or "a CI job, as karan") instead of "a person".

### Added

- The Access page lists the approval rules, and a plan's "rule 4" links to its row. `GET /v1/config` carries them as `approvals` (`rule`, `stacks`, `envs`, `risks`, `need`).

## 0.1.16 - 2026-12-02

### Changed

- The plan page puts **Approve** (green) and **Reject** (red) side by side. Reject opens a panel for the reason. The plan's author now sees the approve button disabled, with the reason under it, instead of only a line of text.
- `curl -fsSL https://writ.mrkaran.dev/install.sh | sh` installs the latest release. The site serves `release/install.sh` with the release key stamped in and no version, so the script asks GitHub for the newest release tag and then checks that release's minisign signature, SHA-256, and `writ version` as before. Pass `--version` to pin a release. A release's own `install.sh` still installs that release.

## 0.1.15 - 2026-12-01

### Changed

- The control UI's Policies page (`/ui/policies`) now opens on a scannable rule table instead of full `.rego` files. A summary strip shows policy sets, rules, and readable denies and warnings in the last 7 days. Each set lists its rules (active rules first) with OPA `# METADATA` `title`, `description`, and optional `custom.severity` (falling back to rule name and `file:line`), effective action (`Block` or `Warn`), 7-day hit count, and last hit link. Expanding a rule shows up to 5 recent readable hits and the rule's syntax-highlighted Rego with original line numbers. Full `.rego` files moved to the **Source** tab (`/ui/policies?view=source`).
- `GET /v1/policy` (`writ.policy/v0`) includes parsed `rules` (name, kind, OPA `# METADATA` title/description/severity, file, line, and Rego snippets) on each set. `examples/policy/` now carries `# METADATA` titles and descriptions on every rule.

### Added

- Policies may call `json.unmarshal` and `json.is_valid`, to read JSON documents held in attribute strings such as an IAM policy's `policy` or `assume_role_policy`, and `net.cidr_contains`, `net.cidr_intersects`, and `net.cidr_is_valid`, for CIDR arithmetic on network rules. `net.cidr_expand` stays excluded.
- Per-rule policy hit tracking: migration 0026 adds `plan_policy_rule`, one row per `(plan_ref, set_name, rule_name)` that denied or warned at the plan point, backfilled from stored plan decisions and pruned with `retention.plans` while keeping `plan_policy` intact. `GET /v1/policy/hits` (`writ.policy-hits/v0`) returns readable 7-day deny/warning totals, per-rule 7-day hit counts, and up to 5 recent readable hits per rule.
- The [Policy cookbook](docs/policies/cookbook.md) is grouped by what a rule protects: network, data, identity, cost and hygiene, change safety, and Writ-aware rules that read `input.writ`. `examples/policy` gains `network.rego`, `data.rego`, `identity.rego`, `cost.rego`, `change.rego`, and `scope.rego`, 19 rules with OPA METADATA blocks and 38 unit tests, and `examples/plans/aws-cookbook.json`, a plan document to try them on with `conftest test`. Each Rego block on the cookbook page is checked against the files by a test. The change safety section explains when to use an approval rule, a policy, or both.

## 0.1.14 - 2026-12-01

Also covers 0.1.13, which shipped the Slack and Mattermost message format below without a heading of its own.

### Changed

- **Behavior change:** on a team's `writ serve`, a plan with changes that no `approval` rule matches needs 1 approval from someone other than its author. It used to need none, so a stack no rule covered could be applied unreviewed. The matching rules still decide, the highest `need` winning, and `need` may now be `0`, so a sandbox can opt out on purpose. Plans that change nothing still need no approval, and `writ serve --dev` is unchanged. A live plan that needed none before the upgrade returns to `pending` until approved. `writ serve --check` lists each environment where a plan can match no rule. To keep the old behavior, add `approval { stacks = ["**"], envs = ["*"], risks = ["create", "update", "replace", "delete", "data-loss"], need = 0 }` (one key per line).
- `retention.plans` defaults to `"90d"`: `writ serve` deletes `no-changes`, `refused`, `failed`, `expired`, `superseded`, and `rejected` plans older than 90 days, keeping any plan a run or approval refers to. Audit rows are still kept forever. `retention.plans` and `retention.audit` accept `"forever"`; set `retention { plans = "forever" }` to keep every plan, as before.
- `egress_mode` defaults to `"report"` when the config has a `tofu` block, and stays `"off"` without one. Each run gets its own network namespace and reaches the network through Writ's egress proxy, which lets every unlisted destination through and records it in the plan's and run's `network`, the UI's Network card, and the `run egress` log, while refusing loopback, link-local, and metadata addresses. Provider installs reach only `provider_registries`. The unit must allow network namespaces, and an `http://` loopback `s3_endpoints` entry is refused. Set `egress_mode = "off"` to keep the old behavior.
- Drift checks run every `24h` when the config has a `tofu` block and `limits.plans` is `2` or higher, with no `drift` block. Set `drift { every = "off" }` to turn them off, as before. Below `limits.plans = 2`, drift checks stay off rather than failing the config.
- `listen` defaults to `"127.0.0.1:7340"`, the address `writ serve --dev` listens on, in place of being required.
- `writ serve --check` prints the `listen` address and whether drift checks run.
- `aws.session` defaults to `15m`, the shortest session STS issues, in place of `1h`. A run longer than its session still gets new credentials before the old ones expire: the credential endpoint assumes the role again when its credentials have less than 15 minutes left, or two thirds of the session when that is shorter (10 minutes for `15m`). Before, a session of `15m` was assumed again at every fetch. Each role's maximum session duration must be at least `aws.session`; set `session = "1h"` to keep the old length. See [AWS roles, credentials, and S3 state](docs/server/aws-credentials.md).

- A `slack` notifier's message is one Slack-style attachment, which Mattermost renders as well as Slack, in place of a line of `text` and Slack `blocks`, which Mattermost ignored. It has a color by event, a title such as "Apply failed" linked to the event's page in the control UI, a sentence or two of context, short fields (stack, environment, who started it, plan and run IDs, changes, risks), and a footer with the server's host and the event's time. An `outside-write` message gives the `writ state adopt` command to run. The `fallback` is the text of push and desktop notifications. See [What a Slack or Mattermost message shows](docs/ci/notifications.md#what-a-slack-or-mattermost-message-shows).

### Added

- The control UI has a read-only Policies page, `/ui/policies`, linked from the sidebar. It lists each policy set with its level, its `.rego` files with syntax coloring (a file longer than 35 lines folds after 30), and the newest 20 plans it denied or warned on that you may read, each linked to its plan page. It says sets load from the config's `policy` block at startup. With no set configured, it links to Write a policy. It opens for anyone with `read` or `admin` on any `stack@env`, as `GET /v1/policy` does. See [Control UI](docs/use/control-ui.md#policies).
- `GET /v1/plans?policy_set=NAME` lists the plans that set denied or warned on at the plan point, newest first, held to the token's grants as the list without it is. Each plan has `policy_outcome`, `deny` or `warn`. It takes `env`, `stack`, `limit`, and `cursor`, and refuses `status` and `started_by`. Migration 0025 adds the `plan_policy` table, one row for each set that denied or warned on a plan, indexed by set and time, and fills it from the decisions of plans stored before it, as a pair of files, one an engine. `retention.plans` deletes a plan's rows with the plan.
- Per-stack AWS roles. A `stack_roles { stacks = [...], plan_role = "...", apply_role = "..." }` block inside an `env` gives the stacks its patterns match their own roles in place of the env's. The first block in config order that matches a stack wins. Plans, applies, drift checks, index refreshes of state on S3, `writ state adopt`, and S3 state access all use the stack's role. A block must set each role its env sets, so a matched stack never falls back to the env's role, and `writ serve --check` refuses a pattern that an earlier one covers. An apply uses the role the running config chooses, as it does for an env's `apply_role`. See [Per-stack roles](docs/server/aws-credentials.md#per-stack-roles).
- Session tags for ABAC. With `aws { session_tags = true }`, each `AssumeRole` passes `writ:stack`, `writ:env`, `writ:run-kind` (`plan`, `apply`, `drift`, `index`, or `adopt`), and, on applies, `writ:plan`, none transitive. It's off by default because STS refuses tagged sessions unless each role's trust policy allows `sts:TagSession`. A run whose tag STS would refuse is refused with the tag named, never sent with the tag dropped or changed. See [Session tags for ABAC](docs/server/aws-credentials.md#session-tags-for-abac).
- `writ.notification/v0` gains `error_class`, the class of a failed plan's or apply's first error, and `risks`, a pending plan's risk words, both omitted when empty.

## 0.1.12 - 2026-12-01

Everything since 0.1.0. Releases 0.1.1 to 0.1.11 shipped from this list without headings of their own.

### Added

- A reviewer can reject a plan. `writ reject --remote ID --reason TEXT`, `POST /v1/plans/{id}/reject` with `{"reason": "..."}`, and a Reject button on the control UI's plan page end a `pending` or `approved` plan as `rejected`, a new terminal status, with a required reason of 10 to 500 characters. The plan's author and anyone with `approve` on its `stack@env` may reject it; a CI job's token rejects only a plan of its own pipeline, once. The route answers `writ.remote-plan/v0`, and the plan gains `rejection` with `person`, `display`, and `reason`. After it, `writ approve`, `writ approve --withdraw`, `writ apply`, and another rejection refuse the plan with HTTP 409, class `state`, `plan ID was rejected by WHO: REASON: plan again`; a plan that started applying can't be rejected. The plan page shows "Rejected by WHO: REASON", the plans list's Status picker and `GET /v1/plans?status=rejected` find it, and it counts as needing no action on Approvals, Stacks, and the Overview. A notifier may subscribe to the new `rejected` event, whose summary leaves out the reason. The audit log reads "alice rejected plan 931d8c00 for prod (app): REASON". `retention.plans` deletes old rejected plans. Migration 0024 lets the plans table hold the status, as a pair of files, one an engine, and adds `rejected_person`, `rejected_display`, and `rejected_why`.
- The control UI's Approvals, Plans, and Runs pages have an All tab, `?env=*`, that lists every environment you may read, with an Env column. Approvals and Plans count the All tab as the sum of the environments' counts. With no `?env=`, each page still opens on its busiest environment. `GET /v1/plans` and `GET /v1/applies` take no `env` for every environment the token may read, and read it in one SQL query that matches the token's grants, their stack patterns included, so a plan or run the token may not read never fills a page. A grant's stack pattern with a character class or an escape, such as `web[12]`, is matched as every stack of its environment in SQL and checked again in Go, reading at most 5,000 rows a request; a page that reaches that bound comes back short with a cursor, and a list of runs sets `more`. Migration 0023 adds indexes for both lists' newest-first order.
- GitHub as a forge, at parity with GitLab. A `forge` block of `kind = "github"` reads github.com by default, or a GitHub Enterprise Server's `url`, through the REST API (`api.github.com`, or `HOST/api/v3`) with a fine-grained token with Contents: read and Metadata: read. Repositories are found by `OWNER/REPO` or numeric ID, then read by ID, so a renamed repository stays the one added; they are pinned or added with `writ repo add NAME FORGE/OWNER/REPO`, `POST /v1/repos`, or `/ui/repos/new`, and polled like GitLab's, with the same size, count, and time limits, token redaction, and refusal of an answer that echoes the token. A GitHub rate-limit answer (403 or 429 with `Retry-After`, `X-RateLimit-Remaining: 0` with `X-RateLimit-Reset`, or a 403 whose body names a secondary rate limit) holds every call to that forge back until it ends, at most an hour; a GitLab 429 still fails only that call. Migration 0022 lets a repository be of kind `github`. See [Add a repository](docs/server/repositories.md).
- GitHub webhooks. `POST /v1/hooks/{forge}/{repo}` verifies `X-Hub-Signature-256` (HMAC-SHA256 of the raw body under `webhook_secret_file`) in constant time; `X-GitHub-Event: push` with a push's signed body queues a read of the head, `ping` answers 200, and a delivery whose signed body was acted on already is dropped, with the same refusals and audit rows as GitLab's.
- GitHub Actions plans by commit. A GitHub Actions token binds to the repository whose ID is its `repository_id` at the GitHub forge of its issuer (github.com for `token.actions.githubusercontent.com`, `https://HOST` for `https://HOST/_services/token`), and plans its own `sha` on its own `ref`; a pull request's plan needs the pull request's head repository, read through the forge, to be the token's, and a `pull_request_target` job may not plan. `writ plan --remote --slot-wait DURATION` asks again, with backoff and jitter or the answer's `Retry-After`, while writ serve's plan slots are busy, and a read refused with 401 fetches a new Actions token. A forge's rate limit while a plan's commit is checked answers 503 with `Retry-After`. With `WRIT_ID_TOKEN` unset, `writ` asks `ACTIONS_ID_TOKEN_REQUEST_URL` for an ID token whose audience is the server URL. `writ ci github --repo NAME` prints a workflow that plans each stack on `pull_request` and `push`, with `id-token: write` and `contents: read`, skipping forks' pull requests and Dependabot, with one required check named `writ` that passes when the plan job was skipped, `max-parallel` from the lesser of the server's `limits.plans` and `limits.plans_per_principal` (1 when unreadable), and `--runs-on` for GitHub Enterprise Server, and the team, grant, and approval rule; people approve and apply. The workflow installs `v0.1.9` or later with `go install` through the Go module proxy and checksum database, after `actions/setup-go` pinned by commit, and runs every step in `bash` with `set -euo pipefail`. A plan refused before `writ serve` takes it carries `X-Writ-Retry`, and only such a refusal is asked again. See [Set up GitHub Actions](docs/ci/github-actions.md).
- Run limits. Each OpenTofu step of a team's `writ serve` runs in a cgroup of its own, with `limits.run_memory` (default `4GiB`, with no swap), `run_pids` (processes and threads, default 1024), and `run_cpus` (default 2), and `cgroup.kill` ends whatever the step left when it ends. Every step's cgroup sits in `runs`, beside `writ serve`'s own, whose `pids.max` and `memory.max` are the unit's less 128 processes and threads and 512MiB that `writ serve` keeps, so steps together can't starve it; `writ serve --check` warns when `run_pids` or `run_memory` times `limits.plans` plus `limits.applies` is more than `runs` allows, and when the unit sets no `MemoryMax`, as the NixOS module sets none, so that only the host's memory bounds the steps together. `limits.run_scratch` (default `8GiB`) bounds the run's directory on disk, which `writ serve` measures every half second, or less often when a walk is slow, and after each step. It counts each file and directory as at least 4KiB, a file with several links once, and the removed files that a thread of the step's cgroup holds open or mapped, on any filesystem, read from `/proc` as the run's user, and it stops once it has counted past the limit. It reads each process's mappings once, keeps a hash of each removed file's path rather than the path, and checks the time at each line of mappings. A run that swaps a directory for a FIFO can't block the measure, and a measure past 10 seconds, past 16MiB of the step's mappings, past 65,536 removed files, or below 256 levels of directories, stops the step. The measure bounds a runaway or careless run, not one that tries to hide what it uses on disk: a removed file held only in a descriptor in flight on a socket, a removed file held only in a mapping, which counts as far as its furthest mapping reaches rather than its blocks on disk, a link from outside the run's directory, or files moved with `inotify` timing, escape it. The hard bound is a filesystem quota on the scratch filesystem, such as ext4 or XFS project quotas, or per-user quotas for `provider_uids`. A step that reaches a limit fails, and its first diagnostic names the limit, its own or one that every step shares, with the step's exit code when it is the shared processes limit, which may have refused another step. Before Linux 6.15, and from it with `pids_localevents`, where the kernel counts a refusal by the shared limit as the step's own, a step names its own `run_pids` only when it reached it. The cgroup limits need cgroup v2, Linux 5.14 or later, and `writ serve` alone in a cgroup delegated to its user, as systemd's `Delegate=yes` gives it. As root with no cgroup filesystem mounted, as a task of Nomad's exec driver runs, `writ serve` mounts one at `/sys/fs/cgroup` first. Where it can't make cgroups, it logs why and runs each step without them. `writ serve --check` prints the limits each step would get, or warns why it would get none, after it checks that the unit's cgroup is delegated, offers the controllers, and holds no other process, and, in a cgroup it removes after, checks `cgroup.kill` and starts a probe as a step's first process starts. It leaves the unit's own `cgroup.subtree_control` alone, which systemd needs empty to start `writ serve`, so `writ serve` enables the controllers at start. Where the kernel keeps no swap account for cgroups, `--check` and the start log say a step may swap past `run_memory`. A step's first process starts with `clone` and moves into its cgroup before it runs anything, since `clone3`, which starts a process in a cgroup, fails under the NixOS module's `RestrictNamespaces`. The NixOS module sets `Delegate=yes` and no longer sets `ProtectControlGroups`, which made `/sys/fs/cgroup` read-only. `writ serve --dev` sets no run limits. See [Limit what each run uses](docs/server/run-isolation.md#configure-per-step-resource-limits).
- A seccomp filter on every `tofu` process. It refuses the mount family, `pivot_root`, `unshare`, `setns`, `clone` with a namespace flag, `ptrace`, `process_vm_readv`, `process_vm_writev`, `pidfd_getfd`, the keyring calls, `bpf`, `perf_event_open`, `userfaultfd`, `io_uring_setup`, and loading kernel code with `EPERM`, and `clone3` with `ENOSYS`. Before it, a process of a run could make a user namespace and hold every capability inside it. It needs Linux 4.14 or later on amd64 or arm64; elsewhere `writ serve --check` and the start log say it's off. See [System calls a run can't make](docs/server/run-isolation.md#system-calls-a-run-cant-make).
- `GET /v1/audit?changes=true` and `writ audit --remote --changes` leave out the reads: the rows of op `read` and `state-read`, and the requests by `GET` or `HEAD` that name no op and were allowed or needed no decision, such as `GET /v1/whoami`, a control UI page, and its static files. Sign-ins and sign-outs that succeeded are left out too. A refused request of no op, a failed sign-in, the server's start, and every change stay. Without it every row shows, as before. The audit page shows only the changes by default, with a Show reads link, `?reads=1`, that works with scripts off. See [Read the audit log](docs/use/audit-log.md#2-narrow-the-log-with-filters).
- Verified GitLab webhooks, so a push or merge reaches `writ serve` in seconds. A pinned `repo` block takes `webhook_secret_file`, and `POST /v1/hooks/{forge}/{repo}` takes the project webhook's push events. `writ serve` checks `X-Gitlab-Token` against the secret in constant time, or, when the file has a signing token starting with `whsec_` (GitLab 19.1 and later), the `webhook-signature` over the body and a 5-minute timestamp window. A delivery that passes only makes the poll read the default branch's head now, through the forge's read token. Its body is never parsed, so nothing in it is trusted, and it never plans or applies. A failed check gets 401 with the same words whatever the reason, and the audit row's `check` says which. Deliveries are bounded to 1 MiB, 10 a second from one address, and 5 a second for one repository. A resend with a `webhook-id` or `Idempotency-Key` acted on already gets 200 and is dropped. Each delivery writes an audit row of op `hook`, with no secret and no body. A repository with a webhook is polled every `poll_every_with_hook`, 5 minutes by default, as a backstop. `GET /v1/repos` and the Repositories page show `hook` and `hook_at`, the last delivery's time. Repositories added with `writ repo add` can't have a webhook. Migration 0018 adds `hook_at` to repos.
- `GET /v1/audit` and `writ audit --remote` read the audit log: newest first, by plan (with its approvals, run, and state writes), run, `stack@env`, person, operation, and time, in pages. A token sees the rows of the stacks it may read, and the rows of no stack only with `admin` on every stack in every environment. A filter of a stack the token can't read returns an empty page, the cursor is encrypted, and an approval across environments leaves one row for each. A refused row's reason, which can quote what its request sent, is withheld, a state write's reason is shown without the state's hash, and no row shows a client address or a nonstandard method.

- `egress_mode` and an env's `egress` list in the config. Under `report` or `enforce`, each OpenTofu run of `writ serve` gets a network namespace of its own with only loopback, and reaches the network only through Writ's egress proxy, which checks each host and port against the env's list before it connects. The proxy never connects to loopback, link-local, or metadata addresses, or to a NAT64 address of one, keeps a wildcard out of private addresses, and connects only to the address it resolved. The credential endpoint, with the run's token, and the state backend, on a rate limit of the run's own, reach the run on its own loopback. `enforce` refuses what the list lacks, and `report` lets it through. The provider install runs in a namespace of its own too, behind a proxy that allows only public addresses, and installs only from the registries that the new `provider_registries` lists, `registry.opentofu.org` and `registry.terraform.io` by default. Every run records each destination it asked for, the install's marked `install`, with its verdict and count, as `network` on its plan or run in the API and the control UI, and in a `run egress` log line. A refusal names the host, port, and the env's list in the failed plan's diagnostics. The default, `off`, leaves runs on the host's network as before. Migration 0017 adds the `network` column to plans and runs. See [Run isolation and egress](docs/server/run-isolation.md#configure-egress-filtering).
- Each plan says what started it: `started_by` is `person` for a person's session or the dev user, and `ci` for a CI job's token, in `GET /v1/plans`, `GET /v1/plans/{id}`, and `POST /v1/plans`. `GET /v1/plans?started_by=person` or `ci` lists only those; `drift` is refused, since drift checks aren't plans. `GET /v1/drift` gives each check `started_by` `drift`, and `every`, how often Writ checks each stack. It needs no migration: Writ reads it from the author stored with each plan.
- `writ plans --remote` lists the plans of an environment, newest first, with a `STARTED BY` column, and takes `--stack`, `--status`, `--started-by`, `--limit`, `--cursor`, and `--json`.
- `notify "NAME"` blocks in the server config send notifications to a Slack incoming webhook or to your own webhook, with an optional HMAC-SHA256 signature: a stack that drifts or is clean again, a failed plan or apply, an apply, a state written outside Writ, and a plan that needs approval, narrowed by `envs` and `stacks` patterns. Each message has the event, the `stack@env`, a summary in Writ's own words, who or what started it, and a link to its page; it never holds a secret, a plan body, or a diagnostic's text. Delivery runs on a bounded queue apart from plans and applies, retries a timeout or a `5xx` for about four minutes, sends only to the configured URL with no redirect, and caps time and size. `writ serve --check` lists each notifier with its delivery counts, `--notify-test` sends each a test message, and the Settings page has a Notifications card. Migration 0020 adds the `notification_status` table. See [Get notified](docs/ci/notifications.md).
- The control UI has an audit page, `/ui/audit`, linked from the sidebar. It reads `GET /v1/audit` with the session, so it shows the same rows under the same rules: a person sees the rows of the stacks they may read, and no row shows a state hash or a client address. Each row is one sentence in the past tense, led by who acted, such as "alice requested plan b0d1a40a", "plan b0d1a40a finished: pending", or "GitLab push queued a read of the default branch", with its plan and run linked. Its method, path, status, reason, and an adoption's serial and lineage fold under the row: click its sentence to open them. An allowed row has no pill. A refused row shows its decision as a pill, and `reason withheld` when the API withholds its reason. A row the page has no words for shows its method, path, and status. Pickers and a form filter it by environment, stack, person, operation, plan, run, and time as GET parameters that work with scripts off, and Older entries pages with the API's cursor. Each plan's and run's page has an Audit trail button.
- A drift check has a page of its own, `/ui/drift/{ref}`: its head, its changes outside OpenTofu and in the code, or its error. A stack's Drift tab lists the checks Writ keeps, each linked, the Overview's drift alerts link the check, and `/ui/plans/{id}` of a drift check's plan redirects there. `GET /v1/drift/{id}` returns the check as `writ.drift-check/v0`, by its `ref` or plan id, to a token with `read` on its stack. `writ.drift/v0` gives each check its `ref`, and with `env` and `stack` lists the kept checks under `checks`.
- `writ mcp` has a `list_plans` tool: the plans of an environment as `writ.remote-plans/v0`, newest first, with the `stack`, `status`, `started_by`, `limit`, and `cursor` filters of `GET /v1/plans`.
- The control UI has a Stacks page, `/ui/stacks`, in place of the sidebar's tree of stacks. One table lists every `stack@env` you may read that has state or a live plan: its status as a dot and a word, its live plans by status, such as `2 pending · 1 approved`, its drift (`clean`, `drifted`, `not checked`, `check failed`, or `no state yet`), and when it was last checked. Stacks that apply or plan come first, then a failed drift check, then plans that wait, then drift, then the rest by name. Tabs pick one environment or all of them, and `?find=` filters by name with scripts off. It reads the overview, so it lists the first 200 stacks with state and says how many more each environment has. The sidebar keeps only the sections, and Stacks counts the stacks that need action.
- The control UI marks what started each plan, with a person or a CI icon in the plans list, the approvals, and a stack's Plans tab, and in words on the plan's page. The plans list has a Started by picker that works with scripts off. A stack's Drift tab heads its check `Drift check, every 6h`, with the configured interval.

### Changed

- The control UI's environment tabs leave out an environment with no stack, no live plan, and no failed run in the last 24 hours. The All tab still counts it, a link with `?env=` still opens it with its own tab, and the audit log's environment filter still lists it. When every environment is idle, every tab is shown.
- A webhook delivery's audit row is visible to readers of a pinned repository's stacks when its Git host and project id match the current repository. Only server-wide admins can read rows for a different project or rows without a project identity. Migration 0021 adds the identity for new rows. See [Read the audit log](docs/use/audit-log.md#before-you-begin).
- A plan that changes nothing ends `no-changes`, a new status, in place of `approved`. It is a plan whose apply OpenTofu would find nothing in: each resource change a no-op that neither moves nor imports, no output that changes, and nothing changed outside OpenTofu. It never expires, keeps no saved plan, takes no approval, and never applies: `writ approve --remote ID` and `writ apply --remote ID` refuse it with HTTP 409 and class `state`, `plan ID changes no resource`. `GET /v1/plans?status=no-changes`, `writ plans --remote --status no-changes`, and the plans list's Status picker find it. After a merge whose newest plan of the merged sources is `no-changes`, `POST /v1/runs` answers 200 with `run` `null` and the plan's id, and `writ apply --remote --merged` says there is nothing to apply and exits 0, so the apply job passes; if a run applied to the `stack@env`, or its state moved, after the plan, it is refused with `state`. `writ approve --remote --pipeline` lists a pipeline's `no-changes` plans and approves the rest, and passes for a pipeline of only such plans. `writ apply --remote --yes` prints a `no-changes` plan and exits 0. The control UI shows it in a grey pill, with Approve and Apply marked not needed and no apply command. Migration 0019 lets the plans table hold the status, as a pair of files, one an engine, since SQLite cannot alter a CHECK; no row moves, so a live plan from before that changes nothing stays `approved` until it expires. See [A plan that changes nothing](docs/concepts/how-writ-works.md#a-plan-that-changes-nothing).
- The control UI is redesigned: a sidebar of sections with their counts, a Stacks page, every page set in cards with labels in one column, and no lines that say what a button does. A stack's resources group by service, module, or none, with a strip of categories and counts, a filter on address, type, and ID that works with scripts off, and rows that open to show the full ID, ARN, and region. A plan keeps its approval, apply, and facts in one head card, with Action and Risk pickers over its changes. Access no longer shows your own grants; Who you are does.
- A stack's resources read better on a real stack. A type's label writes its acronyms in capitals, such as `IAM role`, `LB listener`, and `ACL token`. Under a category or module heading a row shows the resource's name and key without its module and type, and the flat view and the opened row show the whole address. A long address breaks after `/`, `:`, `.`, or `[`. A row whose ID is its ARN shows the name the ARN ends with, and the opened row shows the ARN once. An opened row shows the provider without its registry host and the region from the index or the ARN. The module chip shows only off the root module.
- The control UI names the product Writ, and says `writ serve` only for the command. Access, Settings, and Repositories no longer say they are read from the config file.
- A `writ serve` with `provider_uids` marks itself not dumpable at start, because it holds state keys and secrets: no process of its own user can trace it or read its memory, and it writes no core dump. See [Run isolation and egress](docs/server/run-isolation.md#1-reserve-provider_uids-and-separate-directories).
- A plan that failed because its state has no secret set shows the explanation once, in the note with the adopt command. Its diagnostic is one short line. The plan's document is unchanged.
- Internal: `writ serve` runs each OpenTofu run as a job of an executor, in the new `internal/runner` package, still in its own process and with no change in what a run does or answers. Separate runners will build on this seam.

### Fixed

- Approvals, Plans, and Runs opened on the first environment by name, so Approvals could show no plan while the sidebar counted several. With no `?env=`, Approvals now opens on the environment with the most plans that wait, Plans on the one with the most live plans, and Runs on the one with the most plans that apply, then failed runs in the last 24 hours, then live plans. Each falls back to the first environment. The environment tabs of Approvals count the plans that wait, and those of Plans the live plans. Neither page has an All tab, because `GET /v1/plans` lists one environment at a time.
- Plan review shows changes to scalar maps such as tags one key at a time. The Plans table leaves the Changes cell blank when no plan was produced.
- The stack header labels the drift check result. A state serial written outside Writ has one adoption note on the stack page when the drift check confirms it needs adoption. The overview alert explains why adoption is needed.
- The control UI keeps hyphenated environment names together in table cells.
- The control UI keeps a stack's name on one line in the plans, runs and audit tables, shows the commit a person's plan planned, and writes settings durations short, such as `24h` for `24h0m0s`.
- `writ serve --check` no longer reports run limits off when it runs under a shell that then starts `writ serve`, as a Nomad task's `sh -c '... --check && exec writ serve'` does. The check leaves out its own ancestors, which are gone once `writ serve` runs.
- `writ serve --check` no longer warns that a team of people may apply but matches no ref. A person's token names no branch, so the warning now covers CI teams only, and a GitHub setup, where people apply, checks clean.
- The NixOS module's `RestrictNamespaces` allows `net`. Without it, every OpenTofu run under `egress_mode` `report` or `enforce` failed at start with `operation not permitted`, since each step starts in a network namespace of its own. Under those modes, `writ serve --check` now starts a probe in a run's own network, so a unit of your own that refuses the namespace fails the check, and the unit doesn't start, rather than every run. The error names the network namespace with the others it needs.

- Each OpenTofu step of `writ serve` runs in an IPC namespace of its own. Before, steps shared `writ serve`'s: a step's System V shared memory outlived the step, and a later run could attach to it by its key and read it. The NixOS module's `RestrictNamespaces` now allows `ipc`, which `writ serve` needs to make the namespace; a unit of your own with `RestrictNamespaces` needs it too. See [What each run can see on disk](docs/server/run-isolation.md#filesystem-view-and-namespaces).
- Merged apply checks the caller's apply grant before returning approval requirements, plan ids, run ids, or state versions.
- An apply, after a merge or by a plan's id, checks that the principal may apply on the stack@env before `writ serve` reads the commit, its ref, or its files with the forge's token, on GitLab and GitHub. Before, a principal with no apply grant could make `writ serve` read a private repository, and a refused read could name a file. The plan's risks are still checked after.
- A repository's forge kind is part of its match: switching a `forge` block from GitLab to GitHub at the same name and URL reads the repository again, rather than reading GitLab's project id through the GitHub client.
- A remote command that gets an answer it can't use, such as `writ` 0.1.5 meeting the 200 that `writ serve` 0.1.7 sends for a merged apply with nothing to apply, fails with an error that says so and names both versions, and with `--json` prints the command's failure document. For remote apply, this includes the 200 with nothing to apply, the 202 that starts a run, the run poll, and the request outcome. A proxy's error page during the run poll is named as an answer that is not JSON, with the run to follow, not as version skew. Every answer of `writ serve` now carries `X-Writ-Version`, and a remote command warns once on stderr when the server is a newer release than `writ`: a newer major or minor version, or, before 1.0, any newer version. See [Version skew](docs/cli/using-the-cli.md#version-skew).
- A merged apply retry can return HTTP 200 with no run when the newest run applied the merged sources and wrote the current HTTP state version. This also works after a revert to sources that had an older no-changes plan. Run starts are ordered independently of the server clock. A retry that relies on a previous run on S3 asks for a new plan. See [Apply after a merge](docs/use/plan-and-apply.md#apply-after-a-merge).
- A notification fails immediately on an invalid TLS certificate, an HTTPS URL that answers in plaintext HTTP or with anything else that isn't TLS, or a host name that doesn't resolve. A `429` with `Retry-After` delays the next send to that receiver by up to 5 minutes, including when it was the last attempt. Events dropped from a full queue count under their own kind. See [How delivery works](docs/ci/notifications.md#delivery-and-retries).
- `writ serve --check` reports when the delivery-counts table still needs a migration. It reports a read error if the table exists and the Postgres role lacks permission.
- A plan that changed nothing was `approved` when no approval rule matched it, so the control UI offered its apply command, said its author could not approve it, and counted it among the approved plans of its stack in the overview, while `writ plan --remote` said it had no change to apply. Its apply ran OpenTofu for nothing and superseded every other live plan of the `stack@env`. It is now `no-changes`, above. `writ plan --remote` no longer says a plan whose only change is an output has no change to apply.
- `tofu show` and `tofu apply` read the saved plan from the run's scratch directory, which every process of the run may write. OpenTofu 1.13.9 starts no provider for `show` of a saved plan it wrote, because the plan holds the providers' schemas, but it starts every provider for a saved plan without them, and such a provider could replace the file after `show` read it: Writ then sealed, or `tofu apply` applied, a saved plan other than the one the plan document and policy came from. Writ now reads the saved plan as soon as `tofu plan` exits, and `show` and `apply` read it from a sealed in-memory file that no process can change. See [Plan to apply](docs/concepts/how-writ-works.md#2-isolated-planning-and-masking).
- A team's `writ serve` that runs as a user other than root, as the NixOS module and [Run isolation and egress](docs/server/run-isolation.md) set it up, failed every OpenTofu run with `fork/exec /proc/self/exe: permission denied`. Making the run's scratch directory as the provider uid left writ not dumpable, and the kernel then refused writ the uid map of the run's user namespace. Writ now makes itself dumpable while it starts a run's filesystem view, and not dumpable again right after. A provider or the `writ serve --check` probe that starts as a provider uid waits until then, because that start marks writ not dumpable too.
- `writ serve --dev` took an approval of a kept speculative plan, which the control UI never offers. Every control plane now refuses it with HTTP 409 and class `state`, as it refuses a drift plan; a team's control plane answered 400 and class `usage` before.
- The note of an expired plan set a space before its full stop.
- A provider error or resource address that quoted the AWS role credentials the credential endpoint served a run kept the secret access key and session token in the stored plan or apply, because the mask knew only the endpoint's token. Each run's mask now knows the secret of every set of credentials the endpoint assumed for the run, refreshes included, on plans, refused plans, applies, index refreshes, and adoptions on S3. Those credentials aren't sealed into a state's secret set.
- A refused plan on S3 read and opened every secret set of the `stack@env` before the mask checked its 4 MiB limit. It now reads them one at a time, counts each secret once, and fails the plan when they pass the limit.
- A plan of a stack on S3 that tofu refused, as for a permission the plan role lacks, kept only `tofu plan exited with code 1`. It now keeps each diagnostic's summary and place, swept by a mask that knows every secret set `writ serve` keeps for the stack, with each instance key quoted once or twice shown as `["(sensitive)"]`.
- A sign-in through the browser that began while a `writ login` device login waited for its token read the provider's client config as the device login wrote to it, a data race.
- The docs for the control UI's sign-in and the `people` issuer now say that `writ login` through a browser needs `http://127.0.0.1/callback` as a redirect URI.

## 0.1.0 - 2026-11-17

The first release. Writ is a control plane for OpenTofu that you host yourself. It runs OpenTofu 1.13.9, reads repositories from GitLab, and gets cloud credentials from AWS roles. The release has static binaries for Linux and macOS on amd64 and arm64, signed with minisign key `D2D9A37AF1098999`, and the image `ghcr.io/mr-karan/writ:0.1.0`. The macOS binaries have not yet run on a Mac.

### The control plane

- `writ serve` plans the OpenTofu stacks of a Git repository by commit, from GitLab or, under `writ serve --dev`, from a local repository. It keeps the masked plan to show and the saved plan to apply, sealed with AES-256-GCM under the environment's key.
- `writ serve --dev` runs the same control plane for one person on loopback, with SQLite.
- A team's `writ serve` keeps its records and the state it serves in Postgres, signs people in with OIDC through `writ login` or the control UI, signs CI jobs in with their OIDC tokens, and has teams, grants, an audit log, rate limits, and time limits.
- The `http` state backend, sealed and versioned, where a plan's token can only read. A stack can instead keep its own `backend "s3"`, with a plan role that cannot write the bucket and an apply role for approved applies, from the credential broker's AWS roles.
- The state index of what each stack manages, `writ state adopt` for a state that `writ serve` did not write, and drift checks on a schedule with a `drift` block.

### Approvals and applies

- An approval names one plan id, a SHA-256 over the masked plan, the saved plan, the commit, the stack, and the environment. The apply runs that sealed saved plan.
- Approval rules by stack, environment, and risk class. The author's approval does not count, and a CI job that a person started counts as that person.
- A plan that a newer plan replaced, or whose state moved, is refused. `--override` applies without approvals, with a recorded reason, for a person with `override`.
- `writ apply --remote --merged` applies, after a merge, the approved plan whose sources equal the merged commit's.
- A GitLab CI component that plans each merge request, blocks the merge until each plan has its approvals, and applies after the merge, and `writ ci gitlab` to print its lines. No real GitLab instance has run it yet.

### Secrets and isolation

- One mask, `internal/mask`, over everything `writ serve` stores or shows: OpenTofu's sensitive marks, a sweep by value in plain, URL, JSON, hex, and base64 forms, names such as `password`, and an allow-list of keys. `just verify-mask` tests it with two canary secrets.
- On a team's `writ serve`, each `tofu` process runs as its own uid in new user, mount, and pid namespaces, on a root that holds only its run's files, with no capabilities. Module sources pass an allow-list, and `init` gets no cloud credential.

### Policy

- Rego policy sets in the server's config judge each masked plan when it is made and again before its apply. A mandatory set's deny refuses the plan, and nothing overrides it. `just policy-parity` requires the same verdicts from `conftest`.

### Console to code

- `writ import bulk` writes `resource` and `import` blocks for existing objects, read through their provider, with references in place of literal ids and `for_each` for objects of one shape.
- `writ import accept` passes only a plan that imports exactly those objects and changes nothing else, apart from a named list of provider-only settings.

### Agents

- `writ mcp` serves Model Context Protocol tools that plan a commit and read plans, runs, drift, the state index, and the policy. No tool applies or approves.
- `writ agent init` installs the writ skill into a repository.

### Packaging

- `--json` on every command but `serve`, `mcp`, `ci`, and `help`, with one versioned document on stdout.
- Static binaries for Linux and macOS on amd64 and arm64, a `writ serve` container image with OpenTofu 1.13.9, an install script that checks a minisign signature, a Nix flake with a NixOS module, and reproducible builds. `just release-dry-run` builds them all, signed with a throwaway key.

