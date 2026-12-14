import Link from 'next/link';
import { repoUrl } from '@/lib/site';

export function SelfHost() {
  return (
    <section className="sec wrap host-band" aria-labelledby="h-host">
      <div className="host-grid">
        <div className="host-left">
          <h2 id="h-host">Run Writ for your team</h2>
          <div className="host-actions">
            <Link className="btn btn-primary" href="/docs/server/deploy">
              Deploy a server
            </Link>
            <Link className="text-link" href="/docs/get-started/limits">
              Check platforms and limits
            </Link>
          </div>
        </div>
        <div className="host-right">
          <p>
            Writ is open source under{' '}
            <a className="inline-link" href={repoUrl('LICENSE')}>
              Apache 2.0
            </a>
            . Run one Go binary on Linux with Postgres and OpenTofu 1.13.9. You handle backups and upgrades.
          </p>
          <p>
            Every feature is in the open-source binary, with no paid tier or usage pricing. Read the{' '}
            <Link className="inline-link" href="/docs/concepts/security-model">
              security model
            </Link>{' '}
            and{' '}
            <Link className="inline-link" href="/docs/server/run-isolation">
              run isolation
            </Link>{' '}
            guides before deploying.
          </p>
        </div>
      </div>
    </section>
  );
}
