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

The landing page says what Writ is in its headline, places it beside hosted control planes, and shows the real control UI and the real setup commands. It stays sparse: one idea per section.

- Neutral dark surfaces (`#000000`, `#181818`, `#1f1f1f`, `#272727`, `#313131`) with a subtle static grain overlay and zero background or text gradients. The hero headline renders in flat ink.
- Single brand accent: ochre (`#e0ab3a` dark, `#9a6204` light), reserved for the W mark's right half, the eyebrow dot, the `apply` label and boundary rule on the hero illustration, and focus rings.
- Weighted easing (`cubic-bezier(0.22, 1, 0.36, 1)`) for tab switches and hover states, disabled under `prefers-reduced-motion`.
- Pure-CSS control UI tab switcher in the review section (opening on `Plan`) so view switching works without JavaScript.

## Typography

- **UI, headings, and body:** Geist variable (`@fontsource-variable/geist`), weights 400 to 600, no italics.
- **Code, terminal output, and the `apply` label:** Geist Mono variable (`@fontsource-variable/geist-mono`).

All fonts are self-hosted Latin subsets from pinned `@fontsource` packages with no external font requests.

## Layout & Sections

Container max width is `1200px` (`24px` side gutters on desktop, `16px` on phones).

| Section | Visual lead | Purpose |
| --- | --- | --- |
| Header | Plain 64px bar on the 1200px grid | Wordmark, release version badge, Docs, Compare, GitHub. Fits inline on mobile with no drawer. |
| Hero | Eyebrow, flat-ink headline, two short lines, one CTA and a proof line beside the boundary illustration | Leads with `A self-hosted control plane for OpenTofu`, places Writ beside HCP Terraform and Spacelift, and states `CI requests plans. People apply.` The illustration carries an `apply` label on its server-to-infrastructure line and `CI` and `Your server` captions below. It stacks under the copy below 900px. |
| Review (`#ui`) | Heading and paragraph side by side, then the pure-CSS tabbed control UI frame | `Review on GitHub or GitLab, apply in Writ`. Real `Plan`, `Overview` and `Drift` captures, a caption with a control UI docs link, then one row of four built-in capabilities that link to docs. |
| Self-hosting | Heading beside two short facts | `One Go binary, nothing metered`, with Apache 2.0 and Postgres or SQLite. |
| Try it (`#try`) | Heading and CTA beside one command block with a copy button | The install and `writ serve --dev` commands from the quick start, and the local trial's requirements. |
| Footer | Four-column structured band | Wordmark, Apache 2.0 notice, theme switch, and links grouped under Docs, Compare, Deploy, and Project. |

## Illustrations

`public/art/` holds the one illustration the page uses, the hero boundary scene. Gemini made it and the unused concept cards from the prompts in `launch/visuals/prompts/`, and their sources stay in `launch/visuals/`. They're illustrations only and never stand in for a control UI capture or real output. `public/og.png` is the 1200x630 social card.

## Screenshots

`just ui-shots [ref]` captures every control UI image in `public/ui/` (light and dark, 1280 and 390 widths) and writes dimensions and paths to `lib/ui-shots.json`. Re-run after control UI changes.
