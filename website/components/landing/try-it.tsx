import Link from 'next/link';
import { Transcript } from '@/lib/code';
import { tryIt } from '@/lib/landing';
import { CopyButton } from './copy-button';
import { Reveal } from './reveal';
import { Term } from './term';

export function TryIt() {
  const commands = [...tryIt.commands];

  return (
    <section id="try" className="sec sec-try" aria-labelledby="h-try">
      <Reveal className="wrap">
        <div className="try-band">
          <div className="try-copy">
            <h2 id="h-try">{tryIt.title}</h2>
            <p>{tryIt.text}</p>
            <div className="try-actions">
              <Link className="btn btn-primary" href={tryIt.primaryCta.href}>
                {tryIt.primaryCta.text}
              </Link>
              <Link className="link-quiet" href={tryIt.secondaryLink.href}>
                {tryIt.secondaryLink.text}
              </Link>
            </div>
          </div>

          <div className="try-term">
            <Term title="Local dev control plane" action={<CopyButton text={commands.join('\n')} />}>
              <Transcript text={commands.map((c) => `$ ${c}`).join('\n')} wrap label="Start writ serve --dev and apply a local plan" />
            </Term>
          </div>
        </div>
      </Reveal>
    </section>
  );
}
