# Post plans to merge requests and pull requests

With a write token, Writ posts one plan comment per reviewed commit on a merge request or pull request. After merge, Writ posts a comment with the default branch's plans and updates it with the apply results. Writ also sets a commit status for each apply and, if you turn them on, [labels](#labels) that sum up the plans.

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

   A `repo` block's token replaces its `forge` block's token for that repository. Writ reads the file for each call, so a rotated token needs no restart. When neither the `repo` block nor its `forge` block sets `write_token_file`, Writ makes no write calls for that repository.

## The comment

A new commit gets a new plan comment. When more plans finish for the same commit, Writ updates that commit's comment. Writ uses a hidden marker with the full commit SHA to find the write token user's comment. For each stack and environment planned at the commit, the comment shows:

- the status of the newest plan, or of its run, and what to do next
- what the plan adds, changes, replaces, destroys, and imports
- up to five resource addresses from the [masked plan](../concepts/glossary.md), with their action
- the policy result (`passed`, `passed with warnings`, or `denied`) when a policy evaluated the plan, and the count of OpenTofu warnings
- a link to the plan's page

If the same commit has several plans for a stack and environment, the comment shows the newest one and counts the older plans. Writ puts stack names, environment names, addresses, and the name of whoever applied in code spans so they can't add links, mentions, or formatting.

### What each state says

| State | The stack's line ends with |
| --- | --- |
| Preview | Review and merge on the Git host. Follow the post-merge Writ comment. |
| No changes | `no changes: nothing to apply` |
| Replaced by a newer plan | `superseded: a newer plan replaced this one:` and a link to it |
| Replaced by a change of state | `superseded: the stack's state changed after this plan: re-run the writ-plan job on BRANCH` |
| Expired | `expired: plans expire after 24h: re-run the writ-plan job on BRANCH`, with the config's `plan_ttl` |
| Failed or refused | `failed: fix the code and push`, or `refused by policy: fix the code and push` when a policy denied it |
| Applied | `applied by NAME at TIME` and a link to the run |
| Apply failed | Open the run for the cause. For a transient failure, choose **Retry** to create a new plan. |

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

The **Merged.** comment links the default branch's plan for each stack. Read that plan and choose **Apply this plan**. If the apply window is closed, reload the plan after the window opens. If the plan expires, choose **Plan again** to plan the default branch's newest commit.

The comment compares resource addresses and actions with the reviewed plan. Open the merged plan for the attribute changes. The comment links to the run once the apply finishes.

### How Writ finds the merge

When a default-branch plan finishes, Writ asks the Git host which merged merge request or pull request created that commit. That's one call: GitLab's `GET /projects/:id/repository/commits/:sha/merge_requests`, or GitHub's `GET /repos/:owner/:repo/commits/:sha/pulls`. A merge commit, a squash commit, or a fast-forward to the merge request's head all match. The merge request's comment then lists that plan under **Merged.** with the next action and, after the apply, a link to the run.

## Commit statuses

Writ sets one commit status for each apply, named `writ/apply: STACK@ENV`, on the applied plan's commit (the merged commit for a default-branch plan). Plans set no status.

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

## Labels

With `merge_request_labels = true` in the `forge` block, Writ also labels each merge request or pull request with what its plans do. Reviewers and label filters see a plan's kind and risk without opening the comment.

```hcl
forge "github" {
  kind                 = "github"
  read_token_file      = "/etc/writ/github-read.token"
  write_token_file     = "/etc/writ/github-write.token"
  merge_request_labels = true
}
```

When a plan of a merge request ends, Writ reads the plans of the commit it planned last for that merge request. It takes the newest plan of each stack and environment and sets a label for each of these that holds for at least one of them:

| Label | When | Color |
| --- | --- | --- |
| `writ: no-changes` | Every stack's plan changes nothing. | `#0e8a16` |
| `writ: changes` | A plan creates, updates, or replaces a resource. | `#1d76db` |
| `writ: import` | A plan imports a resource. | `#5319e7` |
| `writ: destroy` | A plan deletes or replaces a resource. A replace destroys the old object. | `#d93f0b` |
| `writ: forget` | A plan removes a resource from state and leaves its object, as `removed { lifecycle { destroy = false } }` does. | `#006b75` |
| `writ: data-loss` | A plan has the `data-loss` [risk class](../concepts/glossary.md). | `#b60205` |
| `writ: policy-denied` | A policy denies a plan, whether or not the deny can be overridden. | `#fbca04` |
| `writ: plan-failed` | A stack's plan failed, or OpenTofu refused it. | `#6a737d` |

Writ adds the labels that hold and removes its own labels that no longer do. It only changes labels that start with `writ: `, so `writ-merge-anyway` and your own labels stay. While a plan of that commit for the merge request is still planning, Writ leaves the labels as they are until the plan ends. A stack whose CI job hasn't sent its plan yet doesn't count until the plan arrives. A plan of the merged commit doesn't change them.

Before it adds a label the project or repository doesn't have, Writ creates it with the color above and a short description. On GitLab, a group label of the same name counts as one the project has. Writ finds a label by its name, so you can change its color or description afterward.

Labels need no other token scope on GitLab: the `api` scope and the Developer role cover them. On GitHub, Writ reads, creates, adds, and removes labels through the issues API, which takes **Pull requests: write** or **Issues: write**.

A label write that fails doesn't fail the plan or the comment. Writ retries it like any other write, as [When a write fails](#when-a-write-fails) describes, and Settings records it with the event `labels`.

`GET /v1/config` shows each forge's setting as its `merge_request_labels`.

## When a write fails

A write never fails a plan or an apply. Each write token has its own queue, so plans and applies never wait on the Git host. A write that fails with a 5xx, a 429, a rate limit, or no answer retries after 1s, 4s, 16s, 1m, and 3m. A 4xx such as 403 isn't retried. Writ logs each failure, without the token.

The **Settings** page shows each forge with a write token as "posts plans back", with the count sent, the count failed, and the last error. `GET /v1/config` carries the same as each forge's `write_back`.

## Limits

- Writ knows a merge request only from a GitLab merge request pipeline with `--hint-merge-request`, or a GitHub Actions run of a pull request (`refs/pull/N/merge` or `refs/pull/N/head`). A plan from `writ plan --remote` by a person isn't posted to a merge request.
- A comment shows up to 20 stacks. Writ reads up to 100 plans of the reviewed commit or 20 plans linked to the merge for the post-merge comment.
- Writ looks for its own comment among the first 2,000 comments of a merge request.
- Each write token queues up to 256 writes. A full queue drops a write, and Settings counts it as failed. Writes still queued when `writ serve` stops aren't sent.
- Writ posts or updates a comment when a plan or run ends. A plan that expires shows as expired on the next update.
- Writ reads up to 1,000 labels of a GitHub pull request when it sets its own.
- Comments, statuses, and labels are verified against local GitLab and GitHub stand-ins, not live instances.
