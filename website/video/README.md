# Launch video

The 54-second launch video for Writ: 1920 by 1080, 30 frames a second, H.264, no sound. It is one HTML page, shot frame by frame with headless Chromium and encoded with ffmpeg, so a change to the copy or the timing is a change to a file here and one command.

## Render it

From `website/`, install the site's packages once. The page reads its fonts from `node_modules`.

```sh
bun install --frozen-lockfile
```

Then, from `website/video/`:

```sh
nix shell nixpkgs#chromium nixpkgs#ffmpeg -c bun render.ts
```

It writes `~/Videos/writ-launch/writ-launch.mp4` and takes about three minutes. Set `OUT` to write somewhere else. The frames go to `$OUT/frames` and are deleted once the video is encoded.

To check a change without a full render, shoot one still every N seconds, with sheets of four, to `$OUT/stills`:

```sh
nix shell nixpkgs#chromium nixpkgs#ffmpeg -c bun render.ts --stills 1
```

Or open `index.html#12.5` in a browser to see second 12.5, and `index.html#play` to watch it. Run `bun world.ts` first, which draws the voxel scene the page loads.

## Files

| File | What it holds |
| --- | --- |
| `index.html` | Every on-screen string, terminal transcript, and control UI capture, in the order they play. |
| `style.css` | The stage, in the website's light theme (`../DESIGN.md`). |
| `timeline.js` | When each thing moves. `D` at the top sets how long each beat lasts. |
| `world.ts` | The voxel scene: the shore of outposts, the stepping stones, and the keep. It uses `../lib/voxel`. |
| `render.ts` | Shoots the frames and runs ffmpeg. |
| `capture.ts` | Shoots the control UI pages in `shots/`. |
| `capture-reject.sh` | Runs the Reject beat for real and keeps its transcript and its plan page. |
| `shots/` | Captures of the real control UI, from the showcase test of `internal/ui`, and `reject.txt` and `plan-rejected.webp` from `capture-reject.sh`. |

## What it shows

Every terminal block is copied from a transcript of a real run, in `docs/` or in `shots/reject.txt`, and a comment above each one in `index.html` names its source. Every UI image is a capture of the control UI under `writ serve --dev`, with the demo names the landing page uses (alice, bob, infra).

Shoot the UI again after the control UI changes. It needs `go`, and reaches only loopback:

```sh
nix shell nixpkgs#bun nixpkgs#chromium nixpkgs#libwebp -c bun capture.ts
```

The camera regions in `timeline.js` are in CSS pixels of those captures, so check the stills after a new capture.

The install command on the end card names a release. Change it in `index.html` when the release changes.

The Reject beat is one real run, not the showcase. `capture-reject.sh` builds `writ` from a Git ref and runs `writ serve --dev` on loopback as alice, who plans the quick start's stack, then as bob, who rejects the plan, then as alice, whose apply Writ refuses. It writes `shots/reject.txt` and `shots/plan-rejected.webp`. The plan ID is new on every run, so copy the transcript into `index.html` again after one:

```sh
nix shell --inputs-from ../.. nixpkgs#opentofu nixpkgs#bun nixpkgs#chromium nixpkgs#libwebp nixpkgs#bubblewrap -c ./capture-reject.sh v0.1.12
```
