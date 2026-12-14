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
            Writ ships as a single Go binary under{' '}
            <a className="inline-link" href={repoUrl('LICENSE')}>
              Apache 2.0
            </a>
            , so a team server only needs Linux, Postgres, and OpenTofu 1.13.9. There&apos;s no SaaS tier or
            per-resource metering, which also means you handle your own backups and upgrades.
          </p>
          <p>
            Everything is built into that one binary, including scheduled drift checks, a synchronous{' '}
            <Link className="inline-link" href="/docs/use/audit-log">
              audit log
            </Link>
            , and either{' '}
            <Link className="inline-link" href="/docs/use/migrate-state">
              encrypted state in Writ
            </Link>{' '}
            or your{' '}
            <Link className="inline-link" href="/docs/server/aws-credentials#s3-backend-rules">
              existing S3 buckets
            </Link>
            . If you&apos;re deploying for a team, read the{' '}
            <Link className="inline-link" href="/docs/concepts/security-model">
              security model
            </Link>{' '}
            first.
          </p>
        </div>
      </div>
    </section>
  );
}
