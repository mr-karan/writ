export interface PrimaryNavLink {
  label: string;
  href: string;
  exactPath?: string;
  umamiEvent?: string;
  umamiPlace?: string;
}

/** Single ordered primary link list shared by landing, docs, and 404 headers. */
export const primaryNavLinks: readonly PrimaryNavLink[] = [
  {
    label: 'Docs',
    href: '/docs',
    exactPath: '/docs',
    umamiEvent: 'docs-link',
    umamiPlace: 'header',
  },
  {
    label: 'CI setup',
    href: '/docs#set-up-ci',
  },
  {
    label: 'Compare',
    href: '/docs/get-started/compare',
    exactPath: '/docs/get-started/compare',
  },
  {
    label: 'Reference',
    href: '/docs#reference',
  },
];
