# Control UI

`writ serve` serves a server-side HTML web interface under `/ui/`, and `GET /` redirects there. Each page calls the same `/v1` handlers in-process with your browser session, so it enforces the same grants and writes the same [audit log](../concepts/glossary.md) rows (`via = browser session`) plus one row for the page request.

## Sign in

- **Team server:** Open `https://URL/ui/` and select a configured `people` issuer (**Continue with ISSUER**). Register `https://URL/ui/callback` on your OAuth application. See [Sign-in and access](../server/sign-in-and-access.md#control-ui-sign-in) for how the flow works.
- **Dev server (`writ serve --dev`):** Run `writ ui` in a terminal and open the printed link. The link works once and expires after 10 minutes.
- **Sign out:** Click the sign-out button in the sidebar footer (`POST /ui/logout`). It ends your Writ browser session without signing you out of your IdP.

To turn off `/ui/` on a team server, set `ui { enabled = false }` in [Server config](../server/config.md).

## Navigation and pages

The sidebar starts with **Overview**, **Waiting to apply**, and **Drift**. Live counts show the default-branch plans waiting to apply and the stacks with drift or failed drift checks across environments you can read. **Stacks**, **Runs**, and **Repositories** also show counts for stacks needing action, plans applying, and repositories.

The sidebar footer shows the last repository poll time or poll failure count, a link to your permissions (`/ui/whoami`), and the sign-out button. On screens narrower than `64rem`, the sidebar collapses behind a **Menu** button that opens as an overlay drawer; press `Esc` or click the backdrop to close it.

Press `Ctrl K` (`Cmd K` on macOS), press `/` outside a text field, or click the shortcut button in the sidebar header to open the command palette on any signed-in page. Type to filter pages, the `stack@env` pairs you can read, and recent plans and runs, or paste a full plan ID, plan ref, or run ID to jump straight to it. Move with the arrow keys, open with `Enter`, and close with `Esc`. The palette reads from `GET /ui/palette` through your browser session, so it lists only stacks, plans, and runs your `read` grants cover. It lists the stacks the Overview lists, at most 200, plus those of the 30 newest plans and runs. When the Overview cuts its list, the palette ends its stacks with a link to the Stacks page.

Every page footer shows when the page loaded (and its auto-reload interval when active), an expandable **API** section listing the matching `/v1` routes and CLI command, and a **JSON** (`?as=json`) link to the raw document.

| Page | Path | Shows |
| --- | --- | --- |
| Overview | `/ui/` | Environment counts, plans waiting to apply, alerts, active plans, and up to 200 stacks with state |
| Waiting to apply | `/ui/pending` | Default-branch plans waiting to apply, with an environment filter |
| Drift | `/ui/drift` | Drifted stacks and failed drift checks, with an environment filter |
| Stacks | `/ui/stacks` | Searchable list of stacks across environments, with stacks needing action first |
| Stack | `/ui/stack?stack=STACK&env=ENV` | One stack's **Resources** (state index), **Drift**, **Runs**, and **Plans** |
| Resource | `/ui/stack/resource?stack=STACK&env=ENV&address=ADDRESS` | One resource instance's attributes from the newest `http` backend state, masked |
| Runs | `/ui/runs`, `/ui/runs/{id}` | Apply history across environments and per-run masked apply events or diagnostics |
| Plans | `/ui/plans`, `/ui/plans/{id}` | Filterable plan list and masked plan diffs with apply actions |
| Drift check | `/ui/drift/{ref}` | One drift check's timing, commit, outside vs code changes, or failure details |
| Repositories | `/ui/repos`, `/ui/repos/{name}`, `/ui/repos/new` | Registered repositories, poll status, discovered stacks, and the Add repository form |
| Access | `/ui/access`, `/ui/whoami` | Configured grants and teams, and your session details and effective grants |
| Policies | `/ui/policies` | Summary of policy sets, rules, and 7-day hits, a rule table per set with expandable Rego and recent hits, and a Source tab for full `.rego` files |
| Audit | `/ui/audit` | Filterable audit log defaulting to changes only |
| Settings | `/ui/settings` | Browser theme (System, Light, Dark), server health, config summary, and notifier delivery counts |
| Getting started | `/ui/start` | Setup checklist from control plane connection through first apply |

### Overview and Stacks

**Overview** (`/ui/`) has environment filter tabs (**All** plus each environment you can read) and three summary cards: **Applying** (plus planning), **Failed** (runs in the last 24 hours), and **Drifted** (out of checked stacks). Below the cards, **Waiting to apply** lists each stack whose default branch's newest plan has not applied yet: one row per `stack@env` with the plan's status (`planning`, `ready`, or `applying`), its change count and risks, the merge request it came from and who merged it (or who started it), the commit, and a **Review and apply** button on a `ready` plan. A stack drops out of the list once its plan applies, fails, expires, or is refused. A stale plan counts as neither waiting nor expiring: the **Plans** column of Stacks, the live counts, and the **Plan expires soon** alerts leave it out. A plan of an older commit made after it, or another attempt at the same commit that fails before Writ saves a plan, leaves the plan in the list. **Alerts** lists drift, failed drift checks, outside writes, failed runs, expiring plans, and failed repository polls. Code drift from the default branch reads "merged code not applied yet: apply the default branch's plan". A change that only undoes an outside change counts as outside. **Applying now**, **Planning now** (when active), and **Stacks with state** appear below **Alerts**.

**Stacks** (`/ui/stacks`) lists every readable `stack@env` that has state or a live plan, except a stack whose drift checks stopped because no default branch has it (see [Drift](drift.md)), ordered so stacks needing action come first: running work, failed drift checks, waiting plans, drifted stacks, then the rest. Filter by environment tabs (**All** or one environment) and search by stack name.

### Waiting to apply and Drift

Open **Waiting to apply** or **Drift** from the sidebar, command palette, or the Overview's **Waiting to apply** and **Alerts** cards. Both pages let you filter by environment.

**Waiting to apply** lists every default-branch plan you can read that waits for an apply. Open a row to review the plan.

**Drift** puts outside changes and merged code that still needs an apply under **Drifted**. The **Check failed** group shows why each check failed, including when a stack is missing from its repository's default branch. Open a row for the check's details. Writ lists drift alerts for up to 200 stacks with alerts per environment and says when it leaves checks out.

### Stack pages

A stack page (`/ui/stack?stack=STACK&env=ENV`) displays the stack's drift status, resource count, HTTP state version or S3 serial, and last indexed time. **Plan again** plans the stack at the newest commit of its repository's default branch, as you, and opens the new plan. If you lack the `plan` grant on the stack, Writ disables the button and lists any teams with that grant. The same button is on a plan that failed, expired, was superseded, or went stale. If state was written outside Writ or lacks a [secret set](../concepts/glossary.md), the top of the page shows a warning and the exact `writ state adopt` command to run ([Adopt a state](adopt-state.md)).

The stack page has four tabs:

- **Resources:** Managed resources from the [state index](../concepts/glossary.md) (never raw state values). It includes a service category strip, search by address, type, or ID, grouping by **Service**, **Module**, or **Flat**, drift markers, and expandable rows showing `Address`, `Provider`, `ID`, `ARN`, `Identifier`, `Region`, `Namespace`, `Modify index`, and links to the latest drift check. On a stack whose state is on Writ's `http` backend, a row's **Show in state** opens the resource page.
- **Drift:** Latest drift check summary, outside vs code changes, failure details, and up to 20 kept checks linking to `/ui/drift/{ref}`.
- **Runs:** Recent apply runs for the stack.
- **Plans:** Recent plans for the stack, with a link to older plans on `/ui/plans`.

When the stack's default-branch plan waits for its apply, the page shows it above the tabs under **Waiting to apply**, as the Overview does.

A resource page (`/ui/stack/resource?stack=STACK&env=ENV&address=ADDRESS`) shows one resource instance's attributes from the newest state version, as `writ state show` prints them, with a copy button. It needs the same `read` grant as `GET /v1/state/resources`. A value the state marks sensitive and a secret Writ's [mask](../concepts/glossary.md) knows show as `(sensitive value)`.

### Plans


**Plans** (`/ui/plans`) lists every plan newest first across environment tabs (**All** and each environment, with live plan counts on each tab). An environment with no stack, no live plan, and no failed run in the last 24 hours gets no tab of its own: **All** still counts it, and `?env=NAME` still opens it. Filter by stack name (the full name), status, and starter (`person`, `ci`, or `writ`), and page through older plans with cursors. Open **Waiting to apply** from the sidebar to see the plans that wait for an apply.

A plan that a newer plan replaced shows `stale` on its page. The page says what replaced it, for example "A newer plan replaced this one. `9c41f0aa`, a plan of `main` made by alice from the CLI." `writ serve` decides which plan replaces which ([How Writ works](../concepts/how-writ-works.md)); the page reports it.

The **Stale plans** picker hides or shows the stale plans. The **Status: ready** view hides them until you pick **shown**, because a stale plan can no longer apply and buries the plans you can act on. Every other view shows them until you pick **hidden**. The choice is the `hide_stale` query parameter (`true` or `false`). It works with scripts off and stays in every filter, tab, and pagination link. The API and the CLI take it as `hide_stale=true` on `GET /v1/plans` and `writ plans --hide-stale`. Writ hides the stale plans before it cuts a page, so each page stays full. An empty view says when it is empty only because it hides stale plans.

A **plan page** (`/ui/plans/{id}`) renders only the [masked plan](../concepts/glossary.md):

- **Deletes and replacements** appear at the top with the attributes that force replacement and how many of the stack's resources the plan destroys.
- **Possible renames** show a `moved` block when a delete and a create match unambiguously. Add it to the stack's code if you meant to rename the resource, then plan again.
- **Plan progress:** Plan and apply stages. For an eligible default-branch plan, people with an apply grant can choose **Apply this plan**. A policy deny shows the reason and, when allowed, includes **Apply with override**.
- **Metadata:** Plan ID or ref, author and person ID, starter, Git commit/origin, timestamps, teams that can apply, risk classes, policy verdict, and OpenTofu version.
- **Diagnostics and Policy:** Plan diagnostics and Rego policy results (`deny` and `warn` messages).
- **Changes:** Summary tally (`to add`, `to change`, `to destroy`, `to replace`, `to forget`, `to import`, `unchanged`), action and risk filters, and pagination (200 changes per page). Changes group by module and address. Each change shows the block OpenTofu printed for that resource, with every line in the color of its `+`, `-`, `~`, or `-/+` symbol and a copy button.
- **Attributes as a table:** Folded under each change's block. It lists `action_reason`, `forces replace` chips, import IDs, moves, deposed objects, before and after attributes, `(sensitive)` markers, unchanged attributes, and attributes known after apply.
- **Extra sections:** Collapsible **Changed outside OpenTofu** (drift), **Outputs** as OpenTofu printed them with **Outputs as a table** folded under them, **Network** egress table (when `egress_mode` is `report` or `enforce`), and **Plan as text**.
- **Plan as text:** OpenTofu's complete text of the plan, never cut short, followed by the warnings and the policy decision. `writ show ID` prints the same text.

The text is what `tofu show` prints for the plan, after [the mask](../server/secrets.md#opentofus-plan-text) replaced every secret it knows with `(sensitive)`. A set that changes reads as OpenTofu writes it. Here one CIDR moves from the port 443 rule to the port 22 rule of a security group with four rules:

```text
  # aws_security_group.edge will be updated in-place
  ~ resource "aws_security_group" "edge" {
        id                     = "sg-0123456789abcdef0"
      ~ ingress                = [
          - {
              - cidr_blocks      = [
                  - "198.51.100.75/32",
                  - "203.0.113.118/32",
                ]
              - description      = "Allow HTTPS from the deploy hosts"
              - from_port        = 443
              - ipv6_cidr_blocks = []
              - prefix_list_ids  = []
              - protocol         = "tcp"
              - security_groups  = []
              - self             = false
              - to_port          = 443
            },
          - {
              - cidr_blocks      = [
                  - "198.51.100.75/32",
                ]
              - description      = "Allow SSH from the deploy hosts"
              - from_port        = 22
              - ipv6_cidr_blocks = []
              - prefix_list_ids  = []
              - protocol         = "tcp"
              - security_groups  = []
              - self             = false
              - to_port          = 22
            },
          + {
              + cidr_blocks      = [
                  + "198.51.100.75/32",
                  + "203.0.113.118/32",
                ]
              + description      = "Allow SSH from the deploy hosts"
              + from_port        = 22
              + ipv6_cidr_blocks = []
              + prefix_list_ids  = []
              + protocol         = "tcp"
              + security_groups  = []
              + self             = false
              + to_port          = 22
            },
          + {
              + cidr_blocks      = [
                  + "198.51.100.75/32",
                ]
              + description      = "Allow HTTPS from the deploy hosts"
              + from_port        = 443
              + ipv6_cidr_blocks = []
              + prefix_list_ids  = []
              + protocol         = "tcp"
              + security_groups  = []
              + self             = false
              + to_port          = 443
            },
            # (2 unchanged elements hidden)
        ]
        name                   = "edge"
        tags                   = {}
        # (8 unchanged attributes hidden)
    }
```

The change's block on the plan page in `TestTofuPlanOwnText`, 2026-12-10.

Some plans have no OpenTofu text: plans created before Writ kept it, plans whose `tofu show` step failed, and plans whose text the mask withheld. Their page shows a **Raw diff** that Writ builds from the masked plan in the same form, says why, and keeps the attribute tables open. The raw diff shows the first 1 MiB on the page; **Plan as text** has all of it.

### Runs

**Runs** (`/ui/runs`) lists apply runs newest first with an **All** tab across every readable environment (which adds an `Env` column) plus one tab per environment. When opened without `?env=`, it opens on the busiest environment (active applies, then recent failures, then live plans). Each row shows status, run ID, stack, plan ID, actor (with an `override` chip when a person overrides a policy deny), start time, and duration.

A **run page** (`/ui/runs/{id}`) shows progress steps, linked plan and author, actor, override reason if any, start and end times, state version, a **Log** of what OpenTofu did to each resource, masked failure diagnostics, per-resource apply summary (`added`, `changed`, `destroyed`, `imported`) and event table (address, action, outcome, duration), **Network** egress table, **Run as text**, and an **Audit trail** link to `/ui/audit?run=ID`.

A failed run opens with how many resources finished, failed to finish, or never started. Writ explains the cause from the run's masked diagnostics. **Retry** plans the newest commit of the default branch against the current state.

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

**Audit** (`/ui/audit`) lists the newest changes first. When you filter by plan, the log starts with the oldest row. Refusals show a short reason. Expand the row for the full reason if you made the request or have `admin` on every stack the row lists. See [Audit log](audit-log.md#4-read-the-audit-log-in-the-control-ui).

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

Pages work with JavaScript disabled. JavaScript adds local-timezone tooltips, relative timestamps, menu drawer controls, the command palette, and copy buttons. Pages use system fonts, load no external assets, and support light, dark, and system themes.

## Limits

- A run page follows its run's **Log** while the run is applying: new lines appear as OpenTofu starts, completes, or fails each resource, and the page reloads once when the run ends. The log shows only [masked](../concepts/glossary.md) resource addresses, and stays on the page after the run. With scripts off, the page reloads every 5 seconds instead.
- Other pages refresh instead of streaming live events: active plan pages reload every 3 seconds, drift-check pages every 5 seconds, and overview, plans, and stack pages with active work every 30 seconds.
- Overview and Stacks list the first 200 stacks with state (and inspect the newest 200 plans per status and 200 failed runs per environment).

## Next steps

- [Plan and apply](plan-and-apply.md): apply default-branch plans.
- [Audit log](audit-log.md): filter and paginate audit rows from the CLI, UI, and API.
- [Sign in and access](../server/sign-in-and-access.md): configure OIDC `people` issuers and browser sessions.
