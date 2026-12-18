# Post plans to merge requests and pull requests

With a write token, Writ posts one plan comment per reviewed commit, a post-merge comment with apply results, `writ/apply: STACK@ENV` commit statuses, and optional [labels](#labels).

## Before you begin

- Repository registered at a `gitlab` or `github` forge ([Add a repository](../server/repositories.md)).
- CI planning merge or pull requests (`writ-plan` with `--hint-merge-request`, or GitHub Actions on `pull_request`; [GitLab CI](gitlab-ci.md), [GitHub Actions](github-actions.md)).
- Control UI enabled for links to plan and run pages.

## Turn it on

1. Create a write token separate from your read token:

   | Git host | Token |
   | --- | --- |
   | GitLab | Project or group access token (`api` scope, Developer role or higher). |
   | GitHub | Fine-grained token (**Commit statuses: write**, **Pull requests: write**). |

2. Save it readable only by `writ serve`:

   ```sh
   umask 077
   printf '%s\n' 'YOUR_WRITE_TOKEN' > /etc/writ/gitlab-write.token
   chown writ /etc/writ/gitlab-write.token
   ```

3. Add `write_token_file` to `forge` or `repo` and restart `writ serve`:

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

A `repo` token overrides its `forge` token. Writ reads the file on each call, so token rotation needs no restart.

## The comment

Writ posts one comment per commit (matched by a hidden full-SHA marker) and updates it as plans finish. Each stack entry shows status, next action, change counts (add, change, replace, destroy, import, and forget when the plan forgets anything), up to 5 [masked plan](../concepts/glossary.md) addresses, policy verdict (`passed`, `passed with warnings`, or `denied`), OpenTofu warning count, and a plan link. Names and addresses are wrapped in code spans. When the control UI is enabled, every comment ends with a link to `/ui/repos/{name}/merge-requests/{number}` (**All plans of this merge request** on GitLab, **All plans of this pull request** on GitHub), kept intact even if the comment is cut to fit the Git host's byte limit.

Stacks whose plans change nothing share one line, each with a link to its plan. A job that plans every stack using a changed module often finds most of them unchanged. A plan with a policy warning, or planned with `--skip-merge-gate`, keeps its own entry.

| State | Comment ends with |
| --- | --- |
| Preview | Review and merge on the Git host. Follow the post-merge Writ comment. |
| No changes | `No changes in N stacks:` and the stacks |
| Superseded (newer plan) | `superseded: a newer plan replaced this one:` and link |
| Superseded (state changed) | `superseded: the stack's state changed after this plan: re-run the writ-plan job on BRANCH` |
| Expired | `expired: plans expire after 24h: re-run the writ-plan job on BRANCH` (uses `plan_ttl`) |
| Failed or refused | `This plan failed.` or `OpenTofu couldn't complete this plan.`, the first error, and a warning when a merge request plan ran without the environment's `provider_env`; `A policy denies this apply.` when a policy refused it |
| Applied | `applied by NAME at TIME` and run link |
| Apply failed | Open the run for the cause; choose **Retry** on transient failures |

### After the merge

When a default-branch plan finishes, Writ looks up the merged request (`GET /projects/:id/repository/commits/:sha/merge_requests` on GitLab; `GET /repos/:owner/:repo/commits/:sha/pulls` on GitHub), matching merge, squash, and fast-forward commits. The **Merged.** comment compares addresses and actions with the reviewed plan, links the plan to apply (**Plan again** if expired), and links the run afterward.

## Commit statuses

Writ sets `writ/apply: STACK@ENV` on the applied commit (`pending`/`Applying`, `success`/`Applied`, `failed`/`Apply failed`). Plans set no status. On GitHub, Writ sets commit statuses (not check runs) and reports failures as `failure`.

## Labels

Set `merge_request_labels = true` in a `forge` block to label merge and pull requests by plan outcome:

```hcl
forge "github" {
  kind                 = "github"
  read_token_file      = "/etc/writ/github-read.token"
  write_token_file     = "/etc/writ/github-write.token"
  merge_request_labels = true
}
```

Once a commit's plans finish, Writ syncs these labels from the newest plan per stack and environment:

| Label | When | Color |
| --- | --- | --- |
| `writ: no-changes` | Every stack changes nothing. | `#0e8a16` |
| `writ: changes` | Creates, updates, or replaces a resource. | `#1d76db` |
| `writ: import` | Imports a resource. | `#5319e7` |
| `writ: destroy` | Deletes or replaces a resource. | `#d93f0b` |
| `writ: forget` | Removes a resource from state without destroying it. | `#006b75` |
| `writ: data-loss` | Plan has the `data-loss` [risk class](../concepts/glossary.md). | `#b60205` |
| `writ: policy-denied` | Policy denies a plan (overridable or not). | `#fbca04` |
| `writ: plan-failed` | Plan failed or OpenTofu refused it. | `#6a737d` |

- Writ manages only `writ: ` labels (leaving `writ-merge-anyway` and your own labels alone), and leaves them unchanged after merge.
- Missing labels are created automatically with the colors above (reusing matching GitLab group labels), and you can customize them afterward.
- GitLab needs no extra scope; GitHub uses the issues API (**Pull requests: write** or **Issues: write**). `GET /v1/config` exposes `merge_request_labels`.

## When a write fails

Write failures never block or fail a plan or apply. Each write token uses an async 256-write queue retrying `5xx`, `429`, rate limits, and network errors at 1s, 4s, 16s, 1m, and 3m (`4xx` like `403` fails immediately).

Check **Settings** (`posts plans back`) or `GET /v1/config` (`write_back`) for sent/failed counts and the last error (label errors log under `labels`).

## Limits

- Only CI runs with `--hint-merge-request` (GitLab) or `refs/pull/N/{merge,head}` (GitHub) post comments; manual `writ plan --remote` runs don't.
- Comments show up to 20 stacks and update when plans or runs end (expired plans update on the next event).
- Reads up to 100 reviewed-commit plans, 20 merged plans, the first 2,000 comments, and 1,000 GitHub labels.
- Queues cap at 256 writes per token; overflow or shutdown drops queued writes.
- Verified against local GitLab and GitHub stand-ins, not live instances.
