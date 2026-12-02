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

- `content.manifest.ts` says which file goes on which page, the page titles, the navigation sections and their order, and the redirects from old URLs. Each page is one whole file today, at a slug that mirrors its path under `docs/`. The manifest can also join parts of several files by selector.
- `scripts/gen-content.ts` runs before `dev` and `build`. It writes the pages into `content/docs/`, writes each one again as plain Markdown under `public/raw/` with an index in `public/llms.txt`, writes a small redirect page under `public/docs/` for each old URL in `redirects` (the static export has no server to redirect), and writes `content/landing.json`: the list of current limits and every terminal output and code block that the landing page shows, cut from `README.md`, `docs/get-started/quick-start.md`, `docs/agents/agents.md`, `docs/policies/write-a-policy.md`, `docs/server/repositories.md`, `docs/ci/gitlab-ci.md`, `docs/use/audit-log.md`, and `docs/server/aws-credentials.md`. It also writes `public/install.sh`, the script the site serves at `/install.sh`: `release/install.sh` with the release key from `release/minisign.pub` stamped in and no version, so it installs the latest release. All of that is git-ignored.
- A selector that no longer matches its source fails the build. When that happens, fix the selector in `content.manifest.ts` or in `scripts/gen-content.ts`.

To add a docs page, add it to its section in `content.manifest.ts`; `pages`, `nav`, and `fileRoutes` follow from the sections. To move or remove a page, add its old slug to `redirects`.

## Dependencies

Every version is exact. `bunfig.toml` makes Bun save exact versions, and `bun.lock` pins the transitive ones. Until 2026-11-16 each version was also at least two weeks old when it was added.

| Package | Why it is here |
| --- | --- |
| `next`, `react`, `react-dom` | The framework Fumadocs runs on, used with `output: 'export'`. |
| `fumadocs-core` | The page tree, static search, and Shiki highlighting at build time. |
| `fumadocs-ui` | The docs layout, sidebar, table of contents, search dialog, and theme switch. |
| `fumadocs-mdx` | Compiles the generated Markdown pages when the site builds. |
| `tailwindcss`, `@tailwindcss/postcss` | Fumadocs UI is styled with Tailwind v4. |
| `@fontsource-variable/archivo` | The text and display face. One variable file with a width axis, served by the site. |
| `@fontsource-variable/chivo-mono` | The code face, served by the site. |
| `typescript`, `@types/*` | Type checking. |

The site makes no request to another host and sets no cookie. The theme choice is kept in `localStorage`.

## The landing page

`app/page.tsx` composes four visual-first sections (`Hero`, `Workflow`, `Showcase`, `TryIt`) plus `Header` and `Footer` from `components/landing/`. Copy lives in `lib/landing.ts` and stays under 250 words of prose. The only landing client component is `copy-button.tsx`; the hero control UI tabs switch with pure CSS.

Every code snippet and terminal output on the landing page comes from `content/landing.json`, which `scripts/gen-content.ts` cuts from the README and the docs. Do not type an output into the page. A fence that no longer matches fails the build.

The screenshots in `public/ui/` are real captures of the control UI. After the UI changes, shoot them again with `just ui-shots` from the repository root. `DESIGN.md` says how.

## Design

`PRODUCT.md` records who the site is for and what it must keep true. `DESIGN.md` records the visual system: the tokens, the type, the layout, each component, and the rules a change has to keep. Both follow the formats of [Impeccable](https://github.com/pbakaus/impeccable), whose detector found nothing on the built pages on 2026-11-17: `npx impeccable detect http://127.0.0.1:4318/` against a served `out/`.
