import Link from 'next/link';
import landing from '@/content/landing.json';
import { Transcript } from '@/lib/code';

export function Workflow() {
  return (
    <section id="workflow" className="sec wrap" aria-labelledby="h-workflow">
      <div className="split-demo">
        <div className="split-copy">
          <h2 id="h-workflow">Which plan can you apply?</h2>
          <p className="split-lead">
            CI sends Writ a commit ID and a short-lived identity token. Writ fetches the code and runs OpenTofu on your
            server. CI can&apos;t apply changes.
          </p>

          <dl className="mech-rows">
            <div className="mech-row">
              <dt>
                <Link className="inline-link" href="/docs/server/run-isolation">
                  Run isolation
                </Link>
              </dt>
              <dd>
                On a team server, Writ runs each plan in separate Linux namespaces under its own user ID. That includes
                code you haven&apos;t merged.
              </dd>
            </div>
            <div className="mech-row">
              <dt>
                <Link className="inline-link" href="/docs/server/aws-credentials">
                  AWS roles
                </Link>
              </dt>
              <dd>Give the plan role read-only access in AWS. Writ assumes a separate role for apply.</dd>
            </div>
          </dl>

          <div className="split-links">
            <Link className="link-under" href="/docs/ci/github-actions">
              Set up GitHub Actions
            </Link>
            <Link className="link-under" href="/docs/ci/gitlab-ci">
              Set up GitLab CI
            </Link>
          </div>
          <p className="split-compat">Writ reads repositories from GitHub and GitLab.</p>
        </div>

        <div className="split-evidence">
          <fieldset className="demo-fieldset">
            <legend className="sr-only">Review and apply</legend>
            <input
              type="radio"
              name="workflow-view"
              id="wf-tab-before"
              className="tab-radio"
              defaultChecked
            />
            <input type="radio" name="workflow-view" id="wf-tab-after" className="tab-radio" />

            <div className="term-frame">
              <div className="term-tabs">
                <label htmlFor="wf-tab-before" className="term-tab wf-tab-before">
                  Before merge
                </label>
                <label htmlFor="wf-tab-after" className="term-tab wf-tab-after">
                  After merge
                </label>
              </div>

              <div className="term-panel wf-panel-before">
                <h3 className="sr-only">Before merge</h3>
                <p className="term-explain">
                  Read the plan in the CI log or let Writ{' '}
                  <Link className="inline-link" href="/docs/ci/merge-request-comments">
                    post a comment
                  </Link>
                  . <strong>You can&apos;t apply this plan.</strong>
                </p>
                <div className="term-body">
                  <Transcript text={landing.heroPlan} wrap label="OpenTofu review plan output" />
                </div>
                <p className="term-source">{landing.sources.heroPlan}</p>
              </div>

              <div className="term-panel wf-panel-after">
                <h3 className="sr-only">After merge</h3>
                <p className="term-explain">
                  Writ creates a new plan from the default branch.{' '}
                  <strong>Only a signed-in teammate with permission can apply that exact saved plan.</strong>
                </p>
                <div className="term-body">
                  <Transcript text={landing.heroApply} wrap label="OpenTofu apply output" />
                </div>
                <p className="term-source">{landing.sources.heroApply}</p>
              </div>
            </div>
          </fieldset>

          <p className="demo-below-note">
            Writ refuses the saved plan if the stack&apos;s code or state has changed. Plan again.{' '}
            <Link className="inline-link" href="/docs/concepts/how-writ-works#why-a-ready-plan-can-still-be-refused">
              What Writ checks before apply
            </Link>
            .
          </p>
        </div>
      </div>
    </section>
  );
}
