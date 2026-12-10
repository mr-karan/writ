import Link from 'next/link';
import landing from '@/content/landing.json';
import { CodeBlock, Transcript } from '@/lib/code';
import { benefits } from '@/lib/landing';
import { Reveal } from './reveal';
import { Shot } from './shot';
import { Term } from './term';

export function Showcase() {
  return (
    <section id="benefits" className="sec" aria-labelledby="h-benefits">
      <Reveal className="wrap">
        <div className="sec-head">
          <h2 id="h-benefits">{benefits.title}</h2>
        </div>

        <div className="benefits-stack">
          <article className="ben-row">
            <div className="ben-copy">
              <h3>{benefits.credentials.title}</h3>
              <p>{benefits.credentials.text}</p>
              <Link className="sec-link" href={benefits.credentials.href}>
                {benefits.credentials.linkText}
              </Link>
            </div>
            <div className="ben-visual">
              <Term title="serve.hcl">
                <CodeBlock code={landing.serverConfig} lang="hcl" label="Server environment role configuration" />
              </Term>
            </div>
          </article>

          <article className="ben-row ben-row-flip">
            <div className="ben-visual">
              <Term title={benefits.policy.termTitle}>
                <Transcript text={landing.policyDeny} wrap label="Output of writ plan --remote when a policy denies" />
              </Term>
            </div>
            <div className="ben-copy">
              <h3>{benefits.policy.title}</h3>
              <p>{benefits.policy.text}</p>
              <Link className="sec-link" href={benefits.policy.href}>
                {benefits.policy.linkText}
              </Link>
            </div>
          </article>

          <article className="ben-row">
            <div className="ben-copy">
              <h3>{benefits.drift.title}</h3>
              <p>{benefits.drift.text}</p>
              <Link className="sec-link" href={benefits.drift.href}>
                {benefits.drift.linkText}
              </Link>
            </div>
            <div className="ben-visual">
              <div className="drift-frame">
                <Shot name="drift" mobileName="stack" alt={benefits.drift.alt} />
              </div>
            </div>
          </article>
        </div>
      </Reveal>
    </section>
  );
}
