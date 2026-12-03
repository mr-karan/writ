# Control UI

`writ serve` serves a server-side HTML web interface under `/ui/`, and `GET /` redirects there. Each page calls the same `/v1` handlers in-process with your browser session, so it enforces the same grants and writes the same [audit log](../concepts/glossary.md) rows (`via = browser session`) plus one row for the page request.

## Sign in

- **Team server:** Open `https://URL/ui/` and select a configured `people` issuer (**Continue with ISSUER**). Register `https://URL/ui/callback` on your OAuth application. How the flow works is in [Sign-in and access](../server/sign-in-and-access.md#control-ui-sign-in).
- **Dev server (`writ serve --dev`):** Run `writ ui` in a terminal and open the printed link. The link works once and expires after 10 minutes.
- **Sign out:** Click the sign-out button in the sidebar footer (`POST /ui/logout`). It ends your Writ browser session without signing you out of your IdP.

To turn off `/ui/` on a team server, set `ui { enabled = false }` in [Server config](../server/config.md).

## Navigation and pages

The sidebar links to ten sections: **Overview**, **Stacks**, **Runs**, **Plans**, **Approvals**, **Repositories**, **Access**, **Policies**, **Audit**, and **Settings**. Live counts appear beside **Stacks** (stacks needing action), **Runs** (plans applying), **Approvals** (plans waiting), and **Repositories**. The sidebar footer shows the last repository poll time or poll failure count, a link to your permissions (`/ui/whoami`), and the sign-out button.

Every page footer shows when the page loaded (and its auto-reload interval when active), an expandable **API** section listing the matching `/v1` routes and CLI command, and a **JSON** (`?as=json`) link to the raw document.

| Page | Path | Shows |
| --- | --- | --- |
| Overview | `/ui/` | Environment counts, alerts, waiting and active plans, and up to 200 stacks with state |
| Stacks | `/ui/stacks` | Searchable list of stacks across environments, with stacks needing action first |
| Stack | `/ui/stack?stack=STACK&env=ENV` | One stack's **Resources** (state index), **Drift**, **Runs**, and **Plans** |
| Runs | `/ui/runs`, `/ui/runs/{id}` | Apply history across environments and per-run masked apply events or diagnostics |
| Plans | `/ui/plans`, `/ui/plans/{id}` | Filterable plan list and masked plan diffs with approval actions |
| Approvals | `/ui/approvals` | Pending plans split into **Plans by others** and **Yours** |
| Drift check | `/ui/drift/{ref}` | One drift check's timing, commit, outside vs code changes, or failure details |
| Repositories | `/ui/repos`, `/ui/repos/{name}`, `/ui/repos/new` | Registered repositories, poll and webhook status, discovered stacks, and the Add repository form |
| Access | `/ui/access`, `/ui/whoami` | Configured grants and teams, and your session details and effective grants |
| Policies | `/ui/policies` | Summary of policy sets, rules, and 7-day hits, a scannable rule table per set with expandable Rego and recent hits, and a Source tab for full `.rego` files |
| Audit | `/ui/audit` | Filterable audit log defaulting to changes only |
| Settings | `/ui/settings` | Browser theme (System, Light, Dark), server health, config summary (including `apply_from`), and notifier delivery counts |
| Getting started | `/ui/start` | Setup checklist from control plane connection through first approved apply |

### Overview and Stacks

**Overview** (`/ui/`) has environment filter tabs (**All** plus each environment you can read) and four summary cards: **Waiting for approval** (split into plans by others and yours), **Applying** (plus planning), **Failed** (runs in the last 24 hours), and **Drifted** (out of checked stacks). Below them, **Alerts** surfaces drift (changes the default branch's code would make read "merged code not applied yet: apply the default branch's plan"), failed drift checks, outside writes, failed runs, expiring plans, and failed repository polls, followed by **Waiting for approval**, **Applying now**, **Planning now** (when active), and **Stacks with state**.

**Stacks** (`/ui/stacks`) lists every readable `stack@env` that has state or a live plan, ordered so stacks needing action come first: running work, failed drift checks, waiting plans, drifted stacks, then the rest. Filter by environment tabs (**All** or one environment) and search by stack name.

### Stack pages

A stack page (`/ui/stack?stack=STACK&env=ENV`) displays the stack's drift status, resource count, HTTP state version or S3 serial, and last indexed time. If state was written outside Writ or lacks a [secret set](../concepts/glossary.md), the top of the page shows a warning and the exact `writ state adopt` command to run ([Adopt a state](adopt-state.md)).

Four tabs inspect the stack:

- **Resources:** Managed resources from the [state index](../concepts/glossary.md) (never raw state values). Includes a service category strip, search by address, type, or ID, grouping by **Service**, **Module**, or **Flat**, drift markers, and expandable rows showing `Address`, `Provider`, `ID`, `ARN`, `Identifier`, `Region`, `Namespace`, `Modify index`, and links to the latest drift check.
- **Drift:** Latest drift check summary, outside vs code changes, failure details, and up to 20 kept checks linking to `/ui/drift/{ref}`.
- **Runs:** Recent apply runs for the stack.
- **Plans:** Recent plans for the stack, with a link to older plans on `/ui/plans`.

### Approvals and Plans

**Approvals** (`/ui/approvals`) shows pending plans waiting for approval across environment tabs (**All** and each environment, opening on the environment with the most pending plans and showing waiting counts on each tab). It separates **Plans by others** (plans you can review) from **Yours** (plans you authored and can't approve).

**Plans** (`/ui/plans`) lists plans newest first across environment tabs (**All** and each environment, with live plan counts on each tab). An environment with no stack, no live plan, and no failed run in the last 24 hours gets no tab of its own: **All** still counts it, and `?env=NAME` still opens it. Filter by stack name, status, and starter (`person` or `ci`), and page through older plans with cursors.

A **plan page** (`/ui/plans/{id}`) renders only the [masked plan](../concepts/glossary.md):

- **Decision card:** Progress steps, required approvals, list of approvers, the **Approve this plan** button, a **Reject this plan** form that takes a reason of 10 to 500 characters (for the plan's author and approvers, while the plan is `pending` or `approved`; see [Reject a plan](plan-and-apply.md#reject-a-plan)), a copyable `writ apply --remote ID` command, and an **Audit trail** link to `/ui/audit?plan=ID`. Approval is disabled if you authored the plan, if the plan is speculative, or if the plan document can't be parsed.
- **Metadata:** Plan ID or ref, author and person ID, starter, Git commit/origin, timestamps, teams that can apply, risk classes, policy verdict, and OpenTofu version.
- **Diagnostics and Policy:** Plan diagnostics and Rego policy results (`deny` and `warn` messages).
- **Changes:** Summary tally (`to add`, `to change`, `to destroy`, `to replace`, `to forget`, `to import`, `unchanged`), action and risk filters, and pagination (200 changes per page). Changes group by module and address with `action_reason`, `forces replace` chips, import IDs, moves, deposed objects, before and after attributes, `(sensitive)` markers, unchanged attributes, and attributes known after apply.
- **Extra sections:** Collapsible **Changed outside OpenTofu** (drift), **Outputs** diff table, **Network** egress table (when `egress_mode` is `report` or `enforce`), and **Plan as text**.

### Runs

**Runs** (`/ui/runs`) lists apply runs newest first with an **All** tab across every readable environment (which adds an `Env` column) plus one tab per environment. When opened without `?env=`, it opens on the busiest environment (active applies, then recent failures, then live plans). Each row shows status, run ID, stack, plan ID, actor (with an `override` chip when approvals were skipped), start time, and duration.

A **run page** (`/ui/runs/{id}`) shows progress steps, linked plan and author, actor, approvers, override reason if any, start and end times, state version, masked failure diagnostics, per-resource apply summary (`added`, `changed`, `destroyed`, `imported`) and event table (address, action, outcome, duration), **Network** egress table, **Run as text**, and an **Audit trail** link to `/ui/audit?run=ID`.

### Policies

**Policies** (`/ui/policies`) is read-only. It shows the [policy sets](../policies/reference.md) `writ serve` loaded from the `policy` block of its config at startup. To change a set, edit its files and redeploy `writ serve`. Anyone with `read` or `admin` on any `stack@env` can open it, as for `GET /v1/policy`.

Two tabs switch between the rule table and raw files:

- **Rules** (`/ui/policies`): starts with a summary strip showing the number of policy sets, rules (split by effective action), and readable denies and warnings in the last 7 days. Each set has a table of its rules, sorted with rules that fired in the last 7 days first:
  - **Rule:** the rule's OPA `# METADATA` `title` and `description` (with an optional `custom.severity` tag), or its Rego name and `file:line` when unannotated.
  - **Action:** `Block` for a `deny` or `violation` rule in a `mandatory` set, or `Warn` for an `advisory` set or `warn` rule.
  - **Hits (7 days)** and **Last hit:** readable plan hits from `GET /v1/policy/hits`, with the last hit linking to its plan page.
  - Expanding a rule row shows its Rego name and file link, up to 5 recent readable plans it hit, and its highlighted Rego source with original line numbers.
- **Source** (`/ui/policies?view=source`): lists each `.rego` file with line numbers and syntax coloring. A file longer than 35 lines shows its first 30 and folds the rest.

With no policy set configured, the page says so and links to [Write a policy](../policies/write-a-policy.md).

### Audit

**Audit** (`/ui/audit`) lists the audit log newest first, changes only by default. Its filters and row details are in [Audit log](audit-log.md#4-read-the-audit-log-in-the-control-ui).

## Security headers and browser behavior

- Session cookie flags are in [Sign-in and access](../server/sign-in-and-access.md#control-ui-sign-in).
- Forms enforce cross-origin request checks (`Sec-Fetch-Site` and `Origin`).
- If a page can't commit its audit row, it returns `503`, sets no cookie, and redirects nowhere. A failed sign-out also shows that error page and leaves the session and cookie in place.
- Every `/ui/` response sends a strict Content Security Policy with no inline scripts, inline styles, or third-party origins:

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

Pages work with JavaScript disabled. JavaScript adds local-timezone tooltips, relative timestamps, menu toggles, and copy buttons. Pages use system fonts, load no external assets, and support light, dark, and system themes.

## Limits

- Pages refresh instead of streaming live events: active plan pages reload every 3 seconds, active run and drift-check pages every 5 seconds, and overview, plans, and stack pages with active work every 30 seconds.
- Overview and Stacks list the first 200 stacks with state (and inspect the newest 200 plans per status and 200 failed runs per environment).

## Next steps

- [Plan and apply](plan-and-apply.md): approve and apply plans from the CLI or CI.
- [Audit log](audit-log.md): filter and paginate audit entries from the CLI, UI, and API.
- [Sign in and access](../server/sign-in-and-access.md): configure OIDC `people` issuers and browser sessions.
