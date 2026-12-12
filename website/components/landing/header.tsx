import Link from 'next/link';
import landing from '@/content/landing.json';
import { Wordmark } from '@/components/wordmark';
import { site } from '@/lib/site';

export function Header() {
  return (
    <header className="nav-bar">
      <div className="wrap nav-inner">
        <div className="nav-brand">
          <Link href="/" aria-label="Writ, home" className="brand">
            <Wordmark />
          </Link>
          <a
            href={`${site.repo}/releases/tag/${landing.version}`}
            className="ver-badge"
            aria-label={`Latest release ${landing.version}`}
          >
            {landing.version}
          </a>
        </div>

        <nav aria-label="Primary" className="nav-links">
          <Link href="/docs" data-umami-event="docs-link" data-umami-event-place="header">
            Docs
          </Link>
          <Link href="/docs/get-started/compare">Compare</Link>
          <a href={site.repo} data-umami-event="github-link" data-umami-event-place="header">
            GitHub
          </a>
        </nav>
      </div>
    </header>
  );
}
