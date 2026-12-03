# Four steps

A 15-shot explainer told by alice, an infra engineer, rendered at 30 fps for widescreen and square. The first three shots use drawn props to say what OpenTofu does and why changes need review. Shot 4 introduces Writ and its four steps: plan, check, approve, change. The product shots use the terminal transcript, four Control UI captures, the MCP tool list and the source of `examples/policy/tls.rego` from one local Writ run. The drift beat uses the showcase UI captures from `../public/ui`.

## Render both cuts

From the repository root, with the website's locked dependencies installed:

```sh
mkdir -p /var/tmp/writ-video
export TMPDIR=/var/tmp/writ-video
nix shell --inputs-from . nixpkgs#bun nixpkgs#chromium nixpkgs#ffmpeg nixpkgs#python3
cd website/video
bun render.ts --stills
bun render.ts --square --stills
bun render.ts
bun render.ts --square
```

Each stills command writes 20 frames and a contact sheet under `~/Videos/writ-launch/stills/`. The movie commands write `writ-launch-16x9.mp4` and `writ-launch-1x1.mp4` under `~/Videos/writ-launch/`. Set `OUT` to change the destination. The renderer removes its temporary JPEG sequence after encoding.

## Picture and sound

`timeline.js` stages the cold open, turn and close. `reel.js` stages the product shots and the step bar. Both use the same character rig and room. The square sequence has its own crops, type sizes and blocking. Capture crop coordinates use a 640 px reference width. Inspect both sheets after recapturing the UI.

`cues.json` lists the shots, captions, narration files, music and foley cues. There is one take per shot from S1 to S14, all in Puck's voice. Bricolage Grotesque 700 carries the captions, Special Elite labels the evidence and IBM Plex Mono sets the transcript and install command. All three fonts load locally from the website dependencies.

For retakes, use `vo.sh` with the voice and delivery in `vo/lines.tsv`. The two music cues come from `music.sh`. Both scripts store Opus files (`vo/*.ogg`, `music/*.ogg`) to keep the repository small. On every render, `audio.py` trims quiet heads and tails and measures the actual takes. It reserves time for a beat before the lights and the install card and adjusts the gaps to target 60 seconds. A cut over 61.8 seconds asks for a shorter take. Missing files fail the render.

Stakeout ends 0.4 seconds before the lights come on. Witness enters on its first downbeat with the lights, at shot 4. The mixer removes whole bars from the middle so the closing hit lands on the end card. A replacement music take may need new downbeat positions in `audio.py`. The music ducks by 9 dB during speech with an 80 ms attack and 250 ms release. The mixer generates the rain and foley locally and writes the resolved timing and stereo mix under `generated/`.

## Recapture Writ

Use a provider cache containing `registry.opentofu.org/hashicorp/tls/4.4.2/linux_amd64/` and `registry.opentofu.org/hashicorp/local/2.9.1/linux_amd64/`. The repository's `just e2e` populates this layout in `TF_PLUGIN_CACHE_DIR`.

```sh
export TMPDIR=/var/tmp/writ-video
export PROVIDERS=/var/tmp/writ-video/providers
mkdir -p "$TMPDIR" "$PROVIDERS"
TF_PLUGIN_CACHE_DIR="$PROVIDERS" just e2e
nix develop -c nix shell --inputs-from . nixpkgs#opentofu nixpkgs#bun nixpkgs#chromium nixpkgs#libwebp nixpkgs#bubblewrap -c website/video/capture-witness.sh
```

The script archives HEAD and adds one required approval to the scratch dev configuration. The shipped dev server cannot configure this rule. The capture checks the patch anchor, builds Writ from the archive, and runs the server, clients, browser and provider with only loopback available. It copies every example rule in `examples/policy`, unchanged and without the tests, into one mandatory set named `examples`. The example change-window rule denies prod applies from 09:00 to 16:00 Asia/Kolkata on weekdays, so the script refuses to start in those hours.

Alice first plans a 2048-bit key. After the policy denial she commits a 4096-bit key and saves P1. Bob approves P1. Alice commits a rename, saves P2 and tries to apply P1. Writ refuses the older plan and refuses Alice's approval of P2. Bob then approves P2 and Alice applies it. Last, Alice commits a change that deletes a resource in prod, replaces the protected key and adds a 0777 file, and Writ denies its plan. The script checks the masked value, matching plan IDs, the policy results, the rule titles on the Policies page, and the absence of the demo token. It publishes the transcript and screenshots together after the MCP check confirms a plan tool and no apply or approve tool.

The two Claude Code setup lines are read from `docs/agents/agents.md`. The tool names come from the captured `writ mcp` initialization and tools/list exchange.
