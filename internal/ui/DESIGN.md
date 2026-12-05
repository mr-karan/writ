# Control UI design

## Direction

Teams scan the control UI to find work that needs attention. Put the decision
before the detail. On a plan page, establish what the plan is, where it stands,
and what someone can do next before showing the changes.

Keep the page quiet enough to scan every day. Use neutral surfaces and reserve
color for statuses and changes. Give each status a readable label so the reader
can understand it without the color.

## The frame

The sidebar helps readers move between kinds of work. The breadcrumb helps
them move up from a plan or a run without losing the stack and environment.
Keep the website's blueprint styling on the website.

Use notes when a reader needs to understand a problem or take action. A reader
uses the overview to decide whether anything needs their attention. An
unqualified all-clear can hide a plan about to expire.

## Seeing every page

Review both themes at desktop and phone widths with the loopback pages in
[showcase_test.go](showcase_test.go). Look at how the page reads when work is
underway, when a decision is due, and when the page is empty.

Run `go test ./internal/ui/ -count=1` for the page, render, and stylesheet checks.
