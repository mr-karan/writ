# Direction: "Who changed this?"

**Revision 2026-12-02:** the generated takes ran about 15 s over the speech budget, so VO04 and VO09 are cut and VO06 and VO14 are shorter. The ids of the other lines are unchanged. Real WAV durations decide the timing.

Target 60.0 s at 30 fps. The final length follows the recorded narration and never passes 62 s. Master 1920x1080, cut 1080x1080. alice narrates; burned-in captions match the narration word for word, because X autoplays muted.

## 1. Logline, arc, style frame

**Logline.** At 2:07am bob texts alice "who changed this?". alice, an infra engineer in a trench coat over a hoodie, works the case on a cork board and finds three suspects every OpenTofu team knows. So they make one rule, nothing goes to prod without a witness, and then show off everything that rule now does for them.

**Arc.** The first draft was deadpan and played flat. This one is a war story told at a bar, with big swings.

Comic panic in the cold open (S1). Incredulous, exasperated, then guilty at the board (S2 to S4). 1.3 s of silence at the slump, the only quiet moment. Fired up at the turn (S5). Joy through the reel (S6 to S12): delight, smugness, mischief, a fist pump. Triumph and a happy exhale at the close (S13, S14).

**Two palettes, one room.** Same desk, window, and board throughout. Light and colour change in one frame at S5.

| | Noir (until S5) | Warm (from S5) |
| --- | --- | --- |
| Background | `#0d1020` | `#f6f4ec` |
| Surfaces | `#171a2c`, `#1f2759` | `#fdfcf6`, `#ece9dd` |
| Ink and paper | `#e8e8e2` | `#1b1d2e` |
| Mid tone | `#7d88c6` | `#33409a` |
| Light | `#b8770f` lamp pool | `#ecb233` ochre |
| Red string | `#c8372d` | `#c8372d`, never changes |
| Approved | none | `#1b6b4c` |

**Type.**

- **Captions: Bricolage Grotesque 700**, sentence case, 64 px, lower third, left aligned at x=160, two lines at most, over a soft gradient. A caption is its voiceover line from section 4. It appears 2 frames before its audio, its words pop in 2 frames apart, and it holds 0.3 s past the audio. No exclamation marks.
- **Board cards, polaroid labels, clock, evidence tags: Special Elite**, caps.
- **Terminal and install command: IBM Plex Mono.** Control UI captures stay as captured.
- **End card:** the Writ mark and wordmark, tagline in Bricolage Grotesque 700.

**Evidence tags.** Each shot from S6 to S13 carries one paper tag, top left, on a red pin: Special Elite caps, 34 px. It names the feature, so the reel reads with the sound off.

**Line and motion.** Flat fills, two tones per shape, no outlines, grain in noir only. The camera never stops, and every action has anticipation and an overshoot. The reel moves faster than the board: 6-frame whip pans, artefacts slam in with a 2-frame squash, and alice's reaction lands on the last stressed word of each line.

## 2. Characters

**alice.** The draft's design and rig. alice's mouth shows expressions and never lip-syncs. Use they/them. The mouth set adds an open laugh and gritted teeth, and the brows travel twice as far as in the draft.

Poses, with the shot that needs each:

1. **Bolt upright** (S1). Head shoots up, eyes huge, gritted teeth, juggling the phone.
2. **Double take** (S2). Head snaps card to card twice, arms wide.
3. **Facepalm** (S3). Mitt drags down the face.
4. **Me?** (S4). Holds their own polaroid, small o, a guilty look to camera.
5. **Face down** (S4). Forehead on the desk, one cord swinging.
6. **New rule** (S5). Springs up, finger high, coat flares, grin with teeth.
7. **Flinch, then delight** (S6). Recoils on the stamp, then points at the screen with an open laugh.
8. **Smug** (S7, S12). Arms crossed, lids half down, smirk, a slow nod.
9. **Sneak and caught** (S8). Hunched, eyes darting, one finger typing. On the buzzer: a jump, hands up.
10. **Fist pump** (S9). High five with bob, then a fist straight up and a small hop.
11. **Nuh-uh** (S10). Finger wag, eyes closed, then tosses the old card over a shoulder.
12. **Gotcha** (S11). Magnifying glass up, one eye huge through the lens.
13. **Case closed** (S13). Slaps a folder shut, leans back with the mug.
14. **Leaving** (S14). Hoodie only, out the door with a small skip.

**bob.** A bust that leans in from frame right in S9, and a polaroid in S13. Glasses, mug. Reads, says one word, thumb up, takes the high five without looking up.

**The agent.** A robot sticker on alice's laptop lid in S12 that blinks once. No rig.

**Props that return.** Clock, phone, board, mug, and the "REVIEWED TUESDAY" card, which alice tosses in S10.

## 3. Shot list

Before S5 every prop is drawn and nothing on screen is Writ output. From S6 every terminal line and page is real: copied from the files in section 8, never typed by hand. `ID` is the plan ID the run prints. Times are targets that the real audio moves.

| Shot | Time | What we see | Camera | VO | Real artefact | Into next |
| --- | --- | --- | --- | --- | --- | --- |
| S1 | 0.0 to 4.4 | Black room, rain, clock at 2:07. The phone buzzes at 0.3 with bob's text, "who changed this?". Then "hello??" and "ALICE", each buzz walking the phone toward the desk edge. Pose 1. | Push in on the phone, a shake per buzz. | VO01 | None. Drawn. | Phone glow becomes the lamp cone. |
| S2 | 4.4 to 8.3 | Cork board, "SUSPECTS". Two cards joined by red string: "REVIEWED TUESDAY" with a green "+1", "RAN THURSDAY" with a red "-3". Pose 2. | 8-frame whip to each card. | VO02 | None. Drawn. | Track right along the string. |
| S3 | 8.3 to 11.9 | A polaroid of a laptop on a sofa, "APPLIED FROM: A LAPTOP". On "Nobody saw it" a sticky note lands: "WITNESSES: 0". Pose 3. | The track continues. | VO03 | None. Drawn. | Track right to the centre card. |
| S4 | 11.9 to 17.0 | Centre card "WHO CHANGED THIS?", strings to six question-mark polaroids. alice pins "ME?": pose 4. At 15.7 the music stops and they drop into pose 5. Clock 6:12, grey dawn. | Pull back over the tangle, crane down to the desk. | None: the music and the pin carry it | None. Drawn. | One eye opens. Cut the light on that frame. |
| S5 | 17.0 to 20.8 | Ceiling lights snap on and the frame turns warm in one frame. alice springs into pose 6. | 4-frame jolt up, fast push in. | VO05 | None. | The finger hits Enter on the band's first hit. |
| S6 | 20.8 to 26.0 | Tag: "OPA REGO POLICY". The plan prints in a terminal. On "Denied" a red stamp slams over it: pose 7. An ochre ring on the `deny:` line. At 25.1, whip to the Policies page: the rule's row and hit count. | Push in, shake on the stamp, whip to the page. | VO06 | `shots/witness.txt`, first block: the `writ plan --remote` command, the `commit plan of` line, `Plan:`, `Policy: denied`, and `deny:`. Then `shots/witness-policies.webp`: the set's card head and rule row. | The stamp lifts as the next page slides under. |
| S7 | 26.0 to 28.6 | Tag: "SECRETS MASKED IN THE PLAN". The plan page at `terraform_data.secret`: `input` reads `(sensitive)`, ringed in ochre. Pose 8. | Hold at 2x, drifting. | VO07 | `shots/witness-plan-pending.webp`: the `terraform_data.secret` block. | Pull back over alice's shoulder. |
| S8 | 28.6 to 32.0 | Tag: "NO APPROVING YOUR OWN PLAN". Pose 9: alice types the approve command. On "Nope" the error prints red and alice jumps. | Over-shoulder push in, recoil on the error. | VO08 | `shots/witness.txt`: `alice$ writ approve --remote ID` and its `error: denied:` line, `made plan` to `cannot approve it` highlighted. Under it, the page's sentence from `witness-plan-pending.webp`: "You made this plan, so you cannot approve it." | alice waves someone over. Whip right. |
| S9 | 32.0 to 37.0 | Tag: "A TEAMMATE APPROVES. WRIT APPLIES THAT PLAN." bob leans in, reads, says "Approved." with a thumb up. The stepper fills green: Plan, Approve, Apply. High five, pose 10 on "exactly". | Whip lands on bob, push to the stepper. | VO10, VO11 | `shots/witness.txt`: `bob$ writ approve --remote ID` and its `Approved plan` line. `shots/witness-plan-applied.webp`, first card: stepper, bob's row, the `Run ... applied this plan.` line. Same ID as S8. | The S2 card slides in from the left. |
| S10 | 37.0 to 41.2 | Tag: "STALE PLANS REFUSED". The "REVIEWED TUESDAY" card beside a terminal. alice applies the older plan and the refusal prints. Pose 11. | Push in on the error, snap zoom on "Refused". | VO12 | `shots/witness.txt`: the `writ apply --remote` line for the older plan and the `error:` line under it. Highlight the reason (`is stale`, `is newer`) and `plan again`; IDs at 45 percent contrast. | The tossed card wipes the frame. |
| S11 | 41.2 to 45.2 | Tag: "SCHEDULED DRIFT CHECKS. SLACK OR WEBHOOK ALERTS." The Overview alert "Drift found", then the drift table. The lens (pose 12) lands on the row "changed outside OpenTofu". | Alert, then down into the table. | VO13 | `website/public/ui/overview-1280-light.webp`: first Alerts row. `stack-1280-light.webp`: the "Drift check, every 6h" card head. `drift-light.webp`: the table. | The lens swings onto the laptop lid. |
| S12 | 45.2 to 48.8 | Tag: "FOR AGENTS: PLAN, NO APPLY TOOL". The robot sticker blinks. The add command and its answer, then the tool names tick in. An ochre ring on `plan`. Pose 8. | Slow push in on the list. | VO14 | The two `claude mcp add` lines from `docs/agents/agents.md`. `shots/witness-mcp.txt`: the tool names in the order listed. | The ring becomes a red pin on the board. |
| S13 | 48.8 to 53.8 | Tag: "AUDIT LOG". Same board, clock 5:55. The question marks drop off. alice pins a printout of the audit page and a polaroid of bob. Red string snaps onto three rows, on "Me.", "Bob approved it.", and "Case closed." Pose 13. | The S2 track mirrored, twice as fast. | VO15 | `shots/witness-audit.webp`, three rows: alice started the run, bob approved the plan, the run finished applied. Same ID as S9. | alice pulls the lamp chain. Dusk. |
| S14 | 53.8 to 56.4 | alice hangs the coat and leaves (pose 14). The phone lies dark on the desk. | Locked wide, then push in on the phone. | VO16 | None. | The dark screen becomes the end card. |
| S15 | 56.4 to 60.0 | End card on `#0d1020`: Writ mark and wordmark, "Plan, approve, and apply OpenTofu on your own server.", `curl -fsSL https://writ.mrkaran.dev/install.sh \| sh`, a taut red string under the wordmark. | Push in 2 percent, still for the last 1.5 s. | None | The command as in `README.md`. | End. |

## 4. Voiceover

- **alice: Puck.**
- **bob: Charon**, one word (VO10). A deep, dry voice against Puck's bounce is the joke. It is the first line to cut.

One WAV per line with `gemini-api tts --voice VOICE --style "BASE LINE"`, stored as Opus, `vo/VO01.ogg` and so on: the voice's base style, then the line's direction. `vo/lines.tsv` holds each line's sent text, full direction, and voice.

alice's base: "An infra engineer telling a hilarious war story to friends at a bar. Expressive, animated, big swings in energy, real comic timing, smiling through the words. A natural person, not an announcer."

bob's base: "A calm senior engineer who has seen everything. Deep, dry, unbothered, with a hint of a smile. Not an announcer."

| Id | Shot | Start | Words (also the caption) | Emotion | Est. |
| --- | --- | --- | --- | --- | --- |
| VO01 | S1 | 0.9 | 2:07am. A text from Bob. Who changed this? | Panicked: a groggy croak rising to a strangled yelp | 3.4 s |
| VO02 | S2 | 4.8 | The plan said +1. The apply did -3. | Incredulous: calm setup, disbelief on "minus three" | 3.3 s |
| VO03 | S3 | 8.7 | Someone applied from their laptop. Nobody saw it. | Exasperated: a thrown-away punchline | 3.0 s |
| VO05 | S5 | 17.5 | New rule. Nothing goes to prod without a witness. | Fired up: a fist on the table, then a rally cry | 3.1 s |
| VO06 | S6 | 21.1 | Writ plans every commit. My first one? Denied. | Delighted: "Denied" bursts out as a laugh | 4.0 s |
| VO07 | S7 | 26.3 | My token in the plan? Masked. | Smug: a magic trick revealed | 2.0 s |
| VO08 | S8 | 28.9 | I tried approving my own plan. Nope. | Mischievous: a confession, then a popped "Nope" | 2.6 s |
| VO10 | S9 | 33.8 | Approved. | bob, deadpan: a stamp coming down | 0.7 s |
| VO11 | S9 | 34.9 | Writ applied exactly that one. | Triumphant: punch "exactly" | 2.4 s |
| VO12 | S10 | 37.3 | Tuesday's plan on Thursday? Refused. Plan again. | Gleeful: a mock prosecutor, "Refused" a gavel | 3.2 s |
| VO13 | S11 | 41.5 | Someone changes it by hand? The drift check catches it. | Gleeful: "catches it" snaps like a trap | 3.3 s |
| VO14 | S12 | 45.5 | My coding agent can plan. It can't apply. | Smug: slow and delicious | 3.1 s |
| VO15 | S13 | 49.2 | Who changed it? Me. Bob approved it. Case closed. | Triumphant: chest out, big and final | 4.0 s |
| VO16 | S14 | 54.3 | Home by six. | Content: a happy exhale | 1.1 s |

122 words as sent, about 44 s of speech. The end card has no narration.

- Each caption is the Words cell, unchanged. The sent text differs only for pronunciation: "Two oh seven a.m.", "plus one", "minus three".
- bob's "Approved." is captioned in a speech bubble beside bob, not in the lower third.
- "Writ" rhymes with "bit".
- Take three of each line and choose the widest swing, not the cleanest read. Generate VO01 and VO05 first: they set the ceiling.
- **Audio durations win.** Trim silence, measure each WAV, and let every later boundary move. If the total passes 61.8 s: cut tails to 0.25 s, drop VO10, shorten S14, then retake the longest line "a touch quicker". Never time-stretch.

## 5. Music

Two cues with a hard stop between them and no crossfade: the silence at the slump is the hinge of the film. Generate with `gemini-api music "PROMPT" --out FILE` (Lyria 3.5), three takes each, and keep the steadiest tempo.

**Cue A, "Stakeout".** 96 BPM, D minor, 25 s generated, about 15 s used.

> Instrumental only, no vocals. Comic film-noir sneaking music for a cartoon detective, 96 BPM, swung eighths, D minor. A solo pizzicato upright bass walking line, soft brushes on a snare, and a muted trumpet with a plunger playing short, sly wah-wah stabs that answer the bass. Sparse and tiptoeing for the first 4 seconds, then the bass walks faster and the trumpet stabs come more often and more anxiously, building comic panic. Dry, close, small-room recording. No strings, no piano, no reverb wash. About 25 seconds long.

It starts at 0.6, after the first buzz, and is cut dead at 15.7, as alice drops into pose 5. Then 1.3 s of rain only.

**Cue B, "Witness".** 120 BPM, D major (cue A's tonic turned major, as the palette turns warm), 48 s generated, about 38 s used.

> Instrumental only, no vocals. Bright, bouncy, confident swing-funk groove for a small big band, 120 BPM, D major. Starts instantly on a full-band hit with no intro: walking upright bass, crisp drum kit with ride cymbal and rimshots, handclaps on 2 and 4, punchy trumpets and saxophones playing a short, catchy, rising riff, a little Hammond organ underneath. Cheerful and triumphant, like a heist crew that just pulled it off. Steady energy with a small lift every 8 bars, never slowing down. Ends on a button: two tight brass hits and a final held major chord that rings out. About 48 seconds long.

- S5 has no music: the clunk, a dry room, VO05, and a snare roll rising from 19.4 into the cut.
- Cue B's first hit lands on the first frame of S6. Its final chord lands 0.5 s into S15: remove whole bars (2.0 s each) from the middle, cutting on a downbeat with a 40 ms crossfade.
- A beat is 0.5 s. Snap a reel cut to the nearest beat if that moves it 0.2 s or less.

**Ducking.** Between lines the music sits 9 dB under the voice. While a line plays it drops a further 9 dB, with an 80 ms attack and a 250 ms release, so the groove surges in every gap. It plays at the between-lines level in the first 0.9 s and after VO16, and 3 dB above that across S15.

## 6. Sound effects and mix

The picture must work muted: every cue has something on screen that carries it.

- **S1.** Rain on glass. Three phone buzzes, each longer and louder.
- **S2 to S4.** A pin stab per card. A paper slap for the sticky note.
- **S4.** A falling muted-trumpet "wah" at 15.7, then a forehead thunk.
- **S5.** Light-switch clunk on the palette frame, cutting the rain. Snare roll.
- **S6.** Teletype ticks as lines print. A heavy stamp thunk on "Denied".
- **S7.** A pencil scratch as the ring draws.
- **S8.** Three sneaky key taps. A short game-show buzzer on the error.
- **S9.** A bright two-note chime on Approve. A hand slap. A "ka-chunk" as Apply turns green.
- **S10.** The buzzer, a third lower. A paper whoosh as the card is tossed.
- **S11.** One friendly phone buzz. A camera shutter as the lens lands.
- **S12.** A two-note robot beep. A soft tick per tool name.
- **S13.** Three string snaps rising in pitch. A folder slap on "Case closed."
- **S14.** Lamp chain click, four skipping footsteps, door.
- **S15.** One pin stab as the string pulls taut, under the final chord.

**Mix.** Voice centred and loudest. Effects 8 dB under it, except the stamp, buzzers, and chime at 3 dB under. Rain 20 dB under. Deliver 48 kHz stereo AAC.

## 7. The 1:1 cut

Recrop from the centre 1080x1080 of the master. Same audio and timing. Captions: 52 px, centred, bottom band. Tags: 28 px, top centre.

- **S1.** Centre the phone; the three texts stack. Clock above.
- **S2.** The cards stack, Tuesday over Thursday.
- **S3.** The polaroid fills the frame.
- **S4.** End on "ME?" and alice, no wide pull back. Slump: alice and the clock.
- **S5.** Centre alice, finger in frame.
- **S6.** Four lines: the command, `Plan:`, `Policy: denied`, and `deny:` wrapped to three lines. Policies page: the rule row without "Last hit".
- **S7.** One hold at 2.6x on the `(sensitive)` value and its attribute name.
- **S8.** The typed command and the page's sentence only.
- **S9.** bob overlaps the lower right corner. Stepper and approver row only.
- **S10.** The error wraps to three lines at 28 px, the card above it.
- **S11.** The alert row, then three table rows: Address and Found only.
- **S12.** The add command on two lines, the tool names in three columns.
- **S13.** The three rows without Target and When.
- **S14.** The door, then the phone.
- **S15.** Stack mark, tagline, command at 30 px.

## 8. Capture plan

Everything runs on loopback inside `unshare -rn`, as `capture-witness.sh` does now, with its one dev-only approval rule. Where a line here differs from what the run prints, use what the run prints.

**Findings.**

- A policy set without `level` is `mandatory`, so its deny refuses the plan.
- The stale line prints only when the older plan is approved, a newer plan of `app@prod` exists, and no run has finished since. An unapproved older plan prints `has 0 of the 1 approval its rules need`. After a finished run the line reads `is superseded`.
- The dev config has no `drift` or `notify` block. S11 uses the showcase captures, and Slack appears only in the tag.

**Changes to `capture-witness.sh`.**

1. **Provider.** Require `PROVIDERS`, a plugin cache holding `registry.opentofu.org/hashicorp/tls/4.4.2/linux_amd64/` (`just e2e` fills one). Copy it into `$work/plugins` as `capture-reject.sh` at HEAD did for `random`, and add `tls = { source = "hashicorp/tls", version = "4.4.2" }` under `required_providers`. Nothing is downloaded.
2. **Policy.** Replace the inline `baseline.rego` with an unedited copy of `$work/src/examples/policy/tls.rego`, and set `level = "mandatory"`.
3. **First commit.** Add to `main.tf`:
   ```hcl
   resource "tls_private_key" "key" {
     algorithm = "RSA"
     rsa_bits  = 2048
   }
   ```
4. **Sequence**, each line through `say` into `shots/witness.txt`. `P1` and `P2` are the IDs the run prints.
   ```
   alice$ writ plan --remote                       # exit 1: Policy: denied
   alice$ git commit -q -am "use a 4096-bit key"   # rsa_bits = 4096
   alice$ writ plan --remote                       # P1, pending
   bob$   writ approve --remote P1
   alice$ git commit -q -am "rename"               # input = "writ-demo-2"
   alice$ writ plan --remote                       # P2, pending
   alice$ writ apply --remote P1                   # exit 1: stale
   alice$ writ approve --remote P2                 # exit 1: denied
   bob$   writ approve --remote P2
   alice$ writ apply --remote P2
   alice$ writ audit --remote --plan P2 --changes
   ```
5. **Pages**, shot as the existing three are. After the refused approval: `/ui/plans/P2` into `witness-plan-pending.webp`. After the apply: `/ui/plans/P2` into `witness-plan-applied.webp`, `/ui/audit?plan=P2` into `witness-audit.webp`, and `/ui/policies` into `witness-policies.webp`. The last has no plan ID: check its text for the rule's title and a hit count.
6. **Agent tools.** As alice in the stack directory, start `writ mcp`, send `initialize`, `notifications/initialized`, and `tools/list` on stdin as `TestTofuMCP` does, and write each `result.tools[].name` to `shots/witness-mcp.txt`, one per line, in the order returned. Fail unless `plan` is listed and neither `approve` nor `apply` is.

The two `claude mcp add` lines in S12 are not re-run. Copy them from `docs/agents/agents.md`, which records a real run of Claude Code 2.1.318.

**Plan IDs.** S6 shows none: crop the denied plan's ID line. S8, S9, and S13 show P2. S10 shows P1 and P2 in one line.

**S11 crops.** The showcase's stack is `app` in `dev` and its repository is `infra`. Crop out the Commit row, the sidebar, and every other Overview row.

**Check before building.** `witness.txt` contains `Policy: denied`, a `deny:` line naming `tls_private_key.key`, `is stale`, `cannot approve it`, `Approved plan`, and `applied at`. P2 is the one ID on the plan and audit pages. The Policies page shows one hit. The existing checks still pass.

**Pipeline changes.** `cues.json`: fifteen shots, sixteen lines, two music cues. `vo.sh`: read the fourth `voice` column and use the two base styles. `audio.py`: the limit becomes 61.8 s, and it mixes the cues with the ducking above. `style.css`: the three fonts. Every WAV now in `vo/` is a take of the old script under an id the new script reuses: regenerate all sixteen before a render.

## 9. Risks and fallbacks

| Risk | Shot | Fallback |
| --- | --- | --- |
| A line still sounds flat or read. | All | Rewrite the direction with a stronger verb, retake, and choose the wildest usable take. Cut a line before shipping a flat one. |
| bob's word slows S9. | S9 | Drop VO10: bob's thumb goes up under the chime and VO08 runs into VO11. |
| Lyria drifts in tempo, adds vocals, or ignores the ending. | S6 to S15 | Regenerate with "no intro, no vocals" first in the prompt. Without a clean ending, skip the bar edit and fade the tail over the last 2 s. |
| The run prints `is superseded`, not `is stale`. | S10 | Show what prints: both lines end `plan again`, so the caption fits either. An approvals refusal means the order in section 8 was not followed. |
| No `tls` provider in the cache. | S6 | Fill the cache with `just e2e`. Do not swap in a made-up rule. |
| Fourteen poses cost too much. | alice | Build 1, 4, 5, 6, 7, 8, 9, 10, 13 first. Poses 2 and 12 reuse 7, 3 reuses 5, 11 reuses 8, and 14 is a coat on the hook and a closing door. |
| The cut runs past 62 s. | All | In order: tails to 0.25 s, drop VO10, shorten S14, cut S12. |
| A showcase crop shows `infra`. | S11 | Use `drift-light.webp` alone. |
