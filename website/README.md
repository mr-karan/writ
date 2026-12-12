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

- `content.manifest.ts` lists which file goes on which page, the page titles, the navigation sections and their order, and the redirects from old URLs. Each page is one whole file today, at a slug that mirrors its path under `docs/`.
- `scripts/gen-content.ts` runs before `dev` and `build`. It writes the pages into `content/docs/`, writes each one again as plain Markdown under `public/raw/` with an index in `public/llms.txt`, writes a small redirect page under `public/docs/` for each old URL in `redirects`, and writes `content/landing.json` with the terminal outputs and code blocks cut from `README.md` and `docs/`. It also writes `public/install.sh` with the release key from `release/minisign.pub`. All of that is git-ignored.
- A selector that no longer matches its source fails the build. When that happens, fix the selector in `content.manifest.ts` or `scripts/gen-content.ts`.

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

The site sets no cookie. On writ.mrkaran.dev it loads one script from a self-hosted, cookie-free Umami (`um.mrkaran.dev`) to count visits, and it sends nothing from any other host, such as a local build. The theme choice is kept in `localStorage`.

## The landing page

`app/page.tsx` composes `Hero`, `Audience`, `Showcase`, `Workflow`, `Features`, `Tagline`, and `TryIt` with `Header` and `Footer` from `components/landing/`. Copy lives in `lib/landing.ts`. The hero control UI tabs switch with pure CSS.

Every code snippet and terminal output on the landing page comes from `content/landing.json`, which `scripts/gen-content.ts` cuts from the README and the docs. Do not type an output into the page. A fence that no longer matches fails the build.

The screenshots in `public/ui/` are real captures of the control UI. After the UI changes, shoot them again with `just ui-shots` from the repository root.
