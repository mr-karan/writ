// Landing page data, aligned with docs/contributing/style.md and docs/concepts/glossary.md.

export const stageTabs = [
  {
    id: 'plan',
    label: 'Plan',
    shot: 'plan',
    caption: 'See why OpenTofu would replace a resource before you apply.',
    fullImageContext: 'of the plan',
    alt: 'The ready plan for edge in dev warns that OpenTofu would replace random_pet.rotated. Apply this plan is available.',
  },
  {
    id: 'overview',
    label: 'Overview',
    shot: 'overview',
    caption: 'Find plans waiting for you and check which runs failed.',
    fullImageContext: 'of the overview',
    alt: 'The overview shows a run in progress, a failed run and a plan waiting for review.',
  },
  {
    id: 'drift',
    label: 'Drift',
    shot: 'stack',
    caption: "Separate changes made outside OpenTofu from changes in your code that you haven't applied yet.",
    fullImageContext: 'of the drift check',
    alt: 'The drift check for app in dev found one outside change and five changes the code would make.',
  },
] as const;
