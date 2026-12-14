import Link from 'next/link';
import landing from '@/content/landing.json';
import { Transcript } from '@/lib/code';

export function Workflow() {
  return (
    <section id="workflow" className="sec wrap" aria-labelledby="h-workflow">
      <div className="sec-narrow">
        <div className="sec-head">
          <h2 id="h-workflow">Review before you merge. Apply afterward</h2>
          <p>
            GitHub Actions or GitLab CI sends Writ a commit ID and a short-lived identity token. Writ fetches the code and
            runs OpenTofu on your server. CI can&apos;t apply changes.
          </p>
        </div>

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
                Read the plan in the CI log for your pull request or merge request. This plan is for review only. You can
                also let Writ{' '}
                <Link className="inline-link" href="/docs/ci/merge-request-comments">
                  post a comment
                </Link>
                .
              </p>
              <div className="term-body">
                <Transcript text={landing.heroPlan} label="OpenTofu review plan output" />
              </div>
              <p className="term-source">Recorded OpenTofu plan output for stack app in prod.</p>
            </div>

            <div className="term-panel wf-panel-after">
              <h3 className="sr-only">After merge</h3>
              <p className="term-explain">
                Writ creates a new plan from the default branch. If you have permission, sign in and apply that exact plan
                from your browser or the CLI.
              </p>
              <div className="term-body">
                <Transcript text={landing.heroApply} label="OpenTofu apply output" />
              </div>
              <p className="term-source">Recorded OpenTofu apply output for stack app in prod.</p>
            </div>
          </div>
        </fieldset>

        <div className="demo-below">
          <p className="demo-note">
            If the code or state used to create the plan has changed, you need a new plan.
          </p>
          <div className="demo-links">
            <Link className="link-under" href="/docs/ci/github-actions">
              Set up GitHub Actions
            </Link>
            <Link className="link-under" href="/docs/ci/gitlab-ci">
              Set up GitLab CI
            </Link>
            <Link className="link-under" href="/docs/concepts/how-writ-works#why-a-ready-plan-can-still-be-refused">
              See what Writ checks before apply
            </Link>
          </div>
        </div>
      </div>
    </section>
  );
}
