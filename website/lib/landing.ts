// Landing page copy, kept deliberately sparse so visuals lead every section.
// Code blocks and terminal outputs come from content/landing.json (generated
// from the README and docs by scripts/gen-content.ts).

export const hero = {
  title: 'The self-hosted control plane for OpenTofu',
  subhead: 'Writ plans every commit, checks policy, waits for a teammate to approve, and applies exactly that plan.',
  tabs: [
    {
      id: 'overview',
      label: 'Overview',
      alt: 'Writ control UI overview showing pending approvals, active applies, failed runs, drift alerts, and stacks with state.',
    },
    {
      id: 'plan',
      label: 'Plan',
      alt: 'Writ control UI plan review showing Plan, Approve, and Apply stations, Approve this plan button, and masked diffs.',
    },
    {
      id: 'stack',
      label: 'Drift',
      alt: 'Writ control UI stack Drift view separating changes outside OpenTofu from code changes.',
    },
  ],
} as const;

export const workflow = {
  title: 'From pull request to apply',
  link: { text: 'How it works', href: '/docs/concepts/how-writ-works' },
  stages: [
    { id: 'push', label: 'Pull request', zone: 'ci' },
    { id: 'plan', label: 'Plan', zone: 'server' },
    { id: 'policy', label: 'Policy', zone: 'server' },
    { id: 'approve', label: 'Approve', zone: 'server' },
    { id: 'apply', label: 'Apply', zone: 'server' },
    { id: 'audit', label: 'Audit', zone: 'server' },
  ],
  ciLabel: 'GitHub Actions or GitLab CI · OIDC',
  serverLabel: 'writ serve, on your server',
  diagramAlt: 'Pipeline from a pull request in GitHub Actions or GitLab CI, using OIDC only, to Plan, Policy, Approve, Apply, and Audit inside writ serve on your server.',
} as const;

export const film = {
  title: 'Writ in 60 seconds',
  label: 'A 60-second animated story: an infra engineer explains how Writ plans each change, checks it against Rego rules, gets a teammate to approve it, and applies exactly that plan. Captions are in the video.',
} as const;

export const showcase = {
  review: {
    title: 'Approve the plan you read',
    link: { text: 'Plan and apply', href: '/docs/use/plan-and-apply' },
    alt: 'A plan in the Writ control UI at Plan made, Approve 0 of 1, Apply. It needs 1 approval from someone other than its author. Buttons: Approve this plan, Reject this plan, and the writ apply --remote command.',
  },
  policy: {
    title: 'Block unsafe plans with Rego',
    link: { text: 'Policy cookbook', href: '/docs/policies/cookbook' },
    denyTitle: 'writ plan --remote (exit 1)',
  },
  drift: {
    title: 'See what changed outside OpenTofu',
    link: { text: 'Drift checks', href: '/docs/use/drift' },
    alt: 'A stack drift table in the Writ control UI separating changes outside OpenTofu from code changes.',
  },
  agents: {
    title: 'Let coding agents plan, not apply',
    link: { text: 'Use Writ with a coding agent', href: '/docs/agents/agents' },
    addTitle: 'Add writ mcp to Claude Code',
    toolsLabel: 'Tools in writ mcp. None of them approves or applies.',
  },
} as const;

export const features = {
  title: 'Also in Writ',
  items: [
    { title: 'Isolated runs', text: 'Each OpenTofu run gets its own Linux namespaces and an egress allow-list.', href: '/docs/server/run-isolation' },
    { title: 'Secrets masked', text: 'One mask covers plans, run logs, the state index, and the API.', href: '/docs/server/secrets' },
    { title: 'AWS roles per stack', text: 'Plans use a read-only role. Approved applies use the apply role.', href: '/docs/server/aws-credentials' },
    { title: 'GitHub and GitLab', text: 'Plan every pull request. writ ci writes the workflow.', href: '/docs/ci/github-actions' },
    { title: 'State in Postgres or S3', text: 'A sealed, versioned state backend, or your existing S3 bucket.', href: '/docs/use/adopt-state' },
    { title: 'Slack and webhooks', text: 'Alerts for drift, failed runs, and plans waiting for approval.', href: '/docs/ci/notifications' },
    { title: 'Audit log', text: 'Every request is written to your database before Writ answers.', href: '/docs/use/audit-log' },
    { title: 'Bulk import', text: 'writ import bulk writes import blocks for existing resources.', href: '/docs/use/import' },
  ],
} as const;

export const tryIt = {
  title: 'Try it on your laptop',
  text: 'No cloud account needed.',
  primaryCta: { text: 'Quick start', href: '/docs/get-started/quick-start' },
  secondaryLink: { text: 'GitHub Actions guide', href: '/docs/ci/github-actions' },
  limit: 'Linux and OpenTofu 1.13.9 only.',
  limitLink: { text: 'Limits', href: '/docs/get-started/limits' },
} as const;
