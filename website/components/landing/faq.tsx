import Link from 'next/link';
import { faqItems } from '@/lib/landing';

export function Faq() {
  return (
    <section id="faq" className="sec wrap" aria-labelledby="h-faq">
      <div className="split-demo">
        <div className="split-copy">
          <h2 id="h-faq">Common questions</h2>
          <p className="split-lead">
            Straight answers on Terraform migration, untrusted pull request isolation, S3 state, and single-node
            operations.
          </p>
          <div className="split-links">
            <Link className="link-under" href="/docs">
              Browse all guides
            </Link>
          </div>
        </div>

        <div className="split-evidence">
          <div className="faq-list">
            {faqItems.map((item, idx) => (
              <details key={item.q} className="faq-item" open={idx === 0}>
                <summary className="faq-q">
                  <span>{item.q}</span>
                  <span className="faq-plus" aria-hidden="true" />
                </summary>
                <div className="faq-a">
                  <p>{item.a}</p>
                  <p className="faq-link">
                    <Link className="link-under" href={item.href}>
                      {item.linkText}
                    </Link>
                  </p>
                </div>
              </details>
            ))}
          </div>
        </div>
      </div>
    </section>
  );
}
