import Link from 'next/link';
import landing from '@/content/landing.json';
import { Transcript } from '@/lib/code';

export function Policy() {
  return (
    <section id="policy" className="sec wrap" aria-labelledby="h-policy">
      <div className="sec-narrow">
        <div className="sec-head">
          <h2 id="h-policy">Catch policy violations before you apply</h2>
          <p>
            Write rules in Rego and load them on your server. Writ checks them when it creates a plan and again before it
            applies one. Writ masks sensitive values in plans and logs before it stores or shows them.
          </p>
        </div>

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
                Hidden secret
              </label>
            </div>

            <div className="term-panel pol-panel-policy">
              <h3 className="sr-only">Policy check</h3>
              <div className="term-body">
                <Transcript text={landing.policyFullPlan} label="Policy check plan output" />
              </div>
              <p className="term-source">Recorded policy check output for stack net in dev.</p>
              <p className="term-explain term-explain-after">
                This policy requires a 4096-bit RSA key. The proposed key has 2048 bits, so Writ blocks the plan. The file
                permissions trigger a warning.
              </p>
            </div>

            <div className="term-panel pol-panel-secret">
              <h3 className="sr-only">Hidden secret</h3>
              <div className="term-body">
                <Transcript text={landing.maskedOutput} label="Masked plan output" />
              </div>
              <p className="term-source">Recorded masked plan output.</p>
              <p className="term-explain term-explain-after">
                Writ replaces the API key with <code>(sensitive)</code>. The region and stage stay visible.
              </p>
            </div>
          </div>
        </fieldset>

        <div className="demo-below">
          <div className="demo-links">
            <Link className="link-under" href="/docs/policies/write-a-policy">
              Write a policy
            </Link>
            <Link className="link-under" href="/docs/server/secrets">
              See what Writ masks
            </Link>
          </div>
        </div>
      </div>
    </section>
  );
}
