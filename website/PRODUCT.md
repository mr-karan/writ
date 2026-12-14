# Product

<!-- impeccable:product-schema 1 -->

The product record for the website: the landing page and the docs site. `DESIGN.md` has the visual system. `docs/contributing/style.md` has the voice and the terms, and it wins over any other guide for prose on a docs page.

## Platform

web

## Users

Platform and infrastructure engineers evaluating Writ for an existing GitHub Actions or GitLab CI OpenTofu workflow. They know OpenTofu, Terraform, Git, IAM, and CI. They scan fast: they want to know where OpenTofu runs, what happens on merge, how untrusted PR code is isolated, and how to try `writ serve --dev` locally before standing up Postgres or a cloud account.

## Product Purpose

Writ runs OpenTofu on your own server so CI jobs do not need cloud credentials. GitHub Actions or GitLab CI sends a commit ID and a short-lived identity token. Review happens in CI or via optional pull/merge request comments. After merge, Writ creates a new plan on the default branch and checks OPA Rego policy. Only a signed-in teammate with permission can apply that exact saved plan.

The landing page explains this workflow in plain English, shows real OpenTofu, policy, and masked plan outputs alongside real control UI captures, and connects directly to the task-oriented `/docs` hub and `/docs/get-started/quick-start`.

## Positioning

Cloud credentials and state keys stay on your Writ server. CI sends commit IDs over OIDC; teammates apply from a signed-in browser or CLI session. Writ ships as one Apache 2.0 Go binary with every feature included and no paid tier or usage pricing.

## Operating Context

- Local trial: `writ serve --dev` runs on Linux or macOS on loopback with SQLite and no cloud account (needs `curl`, Git, `minisign`, and OpenTofu 1.13.9).
- Team server: `writ serve` runs on Linux with Postgres, OIDC sign-in, and run isolation (`provider_uids`, Linux namespaces, `nftables` metadata block, opt-in egress proxy, and cgroups/seccomp where supported).
- Built-in control UI: served by `writ serve` under `/ui/` for reviewing masked plans, stacks, drift, and runs. People apply in the control UI or with `writ apply --remote`.
- Docs site: built from `docs/` in the repository, organized around task tables on `/docs`, with static search, per-page social cards, sitemap, JSON-LD, plain Markdown under `/raw/`, and `/llms.txt`. No cookies; self-hosted cookie-free Umami counts visits only on `writ.mrkaran.dev`.

## Brand Commitments

- Name: Writ. Mark: a W of two chevrons, the left in off-white and the right in ochre, on a warm dark rounded square.
- Voice: plain, concrete, direct English. No hype filler, no em dashes, no exclamation marks.
- Real evidence only: real control UI captures from `public/ui/` and real outputs extracted from `docs/` into `content/landing.json`. No fabricated outputs, fake customer logos, or testimonials.
- Scope limits live in `docs/get-started/limits.md` and each feature's doc page, linked directly from the landing page and docs hub.
- No organization details, private hostnames, or real account IDs anywhere.

## Accessibility & Inclusion

Text contrast is at least 4.5:1 in both themes. The landing page, radio tab groups, task tables, navigation, and full-image links all work without JavaScript. Motion stops under `prefers-reduced-motion`. Keyboard focus is visible on every interactive control.
