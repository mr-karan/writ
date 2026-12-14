import Link from 'next/link';
import landing from '@/content/landing.json';
import { Transcript } from '@/lib/code';

export function Policy() {
  return (
    <section id="policy" className="sec wrap" aria-labelledby="h-policy">
      <div className="split-demo">
        <div className="split-copy">
          <h2 id="h-policy">Block a plan with Rego</h2>
          <p className="split-lead">
            Writ checks your Rego policies when it creates a plan and again before apply. No one can override a
            mandatory denial.
          </p>
          <p className="split-lead">
            Every plan, run log, diagnostic, and state index row passes through one secret mask before Writ stores or
            shows it.
          </p>
          <div className="split-links">
            <Link className="link-under" href="/docs/policies/write-a-policy">
              Write a policy
            </Link>
            <Link className="link-under" href="/docs/server/secrets">
              See what Writ masks
            </Link>
          </div>
        </div>

        <div className="split-evidence">
          <fieldset className="demo-fieldset">
            <legend className="sr-only">Policy and secret examples</legend>
            <input
              type="radio"
              name="policy-view"
              id="pol-tab-policy"
              className="tab-radio"
              defaultChecked
            />
            <input type="radio" name="policy-view" id="pol-tab-secret" className="tab-radio" />

            <div className="term-frame">
              <div className="term-tabs">
                <label htmlFor="pol-tab-policy" className="term-tab pol-tab-policy">
                  Policy check
                </label>
                <label htmlFor="pol-tab-secret" className="term-tab pol-tab-secret">
                  Secret masking
                </label>
              </div>

              <div className="term-panel pol-panel-policy">
                <h3 className="sr-only">Policy check</h3>
                <div className="term-body">
                  <Transcript text={landing.policyDeny} wrap label="Policy check denial and warning output" />
                </div>
                <p className="term-explain term-explain-after">
                  The key size blocks this plan. The file permissions only trigger a warning.{' '}
                  <Link
                    className="inline-link"
                    href="/docs/policies/write-a-policy#5-see-a-plan-denied-and-a-warning-shown"
                  >
                    See the full plan
                  </Link>
                  .
                </p>
                <p className="term-source">{landing.sources.policyFullPlan}</p>
              </div>

              <div className="term-panel pol-panel-secret">
                <h3 className="sr-only">Secret masking</h3>
                <div className="term-body">
                  <Transcript text={landing.maskedOutput} wrap label="Masked plan output" />
                </div>
                <p className="term-explain term-explain-after">
                  Writ masks sensitive values in plans and logs. Here the API key becomes <code>(sensitive)</code>, while
                  the region and stage stay visible.
                </p>
                <p className="term-source">{landing.sources.maskedOutput}</p>
              </div>
            </div>
          </fieldset>
        </div>
      </div>
    </section>
  );
}
