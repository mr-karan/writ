// Facts about the project that the site repeats in more than one place.
export const site = {
  name: 'Writ',
  url: 'https://writ.mrkaran.dev',
  tagline: 'Self-hosted control plane for OpenTofu',
  description:
    'Writ runs OpenTofu on your server. CI needs no cloud credentials. After merge, a teammate signs in to apply the new plan.',
  ogSummary:
    'CI can request a plan without cloud credentials. After merge, a teammate signs in to apply a new plan.',
  // The module path in go.mod. Change it here if the repository is published elsewhere.
  repo: 'https://github.com/mr-karan/writ',
  branch: 'main',
  version: 'v0.2.2',
} as const;

/** The URL of a file or directory in the repository, from a path relative to its root. */
export function repoUrl(path: string): string {
  const kind = path.endsWith('/') ? 'tree' : 'blob';
  return `${site.repo}/${kind}/${site.branch}/${path.replace(/\/$/, '')}`;
}

/** Canonical URL for a site path (with trailing slash to match Next.js static export). */
export function canonicalUrl(path: string): string {
  if (path === '' || path === '/') return `${site.url}/`;
  const clean = path.replace(/^\/+|\/+$/g, '');
  return `${site.url}/${clean}/`;
}
