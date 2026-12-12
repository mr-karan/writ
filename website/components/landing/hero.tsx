import Link from 'next/link';

export function Hero() {
  return (
    <section className="hero wrap" aria-labelledby="h-hero">
      <div className="hero-copy">
        <p className="eyebrow">Open source</p>
        <h1 id="h-hero" className="hero-title">
          A self-hosted control plane for OpenTofu
        </h1>
        <p className="hero-sub">
          Writ runs OpenTofu for your team, like HCP Terraform or Spacelift, on a server you host.
        </p>
        <p className="hero-sub">
          <strong>CI requests plans. People apply.</strong> Cloud credentials stay on your server.
        </p>
        <Link
          className="btn btn-primary hero-cta"
          href="/docs/get-started/quick-start"
          data-umami-event="quick-start-link"
          data-umami-event-place="hero"
        >
          Try Writ locally
        </Link>
        <p className="hero-proof">Apache 2.0. No seat, run, or resource metering.</p>
      </div>

      <figure className="hero-art">
        <div className="hero-scene">
          <img
            src="/art/hero-boundary.webp"
            width={1200}
            height={720}
            alt="CI pipelines send plan requests across a boundary to one server, which applies changes to the infrastructure."
            decoding="async"
            fetchPriority="high"
          />
          <span className="hero-apply" aria-hidden="true">
            apply
          </span>
        </div>
        <figcaption className="hero-labels">
          <span>
            <b>CI</b>
            Requests a plan with OIDC
          </span>
          <span>
            <b>Your server</b>
            Runs OpenTofu. Keeps cloud credentials.
          </span>
        </figcaption>
      </figure>
    </section>
  );
}
