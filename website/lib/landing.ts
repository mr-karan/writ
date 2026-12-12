// Landing page data, aligned with docs/contributing/style.md and docs/concepts/glossary.md.

export const stageTabs = [
  {
    id: 'plan',
    label: 'Plan',
    shot: 'plan',
    alt: 'Writ saved plan view showing a ready default-branch plan with an enabled Apply this plan button and masked resource changes.',
  },
  {
    id: 'overview',
    label: 'Overview',
    shot: 'overview',
    alt: 'Writ control UI overview showing active runs, failed runs, drifted stacks, and stacks with state.',
  },
  {
    id: 'drift',
    label: 'Drift',
    shot: 'stack',
    alt: 'Writ stack drift view separating outside infrastructure changes from pending code changes.',
  },
] as const;

export const builtIn = [
  { icon: 'drift', text: 'Scheduled drift checks', href: '/docs/use/drift' },
  { icon: 'policy', text: 'OPA Rego policy', href: '/docs/policies/write-a-policy' },
  { icon: 'audit', text: 'Audit log', href: '/docs/use/audit-log' },
  { icon: 'state', text: 'Encrypted state backend', href: '/docs/use/migrate-state' },
] as const;

export const setupCommands = `curl -fsSL https://writ.mrkaran.dev/install.sh | sh
export PATH="$HOME/.local/bin:$PATH"
writ serve --dev`;
