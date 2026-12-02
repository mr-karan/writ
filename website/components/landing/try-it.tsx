import Link from 'next/link';
import landing from '@/content/landing.json';
import { Transcript } from '@/lib/code';
import { tryIt } from '@/lib/landing';
import { CopyButton } from './copy-button';
import { Limit } from './limit';
import { Term } from './term';

export function TryIt() {
  const localCommands = [...landing.build.split('\n'), 'writ serve --dev'];

  return (
    <section id="try" className="sec sec-try" aria-labelledby="h-try">
      <div className="wrap">
        <div className="try-band">
          <div className="try-copy">
            <h2 id="h-try">{tryIt.title}</h2>
            <p>{tryIt.text}</p>
            <div className="try-actions">
              <Link className="btn btn-primary" href={tryIt.primaryCta.href}>
                {tryIt.primaryCta.text}
              </Link>
              <Link className="sec-link" href={tryIt.secondaryLink.href}>
                {tryIt.secondaryLink.text} <span aria-hidden="true">→</span>
              </Link>
            </div>
            <Limit>
              {tryIt.limit} <Link href={tryIt.limitLink.href}>{tryIt.limitLink.text}</Link>
            </Limit>
          </div>

          <div className="try-term">
            <Term title="Local" action={<CopyButton text={localCommands.join('\n')} />}>
              <Transcript text={localCommands.map((c) => `$ ${c}`).join('\n')} wrap label="Install and start writ serve --dev" />
            </Term>
          </div>
        </div>
      </div>
    </section>
  );
}
