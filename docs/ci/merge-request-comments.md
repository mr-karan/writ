# Post plans to merge requests and pull requests

With a write token, Writ posts each plan back to the merge request or pull request it came from. It keeps one comment on each merge request up to date, so the comment is the one place to look: read the plan, merge, see that the default branch's plan is ready to apply, press **Apply**, and see who applied it. Every state ends with the next step. Writ also sets a commit status for each apply.

## Before you begin

- A team's `writ serve` with your repository added at a `gitlab` or `github` forge ([Add a repository](../server/repositories.md)).
- CI that plans merge requests: the GitLab component's `writ-plan` job, which passes `--hint-merge-request`, or a GitHub Actions workflow on `pull_request` ([Set up GitLab CI](gitlab-ci.md), [Set up GitHub Actions](github-actions.md)).
- The control UI turned on, if you want the comment and the status to link to plan and run pages.

## Turn it on

1. Create a write token, separate from the read token:

   | Git host | Token |
   | --- | --- |
   | GitLab | A project or group access token with the `api` scope and at least the Developer role. |
   | GitHub | A fine-grained token with **Commit statuses: write** and **Pull requests: write** on the repositories. |

2. Save it in a file readable only by `writ serve`:

   ```sh
   umask 077
   printf '%s\n' 'YOUR_WRITE_TOKEN' > /etc/writ/gitlab-write.token
   chown writ /etc/writ/gitlab-write.token
   ```

3. Add `write_token_file` to the `forge` block, or to one `repo` block, and restart `writ serve`:

   ```hcl
   forge "gitlab" {
     kind             = "gitlab"
     url              = "https://gitlab.example.com"
     read_token_file  = "/etc/writ/gitlab-read.token"
     write_token_file = "/etc/writ/gitlab-write.token"
   }

   repo {
     name             = "infra"
     forge            = "gitlab"
     project          = "acme/infra"
     # A GitLab project access token works only for its own project.
     write_token_file = "/etc/writ/infra-write.token"
   }
   ```

   A `repo` block's token replaces its forge's for that repository. Writ reads the file for each call, so a rotated token needs no restart. Writ makes no call that writes for a repository when neither its `repo` block nor its `forge` block sets `write_token_file`.

## The comment

Writ finds its comment by the hidden marker `<!-- writ:plans -->` at its start, posted by the write token's own user, and edits it in place. Another user's comment that copies the marker is ignored. For each stack and environment the merge request planned, the comment shows:

- the status of the newest plan, or of its run, and what to do next
- what the plan adds, changes, replaces, destroys, and imports
- up to five resource addresses from the [masked plan](../concepts/glossary.md), with their action
- the policy result (`passed`, `passed with warnings`, or `denied`) when a policy evaluated the plan, and the count of OpenTofu warnings
- a link to the plan's page

A plan replaced by a newer plan of the same stack and environment is left out, and a note counts them. Stack names, environment names, addresses, and the name of whoever applied are put in code spans, so they can't add a link, a mention, or formatting.

After two pushes to merge request 42 and its merge, the comment reads:

```markdown
<!-- writ:plans -->
### Writ plans

**Merged.**

- `app` in `prod`: ready to apply: press Apply on the [plan](http://127.0.0.1:8080/ui/plans/9b37103ffb0766ae7d00f56d50b41b51). Same changes as the plan you reviewed.

#### `app` in `prod`: superseded: a newer plan replaced this one: [plan](http://127.0.0.1:8080/ui/plans/9b37103ffb0766ae7d00f56d50b41b51)

[Plan](http://127.0.0.1:8080/ui/plans/194482b0af83f98b18dd7c28c794b0a5) of `11109cb9`: 1 to add, 0 to change, 1 to replace, 0 to destroy, 0 to import. 1 OpenTofu warning.

- create `random_pet.p`
- replace `module.cert.random_id.i`

_1 stale plan is hidden: a newer plan of its stack replaced it._
```

Output of a test run against the GitLab stand-in, 2026-12-03. The server URL and IDs belong to the test, as in every example below.

### What each state says

| State | The stack's line ends with |
| --- | --- |
| Waiting for approval | `waiting for approval: approve it on the plan's page` |
| Approved | `approved: merge when ready, then apply the default branch's plan` |
| No changes | `no changes: nothing to apply` |
| Replaced by a newer plan | `superseded: a newer plan replaced this one:` and a link to it |
| Replaced by a change of state | `superseded: the stack's state changed after this plan: re-run the writ-plan job on BRANCH` |
| Expired | `expired: plans expire after 24h: re-run the writ-plan job on BRANCH`, with the config's `plan_ttl` |
| Failed, refused, or rejected | `failed: fix the code and push`, or `refused by policy: fix the code and push` when a policy denied it |
| Applied | `applied by NAME at TIME` and a link to the run |
| Apply failed | `apply failed by NAME at TIME: open the run. Fix it in a new merge request, or re-run the default branch's writ-plan job to retry.` |

An expired plan, from a test run that moved its clock a day:

```markdown
#### `app` in `prod`: expired: plans expire after 24h: re-run the writ-plan job on `add-db`
```

A failed plan:

```markdown
#### `app` in `prod`: refused: fix the code and push

[Plan](http://127.0.0.1:8080/ui/plans/CQN3QUEC5ECOHXHDHDGMGPHHFG) of `b54d9238`.
```

### After the merge

The **Merged.** section shows the default branch's plan for each stack. A plan you can apply says so, and says whether it makes the same resource changes, by action and address, as the newest plan of that stack in the merge request:

```markdown
- `app` in `prod`: ready to apply: press Apply on the [plan](http://127.0.0.1:8080/ui/plans/52051b6527635a205739076e4efca0e5). Differs: import 1 (was 0).
```

After the apply:

```markdown
- `app` in `prod`: applied by `gitlab acme/infra #1849290 (bob)` at 2026-12-03 10:37 UTC ([run](http://127.0.0.1:8080/ui/runs/BZ72J5UWGPXU5EDVYTWUCWAVJC))
```

Or, when it failed:

```markdown
- `app` in `prod`: apply failed by `gitlab acme/infra #1849290 (bob)` at 2026-12-03 10:38 UTC: open the [run](http://127.0.0.1:8080/ui/runs/436T6GVTRUNQ3EIXXL5LEBZ4U6). Fix it in a new merge request, or re-run the default branch's writ-plan job to retry.
```

### How Writ finds the merge

When a plan of the default branch's commit ends, Writ asks the Git host which merged merge request or pull request made that commit. That's one call: GitLab's `GET /projects/:id/repository/commits/:sha/merge_requests`, or GitHub's `GET /repos/:owner/:repo/commits/:sha/pulls`. A merge commit, a squash commit, or a fast-forward to the merge request's head all match. The merge request's comment then lists that plan under **Merged.** as ready to apply, and later the run that applied it or failed.

An apply of the merge request's own plan, such as `writ apply --remote --merged`, shows on its stack's line too.

## Commit statuses

Writ sets one commit status for each apply, named `writ/apply: STACK@ENV`, on the commit of the applied plan: the merged commit for the default branch's plan. Plans set no status.

| When | State | Description | Links to |
| --- | --- | --- | --- |
| Applying | pending | `Applying` | The run's page |
| Applied | success | `Applied` | The run's page |
| Apply failed | failed | `Apply failed` | The run's page |

On GitHub these are commit statuses, not check runs, which only a GitHub App can create. GitHub calls the failed state `failure`.

The statuses of two merged commits, from a second run of the same test, as commit, state, context, description, and link:

```
70750f8c pending "writ/apply: app@prod" "Applying" http://127.0.0.1:8080/ui/runs/Y4KPMZ5I64OOZLC76T76U5XYUM
70750f8c success "writ/apply: app@prod" "Applied" http://127.0.0.1:8080/ui/runs/Y4KPMZ5I64OOZLC76T76U5XYUM
32877b09 pending "writ/apply: app@prod" "Applying" http://127.0.0.1:8080/ui/runs/436T6GVTRUNQ3EIXXL5LEBZ4U6
32877b09 failed "writ/apply: app@prod" "Apply failed" http://127.0.0.1:8080/ui/runs/436T6GVTRUNQ3EIXXL5LEBZ4U6
```

## When a write fails

A write never fails a plan or an apply. Each write token has its own queue, so plans and applies never wait on the Git host. A write that fails with a 5xx, a 429, a rate limit, or no answer is tried again after 1s, 4s, 16s, 1m, and 3m. A 4xx such as 403 is not retried. Writ logs each failure, without the token.

The **Settings** page shows each forge with a write token as "posts plans back", with the count sent, the count failed, and the last error. `GET /v1/config` carries the same as each forge's `write_back`.

## Limits

- Writ knows a merge request only from a GitLab merge request pipeline with `--hint-merge-request`, or a GitHub Actions run of a pull request (`refs/pull/N/merge` or `refs/pull/N/head`). A plan from `writ plan --remote` by a person isn't posted to a merge request.
- A comment shows up to 20 stacks, from the newest 100 plans of the merge request and the newest 20 of its merge commit.
- Writ looks for its own comment among the first 2,000 comments of a merge request.
- Each write token queues up to 256 writes. A full queue drops a write, and Settings counts it as failed. Writes still queued when `writ serve` stops are not sent.
- A comment is posted when a plan or a run ends, so a plan that expires shows as expired at the comment's next update.
- Comments and statuses are verified against local GitLab and GitHub stand-ins, not live instances.
