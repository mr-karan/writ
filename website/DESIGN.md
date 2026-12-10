---
name: Writ website
description: The landing page and docs of Writ, product-led and direct.
colors:
  bg: "#ffffff"
  surface: "#f5f5f5"
  surface-2: "#ebebeb"
  ink: "#000000"
  ink-2: "#555555"
  ink-3: "#737373"
  rule: "#e5e5e5"
  rule-strong: "#d4d4d4"
  accent: "#9a6204"
  btn: "#000000"
  on-btn: "#ffffff"
  dark-bg: "#000000"
  dark-surface: "#181818"
  dark-surface-2: "#1f1f1f"
  dark-ink: "#ffffff"
  dark-ink-2: "#9b9b9b"
  dark-ink-3: "#737373"
  dark-rule: "#272727"
  dark-rule-strong: "#313131"
  dark-accent: "#e0ab3a"
  dark-btn: "#ffffff"
  dark-on-btn: "#000000"
typography:
  display:
    fontFamily: "Geist Variable, ui-sans-serif, system-ui, sans-serif"
    fontSize: "78px"
    fontWeight: 600
    lineHeight: 1.03
    letterSpacing: "-0.042em"
  headline:
    fontFamily: "Geist Variable, ui-sans-serif, system-ui, sans-serif"
    fontSize: "36px"
    fontWeight: 600
    lineHeight: "40px"
    letterSpacing: "-0.03em"
  body:
    fontFamily: "Geist Variable, ui-sans-serif, system-ui, sans-serif"
    fontSize: "16px"
    fontWeight: 400
    lineHeight: "24px"
  code:
    fontFamily: "Geist Mono Variable, ui-monospace, Menlo, Consolas, monospace"
    fontSize: "13px"
    fontWeight: 400
    lineHeight: 1.6
rounded:
  sm: "6px"
  md: "8px"
  lg: "16px"
---

# Design System: Writ website

`PRODUCT.md` holds the product record. `docs/contributing/style.md` sets the voice for docs prose. The tokens above define the light and dark themes in `app/global.css`. Dark is the default theme to match the built-in control UI; light remains supported across the landing page and docs.

## Direction

The landing page leads with the real control UI and concrete product artifacts (HCL role config, real Rego policy output, real drift captures, and real CLI commands).

- Neutral dark surfaces (`#000000`, `#181818`, `#1f1f1f`, `#272727`, `#313131`) with a subtle static grain overlay and zero background or text gradients. The hero headline renders in flat ink with `apply` highlighted in Geist Mono ochre.
- Single brand accent: ochre (`#e0ab3a` dark, `#9a6204` light), reserved for the caret mark, the hero `apply` accent and trust-boundary divider, step numbers, and focus rings.
- Weighted easing (`cubic-bezier(0.22, 1, 0.36, 1)`) for reveals, tab switches, and hover states, disabled under `prefers-reduced-motion`.
- Pure-CSS control UI tab switcher in the Stage section (opening on `Plan`) so view switching works without JavaScript.

## Typography

- **UI, headings, and body:** Geist variable (`@fontsource-variable/geist`), weights 400 to 600, no italics.
- **Code, terminal output, and step numerals:** Geist Mono variable (`@fontsource-variable/geist-mono`).

All fonts are self-hosted Latin subsets from pinned `@fontsource` packages with no external font requests.

## Layout & Sections

Container max width is `1200px` (`24px` side gutters on desktop, `16px` on phones).

| Section | Visual lead | Purpose |
| --- | --- | --- |
| Header | Plain 64px bar on the 1200px grid | Wordmark, release version badge, Docs, Compare, GitHub. Fits inline on mobile with no drawer. |
| Hero | Left-aligned flat-ink display headline + split trust-boundary panel | Leads with `Take apply out of CI. Run it on a server you own.` and shows real plan output (zero CI credentials) beside server-side apply and audit output across an ochre boundary rule. |
| Control UI stage (`#ui`) | Pure-CSS tabbed Control UI frame | Opens on a ready `Plan` capture with `Overview` and `Drift` tabs, rendered in Geist. |
| Sprawl → One binary | Two-panel visual comparison | Contrasts fragmented CI apply jobs, scripts, and metered SaaS tiers against `writ serve` in one binary. |
| Inline comparison (`#compare`) | `✕` / `~` / `✓` table (stacks on mobile) | Shows what plain CI (GitHub Actions / GitLab CI) cannot enforce vs Writ, linking to `/docs/get-started/compare`. |
| Benefits (`#benefits`) | Three alternating visual rows | Cloud roles HCL, real Rego deny output, and real drift table capture. |
| Workflow (`#how`) | Three numbered steps | Pull request plan, merged-commit saved plan, human apply and audit. |
| Features (`#features`) | Six numbered icon-led cards with mono footers | Run isolation, secret mask, Postgres/S3 state, audit log, pull request and merge request comments, bulk import. |
| Tagline reveal | Scroll-lit display statement | Restates the Git-review to server-apply boundary as its own visual beat. |
| Commitments | Three-column trust strip | Apache 2.0 in core, zero state lock-in (Postgres or S3), one Go binary + Postgres. |
| Try it (`#try`) | Two-column CTA band + tabbed setup box | Interactive `Server` / `Docker` / `Your agent` tabs with live copy button and quick-start/install links. |
| Footer | Four-column structured band | Wordmark, Apache 2.0 notice, theme switch, and links grouped under Docs, Compare, Deploy, and Project. |

## Screenshots

`just ui-shots [ref]` captures every control UI image in `public/ui/` (light and dark, 1280 and 390 widths) and writes dimensions and paths to `lib/ui-shots.json`. Re-run after control UI changes.
