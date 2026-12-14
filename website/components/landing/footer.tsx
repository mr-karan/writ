import Link from 'next/link';
import { Wordmark } from '@/components/wordmark';
import landing from '@/content/landing.json';
import { site } from '@/lib/site';
import { FooterTheme } from './footer-theme';

export function Footer() {
  return (
    <footer className="foot-band">
      <div className="wrap foot-grid">
        <div className="foot-brand">
          <Link href="/" aria-label="Writ home" className="brand">
            <Wordmark />
          </Link>
          <FooterTheme />
        </div>

        <nav className="foot-cols" aria-label="Footer">
          <div className="foot-col">
            <h3>Learn</h3>
            <Link href="/docs">All guides</Link>
            <Link
              href="/docs/get-started/quick-start"
              data-umami-event="quick-start-link"
              data-umami-event-place="footer"
            >
              Quick start
            </Link>
            <Link href="/docs/server/migrate-from-terraform">Migrate from Terraform</Link>
            <Link href="/docs/get-started/compare">Compare Writ</Link>
            <Link href="/docs/concepts/security-model">Security model</Link>
          </div>

          <div className="foot-col">
            <h3>Connect CI</h3>
            <Link href="/docs/ci/github-actions">GitHub Actions</Link>
            <Link href="/docs/ci/gitlab-ci">GitLab CI</Link>
            <Link href="/docs/ci/merge-request-comments">Plan comments</Link>
            <Link href="/docs/ci/notifications">Notifications</Link>
          </div>

          <div className="foot-col">
            <h3>Reference</h3>
            <Link href="/docs/cli/commands">Commands</Link>
            <Link href="/docs/server/config">Server config</Link>
            <Link href="/docs/server/api">API</Link>
            <Link href="/docs/cli/json-output">JSON output</Link>
          </div>

          <div className="foot-col">
            <h3>Project</h3>
            <a href={site.repo} data-umami-event="github-link" data-umami-event-place="footer">
              GitHub
            </a>
            <a href={`${site.repo}/releases/tag/${landing.version}`}>Release {landing.version}</a>
            <a href={`${site.repo}/discussions`}>Discussions</a>
            <a href="/llms.txt">llms.txt</a>
          </div>
        </nav>
      </div>
    </footer>
  );
}
