# Writ website

The landing page and the docs site. It is a static export of a Next.js app built on [Fumadocs](https://github.com/fuma-nama/fumadocs): the build writes plain files to `out/`, and any web server can host them.

## Run and build

Bun and Node come from nixpkgs. From `website/`:

```
nix shell nixpkgs#bun nixpkgs#nodejs
bun install --frozen-lockfile
bun run dev        # http://localhost:3000, rebuilds the pages from docs/ first
bun run build      # writes the static site to out/
bun run typecheck
```

To look at the built site, serve `out/` with any static server, for example `python3 -m http.server --directory out 4318`.

Rerun `bun run content` after you edit a file under `docs/` while `bun run dev` is running.

## Where the text comes from

The site holds no copy of the docs. `docs/` and `README.md` stay the source.

- `content.manifest.ts` lists which file goes on which page, the page titles and descriptions, the navigation sections and their order, the per-page social card path helper, and the redirects from old URLs. Each page is one whole file today, at a slug that mirrors its path under `docs/`.
- `scripts/gen-content.ts` runs before `dev` and `build`. It writes the pages into `content/docs/`, writes each one again as plain Markdown under `public/raw/` with an index in `public/llms.txt`, writes `public/sitemap.xml`, `public/robots.txt`, and `public/site.webmanifest`, writes a small redirect page under `public/docs/` for each old URL in `redirects`, and writes `content/landing.json` with the setup commands and recorded terminal outputs cut from `docs/`. It also stamps `release/minisign.pub` into `public/install.sh` and verifies that `public/og.png`, icons, and every per-page `public/social/*.png` exist. Generated content files are git-ignored.
- A selector that no longer matches its source or a missing social card fails the build. Fix the selector in `content.manifest.ts` or `scripts/gen-content.ts`, or run `just social-cards`.

## Dependencies

Every version is exact. `bunfig.toml` makes Bun save exact versions, and `bun.lock` pins the transitive ones.

| Package | Why it is here |
| --- | --- |
| `next`, `react`, `react-dom` | The framework Fumadocs runs on, used with `output: 'export'`. |
| `fumadocs-core` | The page tree, static search, and Shiki highlighting at build time. |
| `fumadocs-ui` | The docs layout, sidebar, table of contents, search dialog, and theme switch. |
| `fumadocs-mdx` | Compiles the generated Markdown pages when the site builds. |
| `tailwindcss`, `@tailwindcss/postcss` | Fumadocs UI is styled with Tailwind v4. |
| `@fontsource-variable/geist` | The text and display face, served by the site. |
| `@fontsource-variable/geist-mono` | The code and numeral face, served by the site. |
| `typescript`, `@types/*` | Type checking. |

The site sets no cookie. On `writ.mrkaran.dev` it loads one script from a self-hosted, cookie-free Umami (`um.mrkaran.dev`) to count visits, and it sends nothing from any other host, such as a local build. The theme choice is kept in `localStorage`.

## The landing page and shared chrome

- `components/site-header.tsx` provides one 64px sticky header shared across the landing page, Fumadocs (`components/docs-shell.tsx`), and the 404 page, with static search and a native `<details>` mobile menu.
- `app/page.tsx` composes `Hero` (7:5 pitch and `#try` install box above the first-screen `Stage` Control UI switcher), `Workflow`, `Policy`, `Compare` (comparison table and limits), `Faq`, `SelfHost`, and `Footer` from `components/landing/`. Pure-CSS radio fieldsets switch the Control UI, Workflow, and Policy views, and native `<details>` powers the FAQ and mobile menu.
- Every terminal output and setup command on the landing page comes from `content/landing.json`, which `scripts/gen-content.ts` cuts from `docs/`. Do not type an output into the page.
- `public/ui/` holds real captures of the control UI (`just ui-shots`). `public/og.png`, `public/favicon-64.png`, `public/apple-touch-icon.png`, and `public/social/*.png` are rendered locally with `just social-cards`.
