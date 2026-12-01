// Landing page copy, kept deliberately sparse so visuals lead every section.
// Code blocks and terminal outputs come from content/landing.json (generated
// from the README and docs by scripts/gen-content.ts).

export const hero = {
  title: 'The self-hosted control plane for OpenTofu',
  subhead: 'CI sends a commit with no cloud credentials. Writ plans, checks policy, waits for approval, and applies.',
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
      id: 'resources',
      label: 'Resources',
      alt: 'Writ control UI stack Resources view grouping 63 resources by Networking, IAM, Compute, Nomad, Storage, and DNS.',
    },
    {
      id: 'stack',
      label: 'Drift',
      alt: 'Writ control UI stack Drift view separating outside cloud edits from unapplied code changes.',
    },
    {
      id: 'runs',
      label: 'Runs',
      alt: 'Writ control UI Runs list showing applying, applied, and failed runs linked to plans and actors.',
    },
  ],
} as const;

export const workflow = {
  title: 'Keep cloud keys off CI',
  link: { text: 'How it works', href: '/docs/concepts/how-writ-works' },
  stages: [
    { id: 'push', label: 'Pull request', zone: 'ci' },
    { id: 'plan', label: 'Plan', zone: 'server' },
    { id: 'policy', label: 'Policy', zone: 'server' },
    { id: 'approve', label: 'Approve', zone: 'server' },
    { id: 'apply', label: 'Apply', zone: 'server' },
    { id: 'audit', label: 'Audit', zone: 'server' },
  ],
  ciLabel: 'GitHub Actions · OIDC',
  ciAlt: 'Also GitLab CI',
  serverLabel: 'writ serve · cloud roles & state keys',
  diagramAlt: 'Pipeline from Pull request in GitHub Actions (or GitLab CI) using OIDC only to Plan, Policy, Approve, Apply, and Audit inside writ serve on your server.',
} as const;

export const features = {
  title: 'What ships in one binary',
  items: [
    {
      id: 'keys',
      title: 'No CI cloud keys',
      text: 'Separate plan and apply roles, or secret files for other providers.',
    },
    {
      id: 'policy',
      title: 'OPA Rego policy',
      text: 'Blocks unsafe plans before approval and apply.',
    },
    {
      id: 'secrets',
      title: 'Masked secrets',
      text: 'Strips secrets from plans, logs, and state index.',
    },
    {
      id: 'drift',
      title: 'Scheduled drift checks',
      text: 'Flags outside cloud edits via Slack or webhooks.',
    },
    {
      id: 'sandbox',
      title: 'Sandboxed Linux runs',
      text: 'Isolates runs from server keys and database, with an opt-in egress proxy.',
    },
    {
      id: 'mcp',
      title: 'MCP for agents',
      text: 'Plans commits and returns masked output, with no cloud keys.',
    },
  ],
} as const;

export const showcase = {
  review: {
    title: 'Secrets stay masked in every plan',
    text: 'Reviewers approve a plan by ID, and apply runs that exact plan.',
    link: { text: 'Approvals', href: '/docs/use/plan-and-apply' },
    alt: 'A replaced resource in the Writ control UI whose keepers show {"secret":"(sensitive)"} before and after.',
  },
  policy: {
    title: 'Block unsafe plans with Rego',
    text: "Test rules with conftest; mandatory denials can't be overridden.",
    link: { text: 'Policy cookbook', href: '/docs/policies/cookbook' },
    regoTitle: 'examples/policy/tls.rego',
    denyTitle: 'writ plan --remote (exit 1)',
  },
  drift: {
    title: 'Catch drift and trace every change',
    links: [
      { text: 'Drift checks', href: '/docs/use/drift' },
      { text: 'Security model', href: '/docs/concepts/security-model' },
    ],
    alt: 'A stack drift table in the Writ control UI separating changes outside OpenTofu from code changes.',
  },
} as const;

export const tryIt = {
  title: 'Try locally or connect GitHub Actions',
  text: 'Start one Go binary on loopback with SQLite and no cloud account.',
  primaryCta: { text: 'Quick start', href: '/docs/get-started/quick-start' },
  secondaryLink: { text: 'GitHub Actions guide', href: '/docs/ci/github-actions' },
  limit: 'Linux and OpenTofu 1.13.9 only. GitHub (read token) and GitLab.',
  limitLink: { text: 'Limits', href: '/docs/get-started/limits' },
  tabs: {
    github: 'GitHub Actions',
    local: 'Local --dev',
  },
} as const;
