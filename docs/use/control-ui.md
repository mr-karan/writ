# Control UI

`writ serve` serves a server-side HTML interface under `/ui/` (`GET /` redirects there). Every page calls `/v1` handlers in-process with your browser session, enforcing the same grants and writing the same [audit log](../concepts/glossary.md) rows (`via = browser session`) plus one row for the page request.

## Sign in

- **Team server:** Open `https://URL/ui/` and pick a `people` issuer (**Continue with ISSUER**). Register `https://URL/ui/callback` on your OAuth app ([Sign-in and access](../server/sign-in-and-access.md#control-ui-sign-in)).
- **Dev server:** Run `writ ui` and open the one-time link, which expires after 10 minutes ([Quick start](../get-started/quick-start.md)).
- **Sign out:** Click sign out in the sidebar footer (`POST /ui/logout`). It ends your Writ session without signing you out of your IdP.

Set `ui { enabled = false }` in [Server config](../server/config.md) to disable `/ui/`.

## Navigation and pages

- **Sidebar:** Live counts for **Waiting to apply**, **Drift**, **Stacks**, **Runs**, and **Repositories**, plus a footer with repo poll status, `/ui/whoami`, and sign-out. Below `64rem`, it collapses behind a **Menu** drawer (`Esc` closes it).
- **Command palette:** Press `Ctrl K` (`Cmd K` on macOS) or `/` outside inputs. Queries `GET /ui/palette` for readable pages, up to 200 stacks, recent merge and pull requests (matching `!N`, `#N`, or the number), and the 30 newest plans and runs, or jumps straight to a pasted plan ID, plan ref, or run ID.
- **Page footer:** Load time, auto-reload interval, matching `/v1` routes and CLI commands under **API**, and a **JSON** (`?as=json`) link.

| Page | Path | Shows |
| --- | --- | --- |
| Overview | `/ui/` | Environment counts, waiting plans, alerts, active work, up to 200 stacks |
| Waiting to apply | `/ui/pending` | Default-branch plans waiting to apply |
| Drift | `/ui/drift` | Drifted stacks and failed checks |
| Stacks | `/ui/stacks` | Searchable stacks, action items first |
| Stack | `/ui/stack?stack=STACK&env=ENV` | Stack **Resources**, **Drift**, **Runs**, **Plans** |
| Resource | `/ui/stack/resource?stack=STACK&env=ENV&address=ADDRESS` | Masked attributes from newest `http` state |
| Runs | `/ui/runs`, `/ui/runs/{id}` | Apply history and masked run logs |
| Plans | `/ui/plans`, `/ui/plans/{id}` | Plan list and masked diffs with apply actions |
| Merge request | `/ui/repos/{name}/merge-requests/{number}` | All readable plans of one merge or pull request, current status first and history by commit |
| Drift check | `/ui/drift/{ref}` | Check timing, commit, changes, or failure |
| Repositories | `/ui/repos`, `/ui/repos/{name}`, `/ui/repos/new` | Repos, poll status, stacks, Add repository form |
| Access | `/ui/access`, `/ui/whoami` | Grants, teams, and your session |
| Policies | `/ui/policies` | Policy sets, 7-day hits, `.rego` source |
| Audit | `/ui/audit` | Filterable audit log (defaults to changes) |
| Settings | `/ui/settings` | Theme, health, config summary, notifier counts |
| Getting started | `/ui/start` | Setup checklist through first apply |

### Overview and Stacks

**Overview** (`/ui/`) filters by environment and shows summary cards (**Applying**, **Failed** in 24h, **Drifted**), **Waiting to apply** (live default-branch plans with **Review and apply** on `ready` plans; rows clear once applied, failed, expired, stale, or refused), **Alerts** (drift, failed checks, outside writes, failed runs, expiring plans, failed repo polls), active work, and **Stacks with state**. Unapplied merges show as code drift, while edits that only revert outside changes count as outside drift.

**Stacks** (`/ui/stacks`) lists readable targets with state or a live plan (excluding stacks whose drift checks stopped; see [Drift](drift.md)), filterable by name and status (`waiting`, `drifted`, `failed`, or `clean`) with action items first. A stack waits when it has a `ready` plan, or its drift check is `unapplied`: merged code not applied yet, and nothing changed outside OpenTofu. Both filters stay when you switch environment tabs.

### Waiting to apply and Drift

- **Waiting to apply** (`/ui/pending`) lists readable default-branch plans waiting to apply, filterable by environment, **Show** (`everyone` or `mine`), stack name, and status (`planning`, `ready`, or `applying`). A plan counts as yours when you started it, opened its merge request, or merged it. Rows mark your plans with `yours` and show who opened the merge request when that differs from who merged it.
- **Drift** (`/ui/drift`) groups stacks with outside edits under **Drifted**, with any unapplied default-branch code, and failures under **Check failed**. A stack with only unapplied code isn't drifted and isn't listed. Filter by part of a stack name or by status (`drifted`, `outside`, `code`, or `failed`); both filters stay across environment tabs. It lists drift alerts for up to 200 stacks with alerts per environment.
- **Drift check** (`/ui/drift/{ref}`) shows check timing, commit, changes, or failure. Each changed address links to its resource page when the stack uses Writ's `http` backend and the resource is in the index. Stored checks also show masked before and after attribute values through the same mask the plan page uses.

### Stack pages

`/ui/stack?stack=STACK&env=ENV` shows drift status, resource count, HTTP state version or S3 serial, last indexed time, an **Audit log** link filtered to that stack, and any waiting default-branch plan above four tabs: **Resources** ([state index](../concepts/glossary.md) paged at 200 resources per page with search, **Service**/**Module**/**Flat** grouping, whole-set category counts, drift markers, a warning for resources [another stack also manages](plan-and-apply.md#two-stacks-manage-one-resource), and **Show in state** on `http` stacks), **Drift** (latest plus up to 20 kept checks linking to `/ui/drift/{ref}`), **Runs**, and **Plans**.

Click **Plan again** to plan the default branch's head as you (requires `plan`; also shown on failed, expired, superseded, or stale plans). When state changed outside Writ or lacks a [secret set](../concepts/glossary.md), a banner prints the `writ state adopt` command ([Adopt a state](adopt-state.md)).

A **resource page** (`/ui/stack/resource?stack=STACK&env=ENV&address=ADDRESS`) shows masked attributes from the newest `http` state version (same `read` grant as `GET /v1/state/resources`), printing sensitive values and known secrets as `(sensitive value)`.

### Plans

**Plans** (`/ui/plans`) lists plans newest first across environment tabs (idle environments omit a tab but stay in **All** and `?env=NAME`), filterable by part of a stack name, **Show** (`everyone` or `mine`, using the same ownership rule as `yours`), status, and starter (`person`, `ci`, `writ`). Every filter runs before pages are cut and stays when you switch environment tabs. Replaced plans show `stale` and what replaced them ([How Writ works](../concepts/how-writ-works.md)). The **Stale plans** picker (`hide_stale=true|false`) hides stale plans by default on **Status: ready**, filtering before pagination (matching `GET /v1/plans?hide_stale=true` and `writ plans --hide-stale`).

A **plan page** (`/ui/plans/{id}`) renders only the [masked plan](../concepts/glossary.md):

- **Top warnings:** Deletes, replacements (with forcing attributes), resources [another stack also manages](plan-and-apply.md#two-stacks-manage-one-resource), and suggested `moved` blocks for unambiguous delete/create pairs.
- **Progress:** The plan's run, who started it, and when. A plan you can apply rechecks its status every 15 seconds and when you return to its tab, and reloads if someone applied or replaced it.
- **Actions:** **Apply this plan** for eligible default-branch plans, or **Apply with override** when an overridable policy denies.
- **Diff and metadata:** Author, commit, teams that can apply, risk classes, diagnostics, Rego `deny`/`warn` messages under each rule's title and description (linked to the rule and to the resource it names), and changes paginated 200 per page (with page controls above and below the list) combined with address search (`q`) and action/risk filters. Each change shows OpenTofu's masked plan text ([the mask](../server/secrets.md#opentofus-plan-text) replaces secrets with `(sensitive)`) plus a folded attribute table.
- **Extra sections:** Collapsible **Changed outside OpenTofu**, **Outputs**, **Network** egress table (under `egress_mode` `report` or `enforce`), and complete **Plan as text** (matching `writ show ID`).

When OpenTofu text isn't available (older plans, failed `tofu show`, or withheld by the mask), the page shows a **Raw diff** built from the masked plan (first 1 MiB inline, full text under **Plan as text**) with attribute tables open.

### Merge requests and pull requests

`/ui/repos/{name}/merge-requests/{number}` gives one stable URL for the life of a merge request (`!N` on GitLab) or pull request (`#N` on GitHub), even without a write token. Plan pages, **Plans**, **Waiting to apply**, and merge request comments link to it.

- **Current plans:** At the top, each `stack@env`'s newest plan with status, change counts, policy outcome, next action, and plan link. Actionable plans come first, and stacks with no changes are grouped together at the end. After merge, each stack shows its default-branch plan and run (waiting to apply, applying, applied by whom and when, or failed).
- **Dropped stacks:** A stack planned by an earlier commit that the newest commit hasn't planned appears in its own section so it doesn't look current.
- **Commits:** Below, history grouped by commit, newest first, with older commits folded. The page lists the 10 newest commits, then a link to show the rest.
- **External link and title:** Links back to the Git host, with the merge request title when Writ knows it, without contacting the Git host while rendering.
- **Permissions and refresh:** Shows only plans you can read, without revealing hidden stacks. An unknown repository, an unknown number, and a request with no readable plans all return the same `404` page. Reloads every 30s while any plan is planning or applying.

### Runs

- **Runs** (`/ui/runs`) lists apply runs newest first across **All** and per-environment tabs (opening on the busiest tabbed environment without `?env=`, or **All** when nothing is live), filterable by part of a stack name, **Show** (`everyone` or `mine`), status (`applying`, `applied`, or `failed`), and **Override** (`all` or `only`), with cursor pagination and filters preserved across environment tabs. Each row shows status, IDs, actor (with an `override` chip when used), start time, and duration.
- **Run page** (`/ui/runs/{id}`) shows progress steps, linked plan and actor, override reason, state version, masked **Log**, diagnostics, per-resource events, **Network** egress table, **Run as text**, and an **Audit trail** link to `/ui/audit?run=ID`. Failed runs summarize resource outcomes and offer **Retry** to plan the default branch against current state.

Opening `/ui/plans/{short}`, `/ui/runs/{short}`, or `/ui/drift/{short}` with at least 8 characters of an ID redirects to the full page when exactly one readable record starts with that prefix. Ambiguous, unknown, and unreadable prefixes return the same not found page. Write routes and `/v1/` API routes never accept short IDs.

### Policies

**Policies** (`/ui/policies`) is read-only and displays startup [policy sets](../policies/reference.md) to anyone with `read` or `admin` on any `stack@env` (matching `GET /v1/policy`). Edit `.rego` files and redeploy `writ serve` to update them.

- **Rules** (`/ui/policies`): Summary strip and per-set tables sorted by 7-day hits (`GET /v1/policy/hits`), showing OPA `# METADATA` title/description (or Rego name and `file:line`) and action (`Block` or `Warn`). Expanding a row reveals up to 5 recent hit plans and highlighted Rego source.
- **Source** (`/ui/policies?view=source`): Syntax-colored `.rego` files with line numbers (files over 35 lines fold after line 30). With no policy sets configured, it links to [Write a policy](../policies/write-a-policy.md).

### Audit

**Audit** (`/ui/audit`) lists newest changes first, or oldest first when filtered by plan. Filter by environment, stack, operation, **Result** (`all`, `done`, or `refused`; refusals stay visible by default), person (stable ID or display name shown in the list, listing matches to choose from when more than one person matches), plan or run (full ID or at least 8 characters of a readable ID), and **Since (UTC)** / **Until (UTC)** (accepting `YYYY-MM-DD`, `YYYY-MM-DD HH:MM`, or RFC 3339). Invalid filter inputs keep everything you typed and show the error beside the form instead of replacing the page. Refusals show a short summary; expand the row for the full reason if you made the request or have `admin` on every listed stack ([Audit log](audit-log.md#4-read-the-audit-log-in-the-control-ui)).

## Security headers and browser behavior

- Session cookie flags are in [Sign-in and access](../server/sign-in-and-access.md#control-ui-sign-in); forms enforce `Sec-Fetch-Site` and `Origin` checks.
- If a page can't commit its audit row, it returns `503` without setting cookies or redirecting (a failed sign-out keeps the session).
- Pages work without JavaScript (JS adds timezone tooltips, relative times, menu drawer, command palette, and copy buttons), load no external assets, and support light, dark, and system themes.
- The overview, the stacks list, and the settings are compressed with gzip. Every other page and document stays uncompressed, and so do these when a filter other than the environment is set: a compressed answer's size could help someone who watches the network guess what the page holds. For the same reason, a reverse proxy in front of Writ shouldn't compress `/ui/`.
- Every `/ui/` response sends a strict Content Security Policy (no inline scripts, inline styles, or third-party origins):

```
Cache-Control: no-store
Content-Security-Policy: default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; connect-src 'self'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'
Content-Type: text/html; charset=utf-8
Referrer-Policy: no-referrer
X-Content-Type-Options: nosniff
Date: Mon, 16 Nov 2026 06:22:31 GMT
Transfer-Encoding: chunked
```

Headers from `/ui/whoami`, 2026-11-16.

## Limits

- Active run pages stream masked resource addresses into **Log** and reload once when the run ends (every 5s without JavaScript).
- The page of a plan still being created reloads once when the plan ends (every 3s without JavaScript).
- Other active pages auto-reload: drift checks every 5s, and overview, plans, stack, and merge request pages with active work every 30s.
- Overview and Stacks list the first 200 stacks with state (inspecting the newest 200 plans per status and 200 failed runs per environment).

## Next steps

- [Plan and apply](plan-and-apply.md): apply default-branch plans.
- [Audit log](audit-log.md): filter and paginate audit rows.
- [Sign in and access](../server/sign-in-and-access.md): configure OIDC `people` issuers and browser sessions.
