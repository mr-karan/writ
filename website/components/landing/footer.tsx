import Link from 'next/link';
import { Wordmark } from '@/components/wordmark';
import { site } from '@/lib/site';

export function Footer() {
  return (
    <footer className="foot-band">
      <div className="wrap foot">
        <div className="foot-left">
          <Link href="/" aria-label="Writ, home" className="brand">
            <Wordmark />
          </Link>
          <p>Apache 2.0 license.</p>
        </div>
        <nav aria-label="Footer">
          <Link href="/docs">Docs</Link>
          <Link href="/docs/get-started/quick-start">Quick start</Link>
          <Link href="/docs/concepts/security-model">Security model</Link>
          <Link href="/docs/get-started/compare">Comparison</Link>
          <Link href="/docs/get-started/limits">Limits</Link>
          <a href={site.repo}>GitHub</a>
        </nav>
      </div>
    </footer>
  );
}
