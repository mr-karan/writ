import Link from 'next/link';
import landing from '@/content/landing.json';
import { Transcript } from '@/lib/code';
import { showcase } from '@/lib/landing';
import { Frame, Shot, shotPaths } from './shot';
import { Term } from './term';

export function Showcase() {
  return (
    <div className="showcases">
      <section className="sec" aria-labelledby="h-review">
        <div className="wrap">
          <div className="sec-center">
            <h2 id="h-review">{showcase.review.title}</h2>
            <Link className="sec-link" href={showcase.review.link.href}>
              {showcase.review.link.text} <span aria-hidden="true">→</span>
            </Link>
          </div>
          <Frame path={shotPaths.approve} className="frame-narrow">
            <div className="crop crop-approve" tabIndex={0} role="region" aria-label={showcase.review.title}>
              <Shot name="approve" mobileName="plan" alt={showcase.review.alt} />
            </div>
          </Frame>
        </div>
      </section>

      <section id="policy" className="sec" aria-labelledby="h-policy">
        <div className="wrap">
          <div className="sec-center">
            <h2 id="h-policy">{showcase.policy.title}</h2>
            <Link className="sec-link" href={showcase.policy.link.href}>
              {showcase.policy.link.text} <span aria-hidden="true">→</span>
            </Link>
          </div>
          <div className="policy-term">
            <Term title={showcase.policy.denyTitle}>
              <Transcript text={landing.policyDeny} wrap label="Output of writ plan --remote when a policy denies" />
            </Term>
          </div>
        </div>
      </section>

      <section className="sec" aria-labelledby="h-drift">
        <div className="wrap">
          <div className="sec-center">
            <h2 id="h-drift">{showcase.drift.title}</h2>
            <Link className="sec-link" href={showcase.drift.link.href}>
              {showcase.drift.link.text} <span aria-hidden="true">→</span>
            </Link>
          </div>
          <Frame path={shotPaths.drift}>
            <div className="crop crop-drift" tabIndex={0} role="region" aria-label={showcase.drift.title}>
              <Shot name="drift" mobileName="stack" alt={showcase.drift.alt} />
            </div>
          </Frame>
        </div>
      </section>

      <section className="sec" aria-labelledby="h-agents">
        <div className="wrap">
          <div className="sec-center">
            <h2 id="h-agents">{showcase.agents.title}</h2>
            <Link className="sec-link" href={showcase.agents.link.href}>
              {showcase.agents.link.text} <span aria-hidden="true">→</span>
            </Link>
          </div>
          <div className="policy-term">
            <Term title={showcase.agents.addTitle}>
              <Transcript text={landing.mcpAdd} wrap label="Output of claude mcp add for writ mcp" />
            </Term>
            <ul className="mcp-tools">
              {landing.mcpTools.map((tool) => (
                <li key={tool}>
                  <code>{tool}</code>
                </li>
              ))}
            </ul>
            <p className="mcp-note">{showcase.agents.toolsLabel}</p>
          </div>
        </div>
      </section>
    </div>
  );
}
