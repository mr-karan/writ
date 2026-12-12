# Product

<!-- impeccable:product-schema 1 -->

The product record for the website: the landing page and the docs site. `DESIGN.md` has the visual system. `docs/contributing/style.md` has the voice and the terms, and it wins over any other guide for prose on a docs page.

## Platform

web

## Users

Platform and infrastructure engineers, and the teams they work in, who run OpenTofu today. They apply from CI jobs or laptops, or they are weighing a paid control plane such as Spacelift or HCP Terraform. They scan fast: they want to see what Writ is, who it is for, the real control UI, the benefits, and a clear path to `writ serve --dev` or the docs.

## Product Purpose

Writ is an open-source control plane for OpenTofu that you host yourself. CI asks Writ to plan a pull request. Review happens on the Git host. After merge, Writ plans the default branch and checks OPA Rego policy. A person with an apply grant applies the exact saved plan.

The landing page introduces the product, shows the control UI and real outputs, highlights core features, and links directly to `/docs/get-started/quick-start` and `/docs`.

## Positioning

Cloud credentials and state keys stay on one server you run. CI jobs use OIDC to request plans, and people apply from a signed-in session. Writ ships as one Apache 2.0 Go binary with no seat, run, or resource metering.

## Operating Context

- Local trial: `writ serve --dev` runs on loopback with SQLite and no cloud account (Linux, `minisign`, Git, and OpenTofu 1.13.9).
- Team server: `writ serve` runs on Linux with Postgres, OIDC sign-in, and run isolation (`provider_uids`, Linux namespaces, `nftables` metadata block, opt-in egress proxy, and cgroups/seccomp where the host supports them).
- Built-in control UI: served by `writ serve` under `/ui/` for reviewing masked plans, resources, drift, and runs. People apply in the control UI or with `writ apply --remote`.
- Docs site: built from `docs/` in the repository. No cookies. The site counts visits with self-hosted, cookie-free Umami and loads no other third-party script.

## Brand Commitments

- Name: Writ. Mark: a W of two chevrons, the left in off-white and the right in ochre, on a neutral dark rounded square.
- Voice: plain, technical, direct English. No hype filler, no em dashes, no exclamation marks.
- Real evidence only: real control UI captures from `public/ui/` and real code/output from `content/landing.json`. No fake customer logos, testimonials, or user counts.
- Scope limits live in `docs/get-started/limits.md` and each feature's doc page, linked from the footer and docs rather than cluttering the landing page.
- No organization details, private hostnames, or real account IDs anywhere.

## Accessibility & Inclusion

Text contrast is at least 4.5:1 in both themes. The landing page reads cleanly and switches UI preview tabs without JavaScript. Motion stops under `prefers-reduced-motion`. Keyboard focus is visible on every interactive control.
