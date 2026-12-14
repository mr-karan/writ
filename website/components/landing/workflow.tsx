import Link from 'next/link';
import landing from '@/content/landing.json';
import { Transcript } from '@/lib/code';

export function Workflow() {
  return (
    <section id="workflow" className="sec wrap" aria-labelledby="h-workflow">
      <div className="split-demo">
        <div className="split-copy">
          <h2 id="h-workflow">CI plans. You apply.</h2>
          <p className="split-lead">
            When a pull request opens, CI only sends Writ a commit ID and a short-lived OIDC token, so your runner never
            needs cloud access. Writ fetches the code itself and runs OpenTofu on your server, while keeping apply
            strictly off limits to CI.
          </p>

          <dl className="mech-rows">
            <div className="mech-row">
              <dt>
                <Link className="inline-link" href="/docs/server/run-isolation">
                  Run isolation
                </Link>
              </dt>
              <dd>
                Because pull request plans run code you haven&apos;t merged yet, each team-server run executes under its
                own Linux UID inside isolated namespaces.
              </dd>
            </div>
            <div className="mech-row">
              <dt>
                <Link className="inline-link" href="/docs/server/aws-credentials">
                  AWS roles
                </Link>
              </dt>
              <dd>
                Your server uses a read-only AWS role for plans and only assumes the apply role when a person triggers
                an apply.
              </dd>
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
                  Read the plan in your CI log or have Writ{' '}
                  <Link className="inline-link" href="/docs/ci/merge-request-comments">
                    post it as a comment
                  </Link>
                  . This plan is for review only, so <strong>Writ will never apply it</strong>.
                </p>
                <div className="term-body">
                  <Transcript text={landing.heroPlan} wrap label="OpenTofu review plan output" />
                </div>
                <p className="term-source">{landing.sources.heroPlan}</p>
              </div>

              <div className="term-panel wf-panel-after">
                <h3 className="sr-only">After merge</h3>
                <p className="term-explain">
                  Once the pull request merges, Writ creates a fresh plan on the default branch, and{' '}
                  <strong>only a person with permission can apply that exact saved plan</strong>.
                </p>
                <div className="term-body">
                  <Transcript text={landing.heroApply} wrap label="OpenTofu apply output" />
                </div>
                <p className="term-source">{landing.sources.heroApply}</p>
              </div>
            </div>
          </fieldset>

          <p className="demo-below-note">
            If the stack&apos;s code or state changes before anyone hits apply, Writ refuses the old plan so you
            don&apos;t push stale changes.{' '}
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
