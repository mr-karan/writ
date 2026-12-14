---
name: Writ website
description: The landing page and docs of Writ, warm, direct, and grounded in real output.
colors:
  bg: "#fbf9f4"
  surface: "#f4f0e7"
  surface-2: "#ece6da"
  raised: "#fffdf9"
  ink: "#242019"
  ink-2: "#534d42"
  ink-3: "#686154"
  rule: "#ded7c9"
  rule-strong: "#c8beac"
  control: "#847966"
  accent: "#9a6204"
  accent-text: "#875404"
  btn: "#242019"
  on-btn: "#fbf9f4"
  dark-bg: "#191713"
  dark-surface: "#211e18"
  dark-surface-2: "#2d2921"
  dark-raised: "#161410"
  dark-ink: "#eee8dd"
  dark-ink-2: "#c9c1b3"
  dark-ink-3: "#ada594"
  dark-rule: "#39352c"
  dark-rule-strong: "#514b3e"
  dark-control: "#968a77"
  dark-accent: "#e0ab3a"
  dark-accent-text: "#e0ab3a"
  dark-btn: "#eee8dd"
  dark-on-btn: "#191713"
typography:
  display:
    fontFamily: "Geist Variable, ui-sans-serif, system-ui, sans-serif"
    fontSize: "60px"
    fontWeight: 600
    lineHeight: "60px"
    letterSpacing: "-0.04em"
  headline:
    fontFamily: "Geist Variable, ui-sans-serif, system-ui, sans-serif"
    fontSize: "48px"
    fontWeight: 600
    lineHeight: "48px"
    letterSpacing: "-0.035em"
  body:
    fontFamily: "Geist Variable, ui-sans-serif, system-ui, sans-serif"
    fontSize: "16px"
    fontWeight: 400
    lineHeight: "24px"
  code:
    fontFamily: "Geist Mono Variable, ui-monospace, Menlo, Consolas, monospace"
    fontSize: "14px"
    fontWeight: 400
    lineHeight: "20px"
rounded:
  sm: "6px"
  md: "8px"
  lg: "12px"
  xl: "16px"
---

# Design System: Writ website

`PRODUCT.md` holds the product record. `docs/contributing/style.md` sets the voice for docs prose. The tokens above define the warm light and dark themes in `app/global.css`. Dark is the scripted default; light is the no-JS baseline and remains supported across the landing page and docs.

## Direction

Both the landing page and Fumadocs share one warm material system: a quiet ground (`#fbf9f4` light / `#191713` dark), one step of elevated surface (`#f4f0e7` / `#211e18`), and a raised reading surface for terminals and cards (`#fffdf9` / `#161410`).

- No texture grain, gradients, fake window controls, decorative badges, or scroll reveals.
- Single brand accent: Writ ochre (`#e0ab3a` dark, `#9a6204` / `#875404` light), reserved for the W mark's right half, the teammate apply path and credential key, active tab/sidebar markers, and focus outlines.
- Transitions use 200ms with `cubic-bezier(0.22, 1, 0.36, 1)` and stop under `prefers-reduced-motion`.
- Pure-CSS radio fieldsets drive the Workflow, Policy, and Control UI switchers so every panel works without JavaScript.

## Typography

- **UI, headings, and body:** Geist variable (`@fontsource-variable/geist`), weights 400 to 600.
- **Code, terminal output, and release badges:** Geist Mono variable (`@fontsource-variable/geist-mono`), ligatures off.

All fonts are self-hosted Latin subsets from pinned `@fontsource` packages with no external font requests.

## Layout & Sections

Container max width is `1200px` (`24px` gutters on desktop, `16px` on phones).

| Section | Visual lead | Purpose |
| --- | --- | --- |
| SiteHeader | Shared 64px sticky bar across landing, docs, and 404 | Wordmark, static search trigger (with no-JS `All guides` fallback), Docs, CI setup, Compare, Reference, release badge, and GitHub. Collapses to a native `<details>` Menu below 960px, plus a docs Guides drawer button below 768px. |
| Hero & `#try` | 7:5 split headline, two-input HTML/SVG architecture diagram, and inline local install command strip | Leads with `Run OpenTofu on your own server`, shows CI and Teammate as two separate inputs into Your Writ server, and puts the real install and `writ serve --dev` commands with a Copy button directly below. |
| Workflow (`#workflow`) | Centered 960px pure-CSS tabbed terminal (`Before merge` / `After merge`) | Shows real OpenTofu review plan and post-merge apply output and links to GitHub Actions, GitLab CI, and apply checks. |
| Policy (`#policy`) | Centered 960px pure-CSS tabbed terminal (`Policy check` / `Hidden secret`) | Shows real OPA Rego deny/warn plan output and real masked `(sensitive)` plan output. |
| Control UI (`#ui`) | Full-width surface band with pure-CSS `Plan / Overview / Drift` switcher | Clipped 3:2 desktop / 9:14 mobile frame with theme-matched `View full image ↗` links and four built-in links below. |
| Hosting | Two-column hosting summary | `Run Writ for your team`, Apache 2.0, Linux + Postgres + OpenTofu 1.13.9, security model and run isolation links. |
| Footer | Wordmark, theme switch, and four columns | Learn, Connect CI, Reference, and Project. |

## Social Cards & Screenshots

- `just ui-shots [ref]` captures every control UI image in `public/ui/` (light and dark, 1280 and 390 widths) and writes dimensions and paths to `lib/ui-shots.json`.
- `just social-cards` renders `public/og.png`, `public/favicon-64.png`, `public/apple-touch-icon.png`, and per-page `public/social/*.png` cards with bundled Geist fonts over loopback.
