// Landing page copy, kept deliberately sparse so visuals lead every section.
// Code blocks and terminal outputs come from content/landing.json (generated
// from the README and docs by scripts/gen-content.ts).

export const hero = {
  title: 'The self-hosted control plane for OpenTofu',
  subhead: 'Review changes on your Git host. After merge, apply the exact saved default-branch plan in Writ.',
} as const;

export const workflow = {
  title: 'From pull request to apply',
  link: { text: 'How it works', href: '/docs/concepts/how-writ-works' },
  stages: [
    { id: 'push', label: 'Preview and merge', zone: 'ci' },
    { id: 'plan', label: 'Plan default branch', zone: 'server' },
    { id: 'policy', label: 'Policy', zone: 'server' },
    { id: 'apply', label: 'Apply saved plan', zone: 'server' },
    { id: 'audit', label: 'Audit', zone: 'server' },
  ],
  ciLabel: 'GitHub Actions or GitLab CI · OIDC',
  serverLabel: 'writ serve, on your server',
  diagramAlt: 'CI previews a pull request. After review and merge on the Git host, Writ plans the default branch and checks policy. A person applies the saved plan. Writ records the run in its audit log.',
} as const;

export const showcase = {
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
    toolsLabel: 'Tools in writ mcp. None of them applies.',
  },
} as const;

export const features = {
  title: 'Also in Writ',
  items: [
    { title: 'Isolated runs', text: 'Each OpenTofu run gets its own Linux namespaces and an egress allow-list.', href: '/docs/server/run-isolation' },
    { title: 'Secrets masked', text: 'One mask covers plans, run logs, the state index, and the API.', href: '/docs/server/secrets' },
    { title: 'AWS roles per stack', text: 'Plans use a read-only role. Applies use the apply role.', href: '/docs/server/aws-credentials' },
    { title: 'GitHub and GitLab', text: 'Plan every pull request. writ ci writes the workflow.', href: '/docs/ci/github-actions' },
    { title: 'State in Postgres or S3', text: 'A sealed, versioned state backend, or your existing S3 bucket.', href: '/docs/use/adopt-state' },
    { title: 'Slack and webhooks', text: 'Alerts for drift, failed runs, and plans ready to apply.', href: '/docs/ci/notifications' },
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
