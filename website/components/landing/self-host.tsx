import Link from 'next/link';
import { repoUrl } from '@/lib/site';

export function SelfHost() {
  return (
    <section className="sec wrap" aria-labelledby="h-host">
      <div className="host-grid">
        <div className="host-left">
          <h2 id="h-host">Host Writ on Linux</h2>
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
            Writ ships as one Go binary under{' '}
            <a className="inline-link" href={repoUrl('LICENSE')}>
              Apache 2.0
            </a>
            . A team server needs Linux, Postgres, and OpenTofu 1.13.9. You handle backups and upgrades.
          </p>
          <p>
            Every build includes{' '}
            <Link className="inline-link" href="/docs/use/migrate-state">
              encrypted state in Writ
            </Link>{' '}
            or{' '}
            <Link className="inline-link" href="/docs/server/aws-credentials#s3-backend-rules">
              existing S3 state
            </Link>
            , scheduled drift checks, and a synchronous{' '}
            <Link className="inline-link" href="/docs/use/audit-log">
              audit log
            </Link>
            . Writ doesn&apos;t meter users, runs, or resources. Read the{' '}
            <Link className="inline-link" href="/docs/concepts/security-model">
              security model
            </Link>{' '}
            before deploying.
          </p>
        </div>
      </div>
    </section>
  );
}
