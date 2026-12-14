import Link from 'next/link';
import landing from '@/content/landing.json';
import { Transcript } from '@/lib/code';

export function Policy() {
  return (
    <section id="policy" className="sec wrap" aria-labelledby="h-policy">
      <div className="split-demo">
        <div className="split-copy">
          <h2 id="h-policy">Enforce Rego policies on the server</h2>
          <p className="split-lead">
            Because your Rego rules live on the server instead of in the repo, a pull request can&apos;t edit or bypass
            them. Writ checks them when it creates a plan and again right before apply, and nobody can override a
            mandatory denial.
          </p>
          <p className="split-lead">
            Before Writ stores or shows any plan, run log, or state entry, everything passes through one secret mask so
            sensitive values don&apos;t leak into the UI or CI logs.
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
                  Here the 2048-bit key violates the 4096-bit rule and blocks the plan, while the loose file permissions
                  only raise a warning.{' '}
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
                  The API key is replaced with <code>(sensitive)</code>, while the non-sensitive region and stage stay
                  readable so you can still review the diff.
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
